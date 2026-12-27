package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

const (
	kindNumber   = "number"
	fieldVoltage = "Voltage"
)

func useTypeWithFields(t *testing.T, fields ...EntityTypeFieldData) EntityTypeSummary {
	t.Helper()
	et, err := tRepos.EntityTypes.Create(context.Background(), tGroup.ID, EntityTypeCreate{Name: fk.Str(10), Fields: fields})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.EntityTypes.Delete(context.Background(), tGroup.ID, et.ID) })
	return et
}

func useEntityOfType(t *testing.T, typeID uuid.UUID, fields ...EntityFieldData) EntityOut {
	t.Helper()
	e, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{Name: fk.Str(10), EntityTypeID: typeID, Fields: fields})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), e.ID) })
	return e
}

func updateTypeFields(t *testing.T, et EntityTypeSummary, fields []EntityTypeFieldData) EntityTypeSummary {
	t.Helper()
	out, err := tRepos.EntityTypes.Update(context.Background(), tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: et.Name, Fields: fields})
	require.NoError(t, err)
	return out
}

func fieldNamed(t *testing.T, id uuid.UUID, name string) EntityFieldData {
	t.Helper()
	e, err := tRepos.Entities.GetOne(context.Background(), id)
	require.NoError(t, err)
	matches := lo.Filter(e.Fields, func(f EntityFieldData, _ int) bool { return f.Name == name })
	require.Len(t, matches, 1)
	return matches[0]
}

func TestParseFieldValue(t *testing.T) {
	for _, tc := range []struct {
		kind, text string
		want       bool
	}{
		{"text", "anything", true},
		{kindNumber, "18", true},
		{kindNumber, "-1.50", true},
		{kindNumber, "007", false},
		{kindNumber, "1e5", false},
		{kindNumber, "NaN", false},
		{kindNumber, "18V", false},
		{"boolean", "true", true},
		{"boolean", "yes", false},
		{"time", "2026-02-28", true},
		{"time", "2026-02-30", false},
	} {
		_, ok := parseFieldValue(tc.kind, tc.text)
		assert.Equal(t, tc.want, ok, "%s %q", tc.kind, tc.text)
	}
}

func TestEntityTypeFields_OrderAndValidation(t *testing.T) {
	ctx := context.Background()
	et := useTypeWithFields(t,
		EntityTypeFieldData{Name: " B ", Type: "text"},
		EntityTypeFieldData{Name: "A", Type: kindNumber, Required: true, DefaultValue: "1.5"},
	)
	require.Len(t, et.Fields, 2)
	assert.Equal(t, []string{"B", "A"}, lo.Map(et.Fields, func(f EntityTypeFieldData, _ int) string { return f.Name }))

	et = updateTypeFields(t, et, []EntityTypeFieldData{et.Fields[1], et.Fields[0]})
	assert.Equal(t, "A", et.Fields[0].Name)
	assert.True(t, et.Fields[0].Required)

	// Clients that don't know about fields leave them alone
	et = updateTypeFields(t, et, nil)
	assert.Len(t, et.Fields, 2)

	changedKind := et.Fields[0]
	changedKind.Type = "text"
	for name, fields := range map[string][]EntityTypeFieldData{
		"duplicate name":  {{Name: "X", Type: "text"}, {Name: "X", Type: kindNumber}},
		"empty name":      {{Name: " ", Type: "text"}},
		"unknown type":    {{Name: "X", Type: "color"}},
		"bad default":     {{Name: "X", Type: kindNumber, DefaultValue: "red"}},
		"changed kind":    {changedKind},
		"unknown id":      {{ID: uuid.New(), Name: "X", Type: "text"}},
		"same field sent": {et.Fields[0], {ID: et.Fields[0].ID, Name: "Y", Type: kindNumber}},
	} {
		_, err := tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: et.Name, Fields: fields})
		assert.True(t, validate.IsFieldError(err), name)
	}

	assert.Empty(t, updateTypeFields(t, et, []EntityTypeFieldData{}).Fields)
}

func TestEntityFields_DefaultsAndLinking(t *testing.T) {
	et := useTypeWithFields(t,
		EntityTypeFieldData{Name: fieldVoltage, Type: kindNumber, DefaultValue: "18"},
		EntityTypeFieldData{Name: "Bought", Type: "time"},
	)

	withDefault := useEntityOfType(t, et.ID)
	voltage := fieldNamed(t, withDefault.ID, fieldVoltage)
	assert.Equal(t, "18", voltage.TextValue)
	assert.InDelta(t, 18, voltage.NumberValue, 0)
	assert.Equal(t, et.Fields[0].ID, *voltage.DefinitionID)

	e := useEntityOfType(t, et.ID,
		EntityFieldData{Name: fieldVoltage, Type: kindNumber, NumberValue: 12},
		EntityFieldData{Name: "Bought", Type: "text", TextValue: "last week"},
		EntityFieldData{Name: "Colour", Type: "text", TextValue: "Blue"},
	)
	assert.Equal(t, "12", fieldNamed(t, e.ID, fieldVoltage).TextValue)
	bought := fieldNamed(t, e.ID, "Bought")
	assert.Nil(t, bought.DefinitionID)
	assert.Equal(t, "last week", bought.TextValue)
	assert.Nil(t, fieldNamed(t, e.ID, "Colour").DefinitionID)
}

