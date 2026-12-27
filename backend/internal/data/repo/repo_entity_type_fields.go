package repo

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytypefield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// A custom field value belongs to a definition when the entity's type defines a
// field with the same name and the value fits its kind. Anything else is a
// free-form field, so changing types or definitions never drops a value.

// EntityTypeFieldData is one field defined by an entity type. Order in the list
// is the display order.
type EntityTypeFieldData struct {
	ID           uuid.UUID `json:"id"           extensions:"x-nullable,x-omitempty"`
	Name         string    `json:"name"         validate:"required,max_bytes=255"`
	Type         string    `json:"type"         validate:"entity_field_type"`
	Required     bool      `json:"required"`
	DefaultValue string    `json:"defaultValue" validate:"max_bytes=500"`
}

func mapEntityTypeFields(defs []*ent.EntityTypeField) []EntityTypeFieldData {
	return lo.Map(defs, func(d *ent.EntityTypeField, _ int) EntityTypeFieldData {
		return EntityTypeFieldData{
			ID:           d.ID,
			Name:         d.Name,
			Type:         d.Type.String(),
			Required:     d.Required,
			DefaultValue: d.DefaultValue,
		}
	})
}

func orderedTypeFields(q *ent.EntityTypeFieldQuery) {
	q.Order(entitytypefield.ByPosition(), entitytypefield.ByCreatedAt())
}

type typedFieldValue struct {
	number  float64
	boolean bool
}

// Leading zeros are left out, "007" is an identifier rather than a number.
var plainNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func parseFieldValue(kind, text string) (typedFieldValue, bool) {
	var v typedFieldValue
	switch kind {
	case "number":
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(n, 0) || !plainNumber.MatchString(text) {
			return v, false
		}
		v.number = n
	case "boolean":
		if text != "true" && text != "false" {
			return v, false
		}
		v.boolean = text == "true"
	case "time":
		_, err := time.Parse(time.DateOnly, text)
		return v, err == nil
	}
	return v, true
}

// fieldText is the value as text. Older clients may only send the typed value.
func fieldText(f EntityFieldData) string {
	if f.TextValue != "" {
		return f.TextValue
	}
	switch f.Type {
	case "number":
		return strconv.FormatFloat(f.NumberValue, 'f', -1, 64)
	case "boolean":
		return strconv.FormatBool(f.BooleanValue)
	}
	return ""
}

func fieldTime(f EntityFieldData) (time.Time, bool) {
	if f.Type != "time" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.DateOnly, f.TextValue)
	return t, err == nil
}

// linkFields matches values to definitions. Matched values take the kind of
// their definition, and are dropped when blank.
func linkFields(fields []EntityFieldData, defs []*ent.EntityTypeField) []EntityFieldData {
	byName := lo.KeyBy(defs, func(d *ent.EntityTypeField) string { return d.Name })

	out := make([]EntityFieldData, 0, len(fields))
	for _, f := range fields {
		f.DefinitionID = nil
		def, ok := byName[f.Name]
		if !ok {
			out = append(out, f)
			continue
		}

		text := fieldText(f)
		if text == "" {
			continue
		}
		value, ok := parseFieldValue(def.Type.String(), text)
		if !ok {
			out = append(out, f)
			continue
		}

		f.DefinitionID = lo.ToPtr(def.ID)
		f.Type = def.Type.String()
		f.TextValue = text
		f.NumberValue = value.number
		f.BooleanValue = value.boolean
		out = append(out, f)
		// One value per definition, further ones stay free-form
		delete(byName, f.Name)
	}
	return out
}

func withFieldDefaults(fields []EntityFieldData, defs []*ent.EntityTypeField) []EntityFieldData {
	names := lo.SliceToMap(fields, func(f EntityFieldData) (string, bool) { return f.Name, true })
	for _, d := range defs {
		if d.DefaultValue != "" && !names[d.Name] {
			fields = append(fields, EntityFieldData{Type: d.Type.String(), Name: d.Name, TextValue: d.DefaultValue})
		}
	}
	return fields
}

func queryTypeFields(ctx context.Context, c *ent.EntityTypeFieldClient, typeID uuid.UUID) ([]*ent.EntityTypeField, error) {
	q := c.Query().Where(entitytypefield.HasEntityTypeWith(entitytype.ID(typeID)))
	orderedTypeFields(q)
	return q.All(ctx)
}

// currentTypeID returns want, or the type the entity already has when unset.
func currentTypeID(ctx context.Context, c *ent.EntityClient, gid, entityID, want uuid.UUID) (uuid.UUID, error) {
	if want != uuid.Nil {
		return want, nil
	}
	return c.Query().
		Where(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))).
		QueryEntityType().
		OnlyID(ctx)
}

// PrepareNewFields fills in defaults for the fields a new entity leaves out.
func (r *EntityRepository) PrepareNewFields(ctx context.Context, gid, typeID uuid.UUID, fields []EntityFieldData) ([]EntityFieldData, error) {
	defs, err := r.newEntityTypeFields(ctx, gid, typeID)
	if err != nil {
		return nil, err
	}
	return withFieldDefaults(fields, defs), nil
}

