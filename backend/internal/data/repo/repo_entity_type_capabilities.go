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

// EntityTypeCapabilities says what entities of a type can do and which built-in
// sections they show. Turning a section off hides its data without clearing it.
type EntityTypeCapabilities struct {
	CanContain bool `json:"canContain"`
	// NeedsParent makes the forms ask for a parent, the API doesn't enforce it
	NeedsParent bool `json:"needsParent"`
	// Quantity also decides whether entities count towards their parent's itemCount
	Quantity       bool `json:"quantity"`
	Identification bool `json:"identification"`
	// Purchase also decides whether the price counts towards totals
	Purchase    bool `json:"purchase"`
	Warranty    bool `json:"warranty"`
	Sold        bool `json:"sold"`
	Maintenance bool `json:"maintenance"`
}

// defaultCapabilities is what a type gets when only isLocation is known.
func defaultCapabilities(isLocation bool) EntityTypeCapabilities {
	return EntityTypeCapabilities{
		CanContain:     true,
		NeedsParent:    !isLocation,
		Quantity:       !isLocation,
		Identification: !isLocation,
		Purchase:       !isLocation,
		Warranty:       !isLocation,
		Sold:           !isLocation,
		Maintenance:    !isLocation,
	}
}

func capabilitiesOf(et *ent.EntityType) EntityTypeCapabilities {
	return EntityTypeCapabilities{
		CanContain:     et.CanContain,
		NeedsParent:    et.NeedsParent,
		Quantity:       et.HasQuantity,
		Identification: et.HasIdentification,
		Purchase:       et.HasPurchase,
		Warranty:       et.HasWarranty,
		Sold:           et.HasSold,
		Maintenance:    et.HasMaintenance,
	}
}

func setCapabilities(m *ent.EntityTypeMutation, c EntityTypeCapabilities) {
	m.SetCanContain(c.CanContain)
	m.SetNeedsParent(c.NeedsParent)
	m.SetHasQuantity(c.Quantity)
	m.SetHasIdentification(c.Identification)
	m.SetHasPurchase(c.Purchase)
	m.SetHasWarranty(c.Warranty)
	m.SetHasSold(c.Sold)
	m.SetHasMaintenance(c.Maintenance)
}

// isLocation is what older clients know a type by: something that holds others,
// stands on its own and isn't counted. Nothing stores it.
func (c EntityTypeCapabilities) isLocation() bool {
	return c.CanContain && !c.NeedsParent && !c.Quantity
}

// LocationTypes is isLocation as a query filter.
func LocationTypes() predicate.EntityType {
	return entitytype.And(
		entitytype.CanContain(true),
		entitytype.NeedsParent(false),
		entitytype.HasQuantity(false),
	)
}

// locationTypeSQL is isLocation for the raw SQL queries.
func locationTypeSQL(table string) string {
	return "(" + table + ".can_contain = true AND " + table + ".needs_parent = false AND " + table + ".has_quantity = false)"
}

// assertCanContain rejects a parent whose type cannot contain other entities.
func assertCanContain(ctx context.Context, c *ent.EntityClient, gid, parentID uuid.UUID) error {
	if parentID == uuid.Nil {
		return nil
	}
	blocked, err := c.Query().
		Where(
			entity.ID(parentID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.CanContain(false)),
		).
		Exist(ctx)
	if err != nil {
		return err
	}
	if blocked {
		return validate.NewFieldErrors(validate.NewFieldError("parentId", "entities of this type cannot contain others"))
	}
	return nil
}

// assertCanMoveTo is assertCanContain for an existing entity, which may stay
// where it is but not move into itself. moved is false when the parent is kept.
func assertCanMoveTo(ctx context.Context, c *ent.EntityClient, gid, entityID, parentID uuid.UUID) (moved bool, err error) {
	if parentID == uuid.Nil {
		return true, nil
	}
	stays, err := c.Query().
		Where(entity.ID(entityID), entity.HasGroupWith(group.ID(gid)), entity.HasParentWith(entity.ID(parentID))).
		Exist(ctx)
	if err != nil || stays {
		return false, err
	}

	ancestorID := parentID
	for depth := 0; depth < maxAncestorDepth; depth++ {
		if ancestorID == entityID {
			return false, validate.NewFieldErrors(validate.NewFieldError("parentId", "an entity cannot be inside itself"))
		}
		ancestorID, err = c.Query().Where(entity.ID(ancestorID)).QueryParent().OnlyID(ctx)
		if ent.IsNotFound(err) {
			break
		}
		if err != nil {
			return false, err
		}
	}
	return true, assertCanContain(ctx, c, gid, parentID)
}

// maxAncestorDepth stops walks up a parent chain that loops.
const maxAncestorDepth = 64