func TestEntityFields_DefinitionLifecycleKeepsValues(t *testing.T) {
	et := useTypeWithFields(t)
	e := useEntityOfType(t, et.ID,
		EntityFieldData{Name: fieldVoltage, Type: "text", TextValue: "18"},
		EntityFieldData{Name: "Code", Type: "text", TextValue: "007"},
	)

	// Added: values that fit are picked up, "007" is not a number
	et = updateTypeFields(t, et, []EntityTypeFieldData{{Name: fieldVoltage, Type: kindNumber}, {Name: "Code", Type: kindNumber}})
	voltage := fieldNamed(t, e.ID, fieldVoltage)
	require.NotNil(t, voltage.DefinitionID)
	assert.InDelta(t, 18, voltage.NumberValue, 0)
	code := fieldNamed(t, e.ID, "Code")
	assert.Nil(t, code.DefinitionID)
	assert.Equal(t, "007", code.TextValue)

	// Renamed: the value follows
	et.Fields[0].Name = "Volts"
	et = updateTypeFields(t, et, et.Fields[:1])
	assert.Equal(t, et.Fields[0].ID, *fieldNamed(t, e.ID, "Volts").DefinitionID)

	// Deleted: the value stays as a free-form field
	et = updateTypeFields(t, et, []EntityTypeFieldData{})
	volts := fieldNamed(t, e.ID, "Volts")
	assert.Nil(t, volts.DefinitionID)
	assert.Equal(t, "18", volts.TextValue)

	// Added back: linked again
	updateTypeFields(t, et, []EntityTypeFieldData{{Name: "Volts", Type: kindNumber}})
	assert.NotNil(t, fieldNamed(t, e.ID, "Volts").DefinitionID)
}

func TestEntityFields_ChangeType(t *testing.T) {
	ctx := context.Background()
	from := useTypeWithFields(t, EntityTypeFieldData{Name: fieldVoltage, Type: kindNumber}, EntityTypeFieldData{Name: "Brand", Type: "text"})
	to := useTypeWithFields(t, EntityTypeFieldData{Name: fieldVoltage, Type: "text"})
	e := useEntityOfType(t, from.ID,
		EntityFieldData{Name: fieldVoltage, Type: kindNumber, TextValue: "18"},
		EntityFieldData{Name: "Brand", Type: "text", TextValue: "Acme"},
	)

	check := func(typ EntityTypeSummary, brandLinked bool) {
		t.Helper()
		voltage := fieldNamed(t, e.ID, fieldVoltage)
		require.NotNil(t, voltage.DefinitionID)
		assert.Equal(t, typ.Fields[0].ID, *voltage.DefinitionID)
		assert.Equal(t, "18", voltage.TextValue)
		brand := fieldNamed(t, e.ID, "Brand")
		assert.Equal(t, brandLinked, brand.DefinitionID != nil)
		assert.Equal(t, "Acme", brand.TextValue)
	}

	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{EntityTypeID: to.ID}))
	check(to, false)

	current, err := tRepos.Entities.GetOne(ctx, e.ID)
	require.NoError(t, err)
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, EntityUpdate{
		ID: e.ID, Name: e.Name, EntityTypeID: from.ID, Fields: current.Fields,
	})
	require.NoError(t, err)
	check(from, true)

	dup, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, e.ID, DuplicateOptions{CopyCustomFields: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(ctx, dup.ID) })
	assert.Equal(t, from.Fields[1].ID, *fieldNamed(t, dup.ID, "Brand").DefinitionID)
}

func TestEntityFields_Required(t *testing.T) {
	ctx := context.Background()
	et := useTypeWithFields(t,
		EntityTypeFieldData{Name: fieldVoltage, Type: kindNumber, Required: true},
		EntityTypeFieldData{Name: "Cordless", Type: "boolean", Required: true},
	)
	e := useEntityOfType(t, et.ID)

	for _, tc := range []struct {
		value string
		ok    bool
	}{{"", false}, {"abc", false}, {"0", true}} {
		fields := []EntityFieldData{{Name: fieldVoltage, Type: "text", TextValue: tc.value}}
		for _, id := range []uuid.UUID{uuid.Nil, e.ID} {
			err := tRepos.Entities.ValidateRequiredFields(ctx, tGroup.ID, id, et.ID, fields)
			if tc.ok {
				require.NoError(t, err)
			} else {
				assert.True(t, validate.IsFieldError(err), "%q", tc.value)
			}
		}
	}
}

func TestPrepareTemplateFields(t *testing.T) {
	et := useTypeWithFields(t,
		EntityTypeFieldData{Name: fieldVoltage, Type: kindNumber, DefaultValue: "12"},
		EntityTypeFieldData{Name: "Brand", Type: "text", DefaultValue: "Acme"},
		EntityTypeFieldData{Name: "Origin", Type: "text"},
	)
	template := []EntityFieldData{{Name: fieldVoltage, Type: "text", TextValue: "18"}, {Name: "Origin", Type: "text", TextValue: "DE"}}
	requested := []EntityFieldData{{Name: "Origin", Type: "text"}}

	fields, err := tRepos.Entities.PrepareTemplateFields(context.Background(), tGroup.ID, et.ID, append(template, requested...), requested)
	require.NoError(t, err)
	values := lo.SliceToMap(fields, func(f EntityFieldData) (string, string) { return f.Name, f.TextValue })
	assert.Equal(t, map[string]string{fieldVoltage: "18", "Brand": "Acme", "Origin": ""}, values)
	assert.Len(t, fields, 3)
}
