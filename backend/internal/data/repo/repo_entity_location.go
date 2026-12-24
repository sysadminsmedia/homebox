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

// Two columns say where an entity lives. entity_children is containment; since
// 0.26 it was also the only source of location, which is why an item couldn't be
// a child of one item and stored somewhere else (#1688).
//
// entity_location_entities is a sparse override, only valid when the parent is a
// non-location entity. NULL means inherit from the parent chain, so an item in a
// location is still just parent=<location>, and the two never both claim one.

const (
	parentField   = "parentId"
	locationField = "locationId"
)

// resolveLocationOverride normalizes a (parent, location) pair. Returns what to
// persist; a uuid.Nil override means clear it. subjectID is Nil on create.
//
//   - no location: parent as given, override cleared (the old behavior)
//   - location, no parent or same-location parent: location becomes the parent
//   - location + parent item: override stored, the #1688 case
//   - location + a different location as parent: rejected, since both claim to
//     say where this lives and picking one silently loses data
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

	// One query, so a cross-group UUID can't be probed by the difference between
	// "not a location" and "not found".
	isLocation, err := c.Query().
		Where(
			entity.ID(locationID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true)),
		).
		Exist(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if !isLocation {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField, "location must reference an existing location in this group"),
		)
	}

	if parentID == uuid.Nil || parentID == locationID {
		return locationID, uuid.Nil, nil
	}

	parentIsLocation, err := c.Query().
		Where(
			entity.ID(parentID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true)),
		).
		Exist(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if parentIsLocation {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField,
				"cannot set a location while the parent is a different location; move the entity by changing its parent instead"),
		)
	}

	return parentID, locationID, nil
}

// resolveMove is resolveLocationOverride for an entity that already exists, and
// so could be moved inside something it contains.
func resolveMove(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) (parent, override uuid.UUID, err error) {
	parent, override, err = resolveLocationOverride(ctx, c, gid, subjectID, parentID, locationID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := assertNoPlacementLoop(ctx, c, gid, subjectID, parent, override); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return parent, override, nil
}

// assertNoPlacementLoop rejects a parent or location that already sits, at any
// depth, inside the entity being moved. Such a loop has no root, so everything
// in it would drop out of the location tree. A Nil ID is skipped.
//
// A placement that isn't changing is skipped too: inventories saved before this
// check may contain loops, and their entities must stay editable.
func assertNoPlacementLoop(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) error {
	subject, err := c.Query().
		Where(entity.ID(subjectID), entity.HasGroupWith(group.ID(gid))).
		WithParent().
		WithLocation().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil // nothing to move; the caller's scoped write matches no rows
	}
	if err != nil {
		return err
	}

	check := func(field string, targetID uuid.UUID, current *ent.Entity) error {
		if targetID == uuid.Nil || (current != nil && current.ID == targetID) {
			return nil
		}
		inside, err := isPlacedInside(ctx, c, gid, targetID, subjectID)
		if err != nil {
			return err
		}
		if inside {
			return validate.NewFieldErrors(
				validate.NewFieldError(field, "an entity cannot be placed inside itself or something it contains"),
			)
		}
		return nil
	}

	if err := check(parentField, parentID, subject.Edges.Parent); err != nil {
		return err
	}
	return check(locationField, locationID, subject.Edges.Location)
}

// isPlacedInside reports whether id is containerID or sits inside it, following
// both the parent and the location override of everything on the way up.
func isPlacedInside(ctx context.Context, c *ent.EntityClient, gid, id, containerID uuid.UUID) (bool, error) {
	seen := map[uuid.UUID]bool{id: true}
	for level := []uuid.UUID{id}; len(level) > 0; {
		if seen[containerID] {
			return true, nil
		}
		entities, err := c.Query().
			Where(entity.IDIn(level...), entity.HasGroupWith(group.ID(gid))).
			WithParent().
			WithLocation().
			All(ctx)
		if err != nil {
			return false, err
		}
		level = nil
		for _, e := range entities {
			for _, up := range []*ent.Entity{e.Edges.Parent, e.Edges.Location} {
				if up != nil && !seen[up.ID] {
					seen[up.ID] = true
					level = append(level, up.ID)
				}
			}
		}
	}
	return false, nil
}

// resolveEntityLocation returns e's override if set, else the nearest location
// ancestor. Needs the Location and Parent edges loaded.
func resolveEntityLocation(ctx context.Context, c *ent.EntityClient, e *ent.Entity) (*EntitySummary, error) {
	if e.Edges.Location != nil {
		s := mapEntitySummary(e.Edges.Location)
		return &s, nil
	}
	return nearestLocationAncestor(ctx, c, e.Edges.Parent)
}

// effectiveLocationIn is the query-side twin of resolveEntityLocation:
// entities parented directly to one of ids, plus entities elsewhere in the
// tree that name it explicitly.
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
