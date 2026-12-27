package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// Two columns say where an entity lives. entity_children is its parent, which
// can be anything that contains others. entity_location_entities is an optional
// "stored in" override for something that belongs to one container but is kept
// in another (#1688).
//
// An entity's location is the override, or else its parent. The two never name
// the same entity, so there is one way to say "it is where its parent is".

const locationField = "locationId"

// resolveLocationOverride normalizes a (parent, location) pair. Returns what to
// persist; a uuid.Nil override means clear it. subjectID is Nil on create.
//
//   - no location: parent as given, override cleared
//   - location, no parent or the same parent: location becomes the parent
//   - location and another parent: override stored
func resolveLocationOverride(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) (parent, override uuid.UUID, err error) {
	if locationID == uuid.Nil {
		return parentID, uuid.Nil, nil
	}

	if locationID == subjectID {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField, "an entity cannot be its own location"),
		)
	}
	if locationID == parentID {
		return parentID, uuid.Nil, nil
	}

	// One query, so a cross-group UUID can't be probed by the difference between
	// "can't contain" and "not found".
	canContain, err := c.Query().
		Where(
			entity.ID(locationID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.CanContain(true)),
		).
		Exist(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if !canContain {
		// Turning a type's canContain off must not block saving what it holds
		kept, err := c.Query().
			Where(
				entity.ID(subjectID),
				entity.HasGroupWith(group.ID(gid)),
				entity.HasLocationWith(entity.ID(locationID), entity.HasGroupWith(group.ID(gid))),
			).
			Exist(ctx)
		if err != nil {
			return uuid.Nil, uuid.Nil, err
		}
		if !kept {
			return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
				validate.NewFieldError(locationField, "location must reference an entity in this group that can contain others"),
			)
		}
	}

	if parentID == uuid.Nil {
		return locationID, uuid.Nil, nil
	}
	return parentID, locationID, nil
}

// entityLocation needs the Location and Parent edges loaded.
func entityLocation(e *ent.Entity) *EntitySummary {
	loc := e.Edges.Location
	if loc == nil {
		loc = e.Edges.Parent
	}
	if loc == nil {
		return nil
	}
	s := mapEntitySummary(loc)
	return &s
}

// effectiveLocationIn is the query-side twin of entityLocation: entities
// parented directly to one of ids, plus entities elsewhere in the tree that
// name it explicitly.
func effectiveLocationIn(ids []uuid.UUID) predicate.Entity {
	return entity.Or(
		entity.And(
			entity.HasParentWith(entity.IDIn(ids...)),
			entity.Not(entity.HasLocation()),
		),
		entity.HasLocationWith(entity.IDIn(ids...)),
	)
}

// clearChildLocationOverrides drops direct children's overrides so they go back
// to inheriting. Grandchildren are left alone — their override is their own
// parent's toggle to manage.
func clearChildLocationOverrides(ctx context.Context, c *ent.EntityClient, gid, parentID uuid.UUID) (int, error) {
	return c.Update().
		Where(
			entity.HasParentWith(entity.ID(parentID)),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasLocation(),
		).
		ClearLocation().
		Save(ctx)
}

// locationOrParentColumn is the effective-location expression for the raw SQL
// queries, where ent's predicate builder isn't available.
func locationOrParentColumn(table string) string {
	return "COALESCE(" + table + ".entity_location_entities, " + table + ".entity_children)"
}