func (r *EntityRepository) newEntityTypeFields(ctx context.Context, gid, typeID uuid.UUID) ([]*ent.EntityTypeField, error) {
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, typeID); err != nil {
		return nil, err
	}
	if typeID == uuid.Nil {
		var err error
		if typeID, err = r.resolveDefaultEntityType(ctx, gid, false); err != nil {
			return nil, err
		}
	}
	return queryTypeFields(ctx, r.db.EntityTypeField, typeID)
}

// ValidateRequiredFields rejects fields that miss a required value. It is only
// called for requests from people, so imports can still bring in partial data.
// entityID is Nil for a new entity.
func (r *EntityRepository) ValidateRequiredFields(ctx context.Context, gid, entityID, typeID uuid.UUID, fields []EntityFieldData) error {
	var defs []*ent.EntityTypeField
	var err error
	if entityID == uuid.Nil {
		defs, err = r.newEntityTypeFields(ctx, gid, typeID)
	} else {
		if err = assertEntityTypeInGroup(ctx, r.db.EntityType, gid, typeID); err != nil {
			return err
		}
		if typeID, err = currentTypeID(ctx, r.db.Entity, gid, entityID, typeID); err == nil {
			defs, err = queryTypeFields(ctx, r.db.EntityTypeField, typeID)
		}
	}
	if err != nil {
		return err
	}

	linked := make(map[uuid.UUID]bool)
	for _, f := range linkFields(fields, defs) {
		if f.DefinitionID != nil {
			linked[*f.DefinitionID] = true
		}
	}

	var errs validate.FieldErrors
	for _, d := range defs {
		// An unset boolean reads as no
		if d.Required && d.Type != entitytypefield.TypeBoolean && !linked[d.ID] {
			errs = errs.Append(d.Name, "a valid value is required")
		}
	}
	if !errs.Nil() {
		return errs
	}
	return nil
}

func createEntityField(tx *ent.Tx, entityID uuid.UUID, f EntityFieldData) *ent.EntityFieldCreate {
	q := tx.EntityField.Create().
		SetEntityID(entityID).
		SetType(entityfield.Type(f.Type)).
		SetName(f.Name).
		SetTextValue(f.TextValue).
		SetNumberValue(f.NumberValue).
		SetBooleanValue(f.BooleanValue).
		SetNillableDefinitionID(f.DefinitionID)
	if t, ok := fieldTime(f); ok {
		q.SetTimeValue(t)
	}
	return q
}

// relinkEntityFields matches the stored fields of an entity again after its type
// changed to typeID. Nil means it did not change.
func relinkEntityFields(ctx context.Context, tx *ent.Tx, gid, entityID, typeID uuid.UUID) error {
	if typeID == uuid.Nil {
		return nil
	}
	defs, err := queryTypeFields(ctx, tx.EntityTypeField, typeID)
	if err != nil {
		return err
	}
	rows, err := tx.EntityField.Query().
		Where(entityfield.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid)))).
		Order(entityfield.ByCreatedAt()).
		All(ctx)
	if err != nil {
		return err
	}

	linked := lo.KeyBy(linkFields(mapEntityFields(rows), defs), func(f EntityFieldData) uuid.UUID { return f.ID })
	for _, row := range rows {
		// Blank fields are missing from linked and stay as they are
		if err := setFieldLink(ctx, tx, row.ID, linked[row.ID]); err != nil {
			return err
		}
	}
	return nil
}

func setFieldLink(ctx context.Context, tx *ent.Tx, rowID uuid.UUID, f EntityFieldData) error {
	q := tx.EntityField.UpdateOneID(rowID)
	if f.DefinitionID == nil {
		return q.ClearDefinition().Exec(ctx)
	}
	q.SetDefinitionID(*f.DefinitionID).
		SetType(entityfield.Type(f.Type)).
		SetTextValue(f.TextValue).
		SetNumberValue(f.NumberValue).
		SetBooleanValue(f.BooleanValue)
	if t, ok := fieldTime(f); ok {
		q.SetTimeValue(t)
	}
	return q.Exec(ctx)
}

// linkExistingValues hands free-form fields to a new or renamed definition.
func linkExistingValues(ctx context.Context, tx *ent.Tx, typeID uuid.UUID, def *ent.EntityTypeField) error {
	rows, err := tx.EntityField.Query().
		Where(
			entityfield.Name(def.Name),
			entityfield.Not(entityfield.HasDefinition()),
			entityfield.HasEntityWith(
				entity.HasEntityTypeWith(entitytype.ID(typeID)),
				entity.Not(entity.HasFieldsWith(entityfield.HasDefinitionWith(entitytypefield.ID(def.ID)))),
			),
		).
		WithEntity().
		Order(entityfield.ByCreatedAt()).
		All(ctx)
	if err != nil {
		return err
	}

	for _, sameEntity := range lo.GroupBy(rows, func(f *ent.EntityField) uuid.UUID { return f.Edges.Entity.ID }) {
		for _, f := range linkFields(mapEntityFields(sameEntity), []*ent.EntityTypeField{def}) {
			if f.DefinitionID == nil {
				continue
			}
			if err := setFieldLink(ctx, tx, f.ID, f); err != nil {
				return err
			}
		}
	}
	return nil
}

