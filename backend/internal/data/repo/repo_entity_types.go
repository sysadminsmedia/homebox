package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type EntityTypeRepository struct {
	db  *ent.Client
	bus *eventbus.EventBus
}

type (
	EntityTypeCreate struct {
		Name              string     `json:"name"`
		IsLocation        bool       `json:"isLocation"`
		Color             *string    `json:"color,omitempty"             extensions:"x-nullable,x-omitempty"`
		Icon              *string    `json:"icon,omitempty"              extensions:"x-nullable,x-omitempty"`
		DefaultTemplateID *uuid.UUID `json:"defaultTemplateId,omitempty"`
		// Capabilities win over isLocation when both are sent
		Capabilities *EntityTypeCapabilities `json:"capabilities,omitempty" extensions:"x-nullable,x-omitempty"`
		Fields       []EntityTypeFieldData   `json:"fields,omitempty"       validate:"dive"                     extensions:"x-nullable,x-omitempty"`
	}

	EntityTypeUpdate struct {
		ID                uuid.UUID  `json:"id"`
		Name              string     `json:"name"`
		IsLocation        bool       `json:"isLocation"`
		Color             *string    `json:"color,omitempty"             extensions:"x-nullable,x-omitempty"`
		Icon              *string    `json:"icon,omitempty"              extensions:"x-nullable,x-omitempty"`
		DefaultTemplateID *uuid.UUID `json:"defaultTemplateId,omitempty"`
		// Capabilities win over isLocation when both are sent. Left out, they only
		// change when isLocation does.
		Capabilities *EntityTypeCapabilities `json:"capabilities,omitempty" extensions:"x-nullable,x-omitempty"`
		// Fields replaces all field definitions, leave it out to keep them
		Fields []EntityTypeFieldData `json:"fields,omitempty" validate:"dive" extensions:"x-nullable,x-omitempty"`
	}

	EntityTypeSummary struct {
		ID                uuid.UUID              `json:"id"`
		Name              string                 `json:"name"`
		Description       string                 `json:"description"`
		IsLocation        bool                   `json:"isLocation"` // for older clients, derived from the capabilities
		Capabilities      EntityTypeCapabilities `json:"capabilities"`
		MenuPosition      *int                   `json:"menuPosition"                extensions:"x-nullable"` // place in the Create menu, null when not in it
		Fields            []EntityTypeFieldData  `json:"fields,omitempty"`                                    // only set by the entity type endpoints
		Color             *string                `json:"color,omitempty"             extensions:"x-nullable,x-omitempty"`
		Icon              *string                `json:"icon,omitempty"              extensions:"x-nullable,x-omitempty"`
		DefaultTemplateID *uuid.UUID             `json:"defaultTemplateId,omitempty"`
		DefaultTemplate   *EntityTemplateSummary `json:"defaultTemplate,omitempty"`
		CreatedAt         time.Time              `json:"createdAt"`
		UpdatedAt         time.Time              `json:"updatedAt"`
	}
)

func mapEntityTypeSummary(et *ent.EntityType) EntityTypeSummary {
	capabilities := capabilitiesOf(et)
	s := EntityTypeSummary{
		ID:          et.ID,
		Name:        et.Name,
		Description: et.Description,
		IsLocation:  capabilities.isLocation(),
		CreatedAt:   et.CreatedAt,
		UpdatedAt:   et.UpdatedAt,

		Capabilities: capabilities,
		MenuPosition: et.MenuPosition,
		Fields:       mapEntityTypeFields(et.Edges.Fields),
	}

	if et.Color != "" {
		s.Color = lo.ToPtr(et.Color)
	}
	if et.Icon != "" {
		s.Icon = lo.ToPtr(et.Icon)
	}

	if et.Edges.DefaultTemplate != nil {
		tmpl := et.Edges.DefaultTemplate
		id := tmpl.ID
		s.DefaultTemplateID = &id
		summary := EntityTemplateSummary{
			ID:          tmpl.ID,
			Name:        tmpl.Name,
			Description: tmpl.Description,
			CreatedAt:   tmpl.CreatedAt,
			UpdatedAt:   tmpl.UpdatedAt,
		}
		s.DefaultTemplate = &summary
	}

	return s
}

