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
	}

	EntityTypeUpdate struct {
		ID                uuid.UUID  `json:"id"`
		Name              string     `json:"name"`
		IsLocation        bool       `json:"isLocation"`
		Color             *string    `json:"color,omitempty"             extensions:"x-nullable,x-omitempty"`
		Icon              *string    `json:"icon,omitempty"              extensions:"x-nullable,x-omitempty"`
		DefaultTemplateID *uuid.UUID `json:"defaultTemplateId,omitempty"`
	}

	EntityTypeSummary struct {
		ID                uuid.UUID              `json:"id"`
		Name              string                 `json:"name"`
		Description       string                 `json:"description"`
		IsLocation        bool                   `json:"isLocation"`
		Color             *string                `json:"color,omitempty"             extensions:"x-nullable,x-omitempty"`
		Icon              *string                `json:"icon,omitempty"              extensions:"x-nullable,x-omitempty"`
		DefaultTemplateID *uuid.UUID             `json:"defaultTemplateId,omitempty"`
		DefaultTemplate   *EntityTemplateSummary `json:"defaultTemplate,omitempty"`
		CreatedAt         time.Time              `json:"createdAt"`
		UpdatedAt         time.Time              `json:"updatedAt"`
	}
)

func mapEntityTypeSummary(et *ent.EntityType) EntityTypeSummary {
	s := EntityTypeSummary{
		ID:          et.ID,
		Name:        et.Name,
		Description: et.Description,
		IsLocation:  et.IsLocation,
		CreatedAt:   et.CreatedAt,
		UpdatedAt:   et.UpdatedAt,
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

	q := r.db.EntityType.Create().
		SetName(data.Name).
		SetIsLocation(data.IsLocation).
		SetNillableColor(normalizedColor).
		SetNillableIcon(data.Icon).
		SetGroupID(gid)

	if data.DefaultTemplateID != nil && *data.DefaultTemplateID != uuid.Nil {
		q.SetDefaultTemplateID(*data.DefaultTemplateID)
	}

	et, err := q.Save(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	r.publishMutationEvent(gid)
	return mapEntityTypeSummary(et), nil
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

	q := r.db.EntityType.Update().
		Where(
			entitytype.ID(data.ID),
			entitytype.HasGroupWith(group.ID(gid)),
		).
		SetName(data.Name).
		SetIsLocation(data.IsLocation)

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

	_, err = q.Save(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	// Re-read with the same group scope as the update: a foreign ID matches zero
	// rows above without error, so an unscoped read here would return another
	// group's entity type to the caller.
	et, err := r.db.EntityType.Query().
		Where(
			entitytype.ID(data.ID),
			entitytype.HasGroupWith(group.ID(gid)),
		).
		WithDefaultTemplate().
		Only(ctx)
	if err != nil {
		return EntityTypeSummary{}, err
	}

	r.publishMutationEvent(gid)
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

// GetDefault returns the first entity type matching the isLocation flag for the group.
// If none exists, it creates a default one.
func (r *EntityTypeRepository) GetDefault(ctx context.Context, gid uuid.UUID, isLocation bool) (EntityTypeSummary, error) {
	et, err := r.db.EntityType.Query().
		Where(
			entitytype.HasGroupWith(group.ID(gid)),
			entitytype.IsLocation(isLocation),
		).
		WithDefaultTemplate().
		Order(entitytype.ByCreatedAt()).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			// Create a default entity type
			name := "Item"
			if isLocation {
				name = "Location"
			}
			return r.Create(ctx, gid, EntityTypeCreate{
				Name:       name,
				IsLocation: isLocation,
			})
		}
		return EntityTypeSummary{}, err
	}

	return mapEntityTypeSummary(et), nil
}