func normalizeTypeFields(fields []EntityTypeFieldData) ([]EntityTypeFieldData, error) {
	var errs validate.FieldErrors
	seen := make(map[string]bool, len(fields))
	out := make([]EntityTypeFieldData, 0, len(fields))
	for i, f := range fields {
		key := fmt.Sprintf("fields[%d]", i)
		f.Name = strings.TrimSpace(f.Name)
		switch {
		case f.Name == "" || len(f.Name) > 255:
			errs = errs.Append(key+".name", "name is required and must be at most 255 bytes")
		case seen[f.Name]:
			errs = errs.Append(key+".name", fmt.Sprintf("%q is used more than once", f.Name))
		}
		seen[f.Name] = true

		if entitytypefield.TypeValidator(entitytypefield.Type(f.Type)) != nil {
			errs = errs.Append(key+".type", "unknown field type")
		} else if f.DefaultValue != "" {
			if _, ok := parseFieldValue(f.Type, f.DefaultValue); !ok || len(f.DefaultValue) > 500 {
				errs = errs.Append(key+".defaultValue", "default does not fit the field type")
			}
		}
		out = append(out, f)
	}
	if !errs.Nil() {
		return nil, errs
	}
	return out, nil
}

// syncTypeFieldsTx makes the type's definitions match fields, which must be
// normalized.
func syncTypeFieldsTx(ctx context.Context, tx *ent.Tx, typeID uuid.UUID, fields []EntityTypeFieldData) error {
	existing, err := queryTypeFields(ctx, tx.EntityTypeField, typeID)
	if err != nil {
		return err
	}
	byID := lo.KeyBy(existing, func(d *ent.EntityTypeField) uuid.UUID { return d.ID })

	keep := make(map[uuid.UUID]bool, len(fields))
	for i, f := range fields {
		if f.ID == uuid.Nil {
			continue
		}
		key := fmt.Sprintf("fields[%d]", i)
		current, ok := byID[f.ID]
		if !ok || keep[f.ID] {
			return validate.NewFieldErrors(validate.NewFieldError(key+".id", "field does not belong to this entity type"))
		}
		if current.Type.String() != f.Type {
			return validate.NewFieldErrors(validate.NewFieldError(key+".type", "the type of an existing field cannot be changed"))
		}
		keep[f.ID] = true
	}

	// Removed first, so their values are free for a new field with the same name
	for _, d := range existing {
		if keep[d.ID] {
			continue
		}
		if err := tx.EntityField.Update().
			Where(entityfield.HasDefinitionWith(entitytypefield.ID(d.ID))).
			ClearDefinition().
			Exec(ctx); err != nil {
			return err
		}
		if err := tx.EntityTypeField.DeleteOneID(d.ID).Exec(ctx); err != nil {
			return err
		}
	}

	var changed []*ent.EntityTypeField
	for i, f := range fields {
		if f.ID == uuid.Nil {
			def, err := tx.EntityTypeField.Create().
				SetEntityTypeID(typeID).
				SetName(f.Name).
				SetType(entitytypefield.Type(f.Type)).
				SetPosition(i).
				SetRequired(f.Required).
				SetDefaultValue(f.DefaultValue).
				Save(ctx)
			if err != nil {
				return err
			}
			changed = append(changed, def)
			continue
		}

		def, err := tx.EntityTypeField.UpdateOneID(f.ID).
			SetName(f.Name).
			SetPosition(i).
			SetRequired(f.Required).
			SetDefaultValue(f.DefaultValue).
			Save(ctx)
		if err != nil {
			return err
		}
		if byID[f.ID].Name == f.Name {
			continue
		}
		if err := tx.EntityField.Update().
			Where(entityfield.HasDefinitionWith(entitytypefield.ID(f.ID))).
			SetName(f.Name).
			Exec(ctx); err != nil {
			return err
		}
		changed = append(changed, def)
	}

	for _, def := range changed {
		if err := linkExistingValues(ctx, tx, typeID, def); err != nil {
			return err
		}
	}
	return nil
}

// PrepareTemplateFields settles which value a defined field gets when an entity
// is created from a template: the one from the request, else the template's, else
// the default. A blank value in the request counts, it means the field was cleared.
func (r *EntityRepository) PrepareTemplateFields(ctx context.Context, gid, typeID uuid.UUID, merged, requested []EntityFieldData) ([]EntityFieldData, error) {
	defs, err := r.newEntityTypeFields(ctx, gid, typeID)
	if err != nil {
		return nil, err
	}

	defined := lo.SliceToMap(defs, func(d *ent.EntityTypeField) (string, bool) { return d.Name, true })
	sent := lo.SliceToMap(requested, func(f EntityFieldData) (string, bool) { return f.Name, defined[f.Name] })
	fields := lo.Filter(merged, func(f EntityFieldData, _ int) bool { return !sent[f.Name] })
	fields = append(fields, lo.Filter(requested, func(f EntityFieldData, _ int) bool { return sent[f.Name] })...)
	return withFieldDefaults(fields, defs), nil
}