func (r *EntityTypeRepository) publishMutationEvent(gid uuid.UUID) {
	if r.bus != nil {
		r.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

// GetAll returns all entity types for a group.
func (r *EntityTypeRepository) GetAll(ctx context.Context, gid uuid.UUID) ([]EntityTypeSummary, error) {
	types, err := r.db.EntityType.Query().
		Where(entitytype.HasGroupWith(group.ID(gid))).
		WithDefaultTemplate().
		WithFields(orderedTypeFields).
		Order(entitytype.ByName()).
		All(ctx)
	if err != nil {
		return nil, err
	}

	return lo.Map(types, func(et *ent.EntityType, _ int) EntityTypeSummary {
		return mapEntityTypeSummary(et)
	}), nil
}

// Create creates a new entity type for a group.
func (r *EntityTypeRepository) Create(ctx context.Context, gid uuid.UUID, data EntityTypeCreate) (EntityTypeSummary, error) {
	normalizedColor, err := validate.NormalizeHexColor(data.Color)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	if data.DefaultTemplateID != nil {
		if err := assertEntityTemplateInGroup(ctx, r.db.EntityTemplate, gid, *data.DefaultTemplateID); err != nil {
			return EntityTypeSummary{}, err
		}
	}

	fields, err := normalizeTypeFields(data.Fields)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	capabilities := defaultCapabilities(data.IsLocation)
	if data.Capabilities != nil {
		capabilities = *data.Capabilities
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := tx.EntityType.Create().
		SetName(data.Name).
		SetNillableColor(normalizedColor).
		SetNillableIcon(data.Icon).
		SetGroupID(gid)
	setCapabilities(q.Mutation(), capabilities)

	if data.DefaultTemplateID != nil && *data.DefaultTemplateID != uuid.Nil {
		q.SetDefaultTemplateID(*data.DefaultTemplateID)
	}

	et, err := q.Save(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	if err := syncTypeFieldsTx(ctx, tx, et.ID, fields); err != nil {
		return EntityTypeSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return EntityTypeSummary{}, err
	}

	r.publishMutationEvent(gid)
	return r.getOne(ctx, gid, et.ID)
}

// Update updates an existing entity type.
func (r *EntityTypeRepository) Update(ctx context.Context, gid uuid.UUID, data EntityTypeUpdate) (EntityTypeSummary, error) {
	normalizedColor, err := validate.NormalizeHexColor(data.Color)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	if data.DefaultTemplateID != nil {
		if err := assertEntityTemplateInGroup(ctx, r.db.EntityTemplate, gid, *data.DefaultTemplateID); err != nil {
			return EntityTypeSummary{}, err
		}
	}

	fields, err := normalizeTypeFields(data.Fields)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	current, err := r.getOne(ctx, gid, data.ID)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	capabilities := current.Capabilities
	if data.Capabilities != nil {
		capabilities = *data.Capabilities
	} else if data.IsLocation != current.IsLocation {
		capabilities = defaultCapabilities(data.IsLocation)
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := tx.EntityType.Update().
		Where(
			entitytype.ID(data.ID),
			entitytype.HasGroupWith(group.ID(gid)),
		).
		SetName(data.Name)
	setCapabilities(q.Mutation(), capabilities)

	if normalizedColor != nil {
		q.SetColor(*normalizedColor)
	} else {
		q.ClearColor()
	}
	if data.Icon != nil {
		q.SetIcon(*data.Icon)
	} else {
		q.ClearIcon()
	}

	if data.DefaultTemplateID != nil && *data.DefaultTemplateID != uuid.Nil {
		q.SetDefaultTemplateID(*data.DefaultTemplateID)
	} else {
		q.ClearDefaultTemplate()
	}

	// Keep this write first in the transaction, see EntityRepository.UpdateByGroup
	if _, err = q.Save(ctx); err != nil {
		return EntityTypeSummary{}, err
	}
	if data.Fields != nil {
		if err := syncTypeFieldsTx(ctx, tx, data.ID, fields); err != nil {
			return EntityTypeSummary{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return EntityTypeSummary{}, err
	}

	r.publishMutationEvent(gid)
	return r.getOne(ctx, gid, data.ID)
}

// getOne is scoped to the group, so a foreign ID is not found.
func (r *EntityTypeRepository) getOne(ctx context.Context, gid, id uuid.UUID) (EntityTypeSummary, error) {
	et, err := r.db.EntityType.Query().
		Where(
			entitytype.ID(id),
			entitytype.HasGroupWith(group.ID(gid)),
		).
		WithDefaultTemplate().
		WithFields(orderedTypeFields).
		Only(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}
	return mapEntityTypeSummary(et), nil
}

// Delete deletes an entity type by ID, verified to belong to the specified group.
func (r *EntityTypeRepository) Delete(ctx context.Context, gid uuid.UUID, id uuid.UUID) error {
	_, err := r.db.EntityType.Delete().
		Where(
			entitytype.ID(id),
			entitytype.HasGroupWith(group.ID(gid)),
		).Exec(ctx)
	if err != nil {
		return err
	}

	r.publishMutationEvent(gid)
	return nil
}

// SetMenu puts the given types in the Create menu, in this order, and takes
// all others out.
func (r *EntityTypeRepository) SetMenu(ctx context.Context, gid uuid.UUID, ids []uuid.UUID) ([]EntityTypeSummary, error) {
	if len(lo.Uniq(ids)) != len(ids) {
		return nil, validate.NewFieldErrors(validate.NewFieldError("ids", "an entity type can only be in the menu once"))
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	err = tx.EntityType.Update().
		Where(entitytype.HasGroupWith(group.ID(gid)), entitytype.IDNotIn(ids...)).
		ClearMenuPosition().
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		n, err := tx.EntityType.Update().
			Where(entitytype.ID(id), entitytype.HasGroupWith(group.ID(gid))).
			SetMenuPosition(i).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, &ent.NotFoundError{}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	r.publishMutationEvent(gid)
	return r.GetAll(ctx, gid)
}

// GetDefault returns the group's oldest item or location type, see
// LocationTypes, and creates one if there is none.
func (r *EntityTypeRepository) GetDefault(ctx context.Context, gid uuid.UUID, isLocation bool) (EntityTypeSummary, error) {
	where := LocationTypes()
	if !isLocation {
		where = entitytype.Not(where)
	}
	et, err := r.db.EntityType.Query().
		Where(entitytype.HasGroupWith(group.ID(gid)), where).
		WithDefaultTemplate().
		Order(entitytype.ByCreatedAt(), entitytype.ByID()).
		First(ctx)
	if ent.IsNotFound(err) {
		return r.createDefault(ctx, gid, isLocation)
	}
	if err != nil {
		return EntityTypeSummary{}, err
	}

	return mapEntityTypeSummary(et), nil
}

// createDefault adds the "Item" or "Location" type a new collection starts
// with and puts it in the Create menu.
func (r *EntityTypeRepository) createDefault(ctx context.Context, gid uuid.UUID, isLocation bool) (EntityTypeSummary, error) {
	name, position := "Item", 0
	if isLocation {
		name, position = "Location", 1
	}
	q := r.db.EntityType.Create().
		SetName(name).
		SetMenuPosition(position).
		SetGroupID(gid)
	setCapabilities(q.Mutation(), defaultCapabilities(isLocation))
	et, err := q.Save(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	r.publishMutationEvent(gid)
	return mapEntityTypeSummary(et), nil
}
