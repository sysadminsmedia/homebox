package repo

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func containerFactory() EntityCreate {
	return EntityCreate{
		Name:        fk.Str(10),
		Description: fk.Str(100),
	}
}

func entityFactory() EntityCreate {
	return EntityCreate{
		Name:        fk.Str(10),
		Description: fk.Str(100),
	}
}

// useContainerEntityType creates or gets a default location entity type for the test group.
func useContainerEntityType(t *testing.T) EntityTypeSummary {
	t.Helper()
	et, err := tRepos.EntityTypes.GetDefault(context.Background(), tGroup.ID, true)
	require.NoError(t, err)
	return et
}

// useItemEntityType creates or gets a default item entity type for the test group.
func useItemEntityType(t *testing.T) EntityTypeSummary {
	t.Helper()
	et, err := tRepos.EntityTypes.GetDefault(context.Background(), tGroup.ID, false)
	require.NoError(t, err)
	return et
}

func useEntities(t *testing.T, count int) []EntityOut {
	t.Helper()

	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	// Create a container entity
	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	entities := make([]EntityOut, count)
	for i := 0; i < count; i++ {
		itm := entityFactory()
		itm.ParentID = container.ID
		itm.EntityTypeID = itemET.ID

		e, err := tRepos.Entities.Create(context.Background(), tGroup.ID, itm)
		require.NoError(t, err)
		entities[i] = e
	}

	t.Cleanup(func() {
		for _, e := range entities {
			_ = tRepos.Entities.Delete(context.Background(), e.ID)
		}
		_ = tRepos.Entities.Delete(context.Background(), container.ID)
	})

	return entities
}

func TestEntityRepository_RecursiveRelationships(t *testing.T) {
	parent := useEntities(t, 1)[0]

	children := useEntities(t, 3)

	for _, child := range children {
		update := EntityUpdate{
			ID:          child.ID,
			ParentID:    parent.ID,
			Name:        "note-important",
			Description: "This is a note",
		}
		if child.EntityType != nil {
			update.EntityTypeID = child.EntityType.ID
		}

		// Append Parent ID
		_, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, update)
		require.NoError(t, err)

		// Check Parent ID
		updated, err := tRepos.Entities.GetOne(context.Background(), child.ID)
		require.NoError(t, err)
		assert.Equal(t, parent.ID, updated.Parent.ID)

		// Remove Parent ID
		update.ParentID = uuid.Nil
		_, err = tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, update)
		require.NoError(t, err)

		// Check Parent ID
		updated, err = tRepos.Entities.GetOne(context.Background(), child.ID)
		require.NoError(t, err)
		assert.Nil(t, updated.Parent)
	}
}

func TestEntityRepository_GetOne(t *testing.T) {
	entities := useEntities(t, 3)

	for _, e := range entities {
		result, err := tRepos.Entities.GetOne(context.Background(), e.ID)
		require.NoError(t, err)
		assert.Equal(t, e.ID, result.ID)
	}
}

func TestEntityRepository_CreateWithFields(t *testing.T) {
	itemType := useItemEntityType(t)
	created, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         "Discogs import",
		EntityTypeID: itemType.ID,
		Fields: []EntityFieldData{
			{Type: "text", Name: "Discogs Release ID", TextValue: "28577464"},
			{Type: "text", Name: "Format", TextValue: "2 x Vinyl; LP"},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), created.ID) })
	require.Len(t, created.Fields, 2)
	values := map[string]string{}
	for _, field := range created.Fields {
		values[field.Name] = field.TextValue
	}
	assert.Equal(t, "28577464", values["Discogs Release ID"])
	assert.Equal(t, "2 x Vinyl; LP", values["Format"])
}

func TestEntityRepository_GetAll(t *testing.T) {
	length := 10
	expected := useEntities(t, length)

	results, err := tRepos.Entities.GetAll(context.Background(), tGroup.ID)
	require.NoError(t, err)

	// Results include the container + the items
	assert.GreaterOrEqual(t, len(results), length)

	for _, e := range expected {
		found := false
		for _, r := range results {
			if e.ID == r.ID {
				found = true
				assert.Equal(t, e.Name, r.Name)
				assert.Equal(t, e.Description, r.Description)
			}
		}
		assert.True(t, found, "expected entity not found in results")
	}
}

func TestEntityRepository_Create(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	itm := entityFactory()
	itm.ParentID = container.ID
	itm.EntityTypeID = itemET.ID

	result, err := tRepos.Entities.Create(context.Background(), tGroup.ID, itm)
	require.NoError(t, err)
	assert.NotEmpty(t, result.ID)

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), result.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_Create_WithFractionalQuantity(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	itm := entityFactory()
	itm.ParentID = container.ID
	itm.EntityTypeID = itemET.ID
	itm.Quantity = 1.25

	result, err := tRepos.Entities.Create(context.Background(), tGroup.ID, itm)
	require.NoError(t, err)
	assert.NotEmpty(t, result.ID)
	assert.InDelta(t, 1.25, result.Quantity, 0.000001)

	fetched, err := tRepos.Entities.GetOne(context.Background(), result.ID)
	require.NoError(t, err)
	assert.InDelta(t, 1.25, fetched.Quantity, 0.000001)

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), result.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_Create_RejectsNonFiniteQuantity(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	itm := entityFactory()
	itm.ParentID = container.ID
	itm.EntityTypeID = itemET.ID
	itm.Quantity = math.NaN()

	_, err = tRepos.Entities.Create(context.Background(), tGroup.ID, itm)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid quantity: must be a finite number")

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_Create_WithParent(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)
	assert.NotEmpty(t, container.ID)

	itm := entityFactory()
	itm.ParentID = container.ID
	itm.EntityTypeID = itemET.ID

	// Create Resource
	result, err := tRepos.Entities.Create(context.Background(), tGroup.ID, itm)
	require.NoError(t, err)
	assert.NotEmpty(t, result.ID)

	// Get Resource
	foundEntity, err := tRepos.Entities.GetOne(context.Background(), result.ID)
	require.NoError(t, err)
	assert.Equal(t, result.ID, foundEntity.ID)
	assert.NotNil(t, foundEntity.Parent)
	assert.Equal(t, container.ID, foundEntity.Parent.ID)

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), result.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_Delete(t *testing.T) {
	entities := useEntities(t, 3)

	for _, e := range entities {
		err := tRepos.Entities.Delete(context.Background(), e.ID)
		require.NoError(t, err)
	}

	results, err := tRepos.Entities.GetAll(context.Background(), tGroup.ID)
	require.NoError(t, err)
	// After deleting items, only container(s) remain
	for _, e := range entities {
		for _, r := range results {
			assert.NotEqual(t, e.ID, r.ID)
		}
	}
}

func TestEntityRepository_Update_Tags(t *testing.T) {
	e := useEntities(t, 1)[0]
	tags := useTags(t, 3)

	tagsIDs := []uuid.UUID{tags[0].ID, tags[1].ID, tags[2].ID}

	type args struct {
		tagIds []uuid.UUID
	}

	tests := []struct {
		name string
		args args
		want []uuid.UUID
	}{
		{
			name: "add all tags",
			args: args{
				tagIds: tagsIDs,
			},
			want: tagsIDs,
		},
		{
			name: "update with one tag",
			args: args{
				tagIds: tagsIDs[:1],
			},
			want: tagsIDs[:1],
		},
		{
			name: "add one new tag to existing single tag",
			args: args{
				tagIds: tagsIDs[1:],
			},
			want: tagsIDs[1:],
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			updateData := EntityUpdate{
				ID:     e.ID,
				Name:   e.Name,
				TagIDs: tt.args.tagIds,
			}
			if e.EntityType != nil {
				updateData.EntityTypeID = e.EntityType.ID
			}

			updated, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, updateData)
			require.NoError(t, err)
			assert.Len(t, tt.want, len(updated.Tags))

			for _, tag := range updated.Tags {
				assert.Contains(t, tt.want, tag.ID)
			}
		})
	}
}

func TestEntityRepository_Update(t *testing.T) {
	entities := useEntities(t, 3)

	e := entities[0]

	estVal := 199.50
	estDate := types.DateFromTime(time.Now())
	estJustification := fk.Str(10)

	updateData := EntityUpdate{
		ID:                                e.ID,
		Name:                              e.Name,
		SerialNumber:                      fk.Str(10),
		TagIDs:                            nil,
		ModelNumber:                       fk.Str(10),
		Manufacturer:                      fk.Str(10),
		PurchaseDate:                      types.DateFromTime(time.Now()),
		PurchaseFrom:                      fk.Str(10),
		PurchasePrice:                     300.99,
		EstimatedMarketValue:              &estVal,
		EstimatedMarketValueDate:          estDate,
		EstimatedMarketValueJustification: estJustification,
		SoldDate:                          types.DateFromTime(time.Now()),
		SoldTo:                            fk.Str(10),
		SoldPrice:                         300.99,
		SoldNotes:                         fk.Str(10),
		Notes:                             fk.Str(10),
		WarrantyExpires:                   types.DateFromTime(time.Now()),
		WarrantyDetails:                   fk.Str(10),
		LifetimeWarranty:                  true,
	}
	if e.EntityType != nil {
		updateData.EntityTypeID = e.EntityType.ID
	}

	updatedEntity, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, updateData)
	require.NoError(t, err)

	got, err := tRepos.Entities.GetOne(context.Background(), updatedEntity.ID)
	require.NoError(t, err)

	assert.Equal(t, updateData.ID, got.ID)
	assert.Equal(t, updateData.Name, got.Name)
	assert.Equal(t, updateData.SerialNumber, got.SerialNumber)
	assert.Equal(t, updateData.ModelNumber, got.ModelNumber)
	assert.Equal(t, updateData.Manufacturer, got.Manufacturer)
	assert.Equal(t, updateData.PurchaseFrom, got.PurchaseFrom)
	assert.InDelta(t, updateData.PurchasePrice, got.PurchasePrice, 0.01)
	require.NotNil(t, got.EstimatedMarketValue)
	assert.InDelta(t, estVal, *got.EstimatedMarketValue, 0.01)
	assert.Equal(t, estDate.String(), got.EstimatedMarketValueDate.String())
	assert.Equal(t, estJustification, got.EstimatedMarketValueJustification)
	assert.Equal(t, updateData.SoldTo, got.SoldTo)
	assert.InDelta(t, updateData.SoldPrice, got.SoldPrice, 0.01)
	assert.Equal(t, updateData.SoldNotes, got.SoldNotes)
	assert.Equal(t, updateData.Notes, got.Notes)
	assert.Equal(t, updateData.WarrantyDetails, got.WarrantyDetails)
	assert.Equal(t, updateData.LifetimeWarranty, got.LifetimeWarranty)
}

func TestEntityRepository_EstimatedMarketValue_ZeroVsNilAndDuplicate(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]

	// Set to 0 (distinct from nil / unset)
	zero := 0.0
	valDate := types.DateFromString("2026-12-01")
	upd := EntityUpdate{
		ID:                                e.ID,
		Name:                              e.Name,
		Quantity:                          1,
		PurchasePrice:                     500,
		EstimatedMarketValue:              &zero,
		EstimatedMarketValueDate:          valDate,
		EstimatedMarketValueJustification: "Broken screen",
	}
	if e.EntityType != nil {
		upd.EntityTypeID = e.EntityType.ID
	}

	got, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, upd)
	require.NoError(t, err)
	require.NotNil(t, got.EstimatedMarketValue)
	assert.InDelta(t, 0.0, *got.EstimatedMarketValue, 0.001)
	assert.Equal(t, "2026-12-01", got.EstimatedMarketValueDate.String())
	assert.Equal(t, "Broken screen", got.EstimatedMarketValueJustification)

	// Duplicate preserves all three fields
	dup, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, e.ID, DuplicateOptions{CopyPrefix: "Copy of "})
	require.NoError(t, err)
	require.NotNil(t, dup.EstimatedMarketValue)
	assert.InDelta(t, 0.0, *dup.EstimatedMarketValue, 0.001)
	assert.Equal(t, "2026-12-01", dup.EstimatedMarketValueDate.String())
	assert.Equal(t, "Broken screen", dup.EstimatedMarketValueJustification)

	// Clearing back to nil persists as nil
	upd.EstimatedMarketValue = nil
	upd.EstimatedMarketValueDate = types.Date{}
	upd.EstimatedMarketValueJustification = ""
	cleared, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, upd)
	require.NoError(t, err)
	assert.Nil(t, cleared.EstimatedMarketValue)
	assert.True(t, cleared.EstimatedMarketValueDate.Time().IsZero())
	assert.Empty(t, cleared.EstimatedMarketValueJustification)
}

func TestEntityRepository_SortByEstimatedMarketValue_NullsLast(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "sort-market-val", uuid.Nil)
	require.NoError(t, err)

	mk := func(name string, est *float64) {
		e, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: name, Quantity: 1})
		require.NoError(t, err)
		_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{
			ID:                   e.ID,
			Name:                 name,
			Quantity:             1,
			EntityTypeID:         e.EntityType.ID,
			EstimatedMarketValue: est,
		})
		require.NoError(t, err)
	}

	zero := 0.0
	high := 500.0
	mk("Unset", nil)
	mk("High", &high)
	mk("Zero", &zero)

	asc, err := tRepos.Entities.QueryByGroup(ctx, g.ID, EntityQuery{OrderBy: "estimatedMarketValue", OrderDirection: "asc", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, asc.Items, 3)
	assert.Equal(t, "Zero", asc.Items[0].Name)
	assert.Equal(t, "High", asc.Items[1].Name)
	assert.Equal(t, "Unset", asc.Items[2].Name)

	desc, err := tRepos.Entities.QueryByGroup(ctx, g.ID, EntityQuery{OrderBy: "estimatedMarketValue", OrderDirection: "desc", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, desc.Items, 3)
	assert.Equal(t, "High", desc.Items[0].Name)
	assert.Equal(t, "Zero", desc.Items[1].Name)
	assert.Equal(t, "Unset", desc.Items[2].Name)
}

func TestEntityRepository_Update_WithFractionalQuantity(t *testing.T) {
	e := useEntities(t, 1)[0]

	updateData := EntityUpdate{
		ID:       e.ID,
		Name:     e.Name,
		Quantity: 2.75,
	}
	if e.EntityType != nil {
		updateData.EntityTypeID = e.EntityType.ID
	}

	updatedEntity, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, updateData)
	require.NoError(t, err)

	got, err := tRepos.Entities.GetOne(context.Background(), updatedEntity.ID)
	require.NoError(t, err)

	assert.InDelta(t, 2.75, got.Quantity, 0.000001)
}

func TestEntityRepository_Update_RejectsNonFiniteQuantity(t *testing.T) {
	e := useEntities(t, 1)[0]

	updateData := EntityUpdate{
		ID:       e.ID,
		Name:     e.Name,
		Quantity: math.Inf(1),
	}

	_, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, updateData)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid quantity: must be a finite number")
}

func TestEntityRepository_Patch_RejectsNonFiniteQuantity(t *testing.T) {
	e := useEntities(t, 1)[0]

	quantity := math.Inf(-1)
	err := tRepos.Entities.Patch(context.Background(), tGroup.ID, e.ID, EntityPatch{Quantity: &quantity})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid quantity: must be a finite number")
}

func TestEntityRepository_CreateFromTemplate_RejectsNonFiniteQuantity(t *testing.T) {
	containerET := useContainerEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	_, err = tRepos.Entities.CreateFromTemplate(context.Background(), tGroup.ID, EntityCreateFromTemplate{
		Name:        fk.Str(10),
		Description: fk.Str(20),
		Quantity:    math.NaN(),
		ParentID:    container.ID,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid quantity: must be a finite number")

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

// TestEntityRepository_CreateFromTemplate_DefaultsEntityType verifies that
// creating an entity from a template without an explicit entity type still
// succeeds and resolves the group's default item type, rather than failing the
// required entity_type edge (regression test for #1548).
func TestEntityRepository_CreateFromTemplate_DefaultsEntityType(t *testing.T) {
	containerET := useContainerEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	out, err := tRepos.Entities.CreateFromTemplate(context.Background(), tGroup.ID, EntityCreateFromTemplate{
		Name:        fk.Str(10),
		Description: fk.Str(20),
		Quantity:    1,
		ParentID:    container.ID,
		// EntityTypeID intentionally left zero to exercise the fallback.
	})
	require.NoError(t, err)
	require.NotNil(t, out.EntityType)
	assert.False(t, out.EntityType.IsLocation)

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), out.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_CreateFromTemplate_PreservesTypedFieldValues(t *testing.T) {
	containerET := useContainerEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	out, err := tRepos.Entities.CreateFromTemplate(context.Background(), tGroup.ID, EntityCreateFromTemplate{
		Name:        fk.Str(10),
		Description: fk.Str(20),
		Quantity:    1,
		ParentID:    container.ID,
		Fields: []EntityFieldData{
			{Name: "Rating", Type: "number", NumberValue: 45},
			{Name: "Sealed", Type: "boolean", BooleanValue: true},
		},
	})
	require.NoError(t, err)
	require.Len(t, out.Fields, 2)
	fieldsByName := make(map[string]EntityFieldData, len(out.Fields))
	for _, field := range out.Fields {
		fieldsByName[field.Name] = field
	}
	assert.Equal(t, 45, fieldsByName["Rating"].NumberValue)
	assert.True(t, fieldsByName["Sealed"].BooleanValue)

	err = tRepos.Entities.Delete(context.Background(), out.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

// TestEntityRepository_CreateFromTemplate_UsesSelectedEntityType verifies that
// the user-selected entity type takes precedence over the default fallback.
func TestEntityRepository_CreateFromTemplate_UsesSelectedEntityType(t *testing.T) {
	containerET := useContainerEntityType(t)

	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	selectedET, err := tRepos.EntityTypes.Create(context.Background(), tGroup.ID, EntityTypeCreate{
		Name: fk.Str(10),
	})
	require.NoError(t, err)

	out, err := tRepos.Entities.CreateFromTemplate(context.Background(), tGroup.ID, EntityCreateFromTemplate{
		Name:         fk.Str(10),
		Description:  fk.Str(20),
		Quantity:     1,
		ParentID:     container.ID,
		EntityTypeID: selectedET.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, out.EntityType)
	assert.Equal(t, selectedET.ID, out.EntityType.ID)

	// Cleanup
	err = tRepos.Entities.Delete(context.Background(), out.ID)
	require.NoError(t, err)
	err = tRepos.Entities.Delete(context.Background(), container.ID)
	require.NoError(t, err)
}

func TestEntityRepository_GetAllCustomFields(t *testing.T) {
	const FieldsCount = 5

	e := useEntities(t, 1)[0]

	fields := make([]EntityFieldData, FieldsCount)
	names := make([]string, FieldsCount)
	values := make([]string, FieldsCount)

	for i := 0; i < FieldsCount; i++ {
		name := fk.Str(10)
		fields[i] = EntityFieldData{
			Name:      name,
			Type:      "text",
			TextValue: fk.Str(10),
		}
		names[i] = name
		values[i] = fields[i].TextValue
	}

	updateData := EntityUpdate{
		ID:     e.ID,
		Name:   e.Name,
		Fields: fields,
	}
	if e.EntityType != nil {
		updateData.EntityTypeID = e.EntityType.ID
	}

	_, err := tRepos.Entities.UpdateByGroup(context.Background(), tGroup.ID, updateData)
	require.NoError(t, err)

	// Test getting all fields
	{
		results, err := tRepos.Entities.GetAllCustomFieldNames(context.Background(), tGroup.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, names, results)
	}

	// Test getting all values from field
	{
		results, err := tRepos.Entities.GetAllCustomFieldValues(context.Background(), tUser.DefaultGroupID, names[0])

		require.NoError(t, err)
		assert.ElementsMatch(t, values[:1], results)
	}
}

func TestEntityRepository_DeleteWithAttachments(t *testing.T) {
	// Create an entity with an attachment
	e := useEntities(t, 1)[0]

	// Add an attachment to the entity
	att, err := tRepos.Attachments.Create(
		context.Background(),
		e.ID,
		ItemCreateAttachment{
			Title:   "test-attachment.txt",
			Content: strings.NewReader("test content for attachment deletion"),
		},
		attachment.TypePhoto,
		true,
	)
	require.NoError(t, err)
	assert.NotNil(t, att)

	// Verify the attachment exists
	retrievedAttachment, err := tRepos.Attachments.Get(context.Background(), tGroup.ID, att.ID)
	require.NoError(t, err)
	assert.Equal(t, att.ID, retrievedAttachment.ID)

	// Verify the attachment is linked to the entity
	entityWithAttachments, err := tRepos.Entities.GetOne(context.Background(), e.ID)
	require.NoError(t, err)
	assert.Len(t, entityWithAttachments.Attachments, 1)
	assert.Equal(t, att.ID, entityWithAttachments.Attachments[0].ID)

	// Delete the entity
	err = tRepos.Entities.Delete(context.Background(), e.ID)
	require.NoError(t, err)

	// Verify the entity is deleted
	_, err = tRepos.Entities.GetOne(context.Background(), e.ID)
	require.Error(t, err)

	// Verify the attachment is also deleted
	_, err = tRepos.Attachments.Get(context.Background(), tGroup.ID, att.ID)
	require.Error(t, err)
}

func TestEntityRepository_DeleteByGroupWithAttachments(t *testing.T) {
	// Create an entity with an attachment
	e := useEntities(t, 1)[0]

	// Add an attachment to the entity
	att, err := tRepos.Attachments.Create(
		context.Background(),
		e.ID,
		ItemCreateAttachment{
			Title:   "test-attachment-by-group.txt",
			Content: strings.NewReader("test content for attachment deletion by group"),
		},
		attachment.TypePhoto,
		true,
	)
	require.NoError(t, err)
	assert.NotNil(t, att)

	// Verify the attachment exists
	retrievedAttachment, err := tRepos.Attachments.Get(context.Background(), tGroup.ID, att.ID)
	require.NoError(t, err)
	assert.Equal(t, att.ID, retrievedAttachment.ID)

	// Delete the entity using DeleteByGroup
	err = tRepos.Entities.DeleteByGroup(context.Background(), tGroup.ID, e.ID)
	require.NoError(t, err)

	// Verify the entity is deleted
	_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, e.ID)
	require.Error(t, err)

	// Verify the attachment is also deleted
	_, err = tRepos.Attachments.Get(context.Background(), tGroup.ID, att.ID)
	require.Error(t, err)
}

func TestEntityRepository_WipeInventory(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	// Create containers
	c1f := containerFactory()
	c1f.EntityTypeID = containerET.ID
	c1f.Name = "Test Container 1"
	c1f.Description = "Test container for wipe test"
	container1, err := tRepos.Entities.Create(context.Background(), tGroup.ID, c1f)
	require.NoError(t, err)

	c2f := containerFactory()
	c2f.EntityTypeID = containerET.ID
	c2f.Name = "Test Container 2"
	c2f.Description = "Another test container"
	container2, err := tRepos.Entities.Create(context.Background(), tGroup.ID, c2f)
	require.NoError(t, err)

	// Create tags
	tag1, err := tRepos.Tags.Create(context.Background(), tGroup.ID, TagCreate{
		Name:        "Test Tag 1",
		Description: "Test tag for wipe test",
	})
	require.NoError(t, err)

	tag2, err := tRepos.Tags.Create(context.Background(), tGroup.ID, TagCreate{
		Name:        "Test Tag 2",
		Description: "Another test tag",
	})
	require.NoError(t, err)

	// Create items
	i1f := entityFactory()
	i1f.ParentID = container1.ID
	i1f.EntityTypeID = itemET.ID
	i1f.Name = "Test Item 1"
	i1f.Description = "Test item for wipe test"
	i1f.TagIDs = []uuid.UUID{tag1.ID}
	entity1, err := tRepos.Entities.Create(context.Background(), tGroup.ID, i1f)
	require.NoError(t, err)

	i2f := entityFactory()
	i2f.ParentID = container2.ID
	i2f.EntityTypeID = itemET.ID
	i2f.Name = "Test Item 2"
	i2f.Description = "Another test item"
	i2f.TagIDs = []uuid.UUID{tag2.ID}
	entity2, err := tRepos.Entities.Create(context.Background(), tGroup.ID, i2f)
	require.NoError(t, err)

	// Create maintenance entries
	_, err = tRepos.MaintEntry.Create(context.Background(), tGroup.ID, entity1.ID, MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(time.Now()),
		Name:          "Test Maintenance 1",
		Description:   "Test maintenance entry",
		Cost:          100.0,
	})
	require.NoError(t, err)

	_, err = tRepos.MaintEntry.Create(context.Background(), tGroup.ID, entity2.ID, MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(time.Now()),
		Name:          "Test Maintenance 2",
		Description:   "Another test maintenance entry",
		Cost:          200.0,
	})
	require.NoError(t, err)

	// Test: Wipe inventory with all options enabled
	t.Run("wipe all including tags, containers, and maintenance", func(t *testing.T) {
		deleted, err := tRepos.Entities.WipeInventory(context.Background(), tGroup.ID, true, true, true)
		require.NoError(t, err)
		assert.Positive(t, deleted, "Should have deleted at least some entities")

		// Verify items are deleted
		_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, entity1.ID)
		require.Error(t, err, "Entity 1 should be deleted")

		_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, entity2.ID)
		require.Error(t, err, "Entity 2 should be deleted")

		// Verify containers are deleted
		_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, container1.ID)
		require.Error(t, err, "Container 1 should be deleted")

		_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, container2.ID)
		require.Error(t, err, "Container 2 should be deleted")

		// Verify maintenance entries are deleted
		maint1List, err := tRepos.MaintEntry.GetMaintenanceByItemID(context.Background(), tGroup.ID, entity1.ID, MaintenanceFilters{})
		require.NoError(t, err)
		assert.Empty(t, maint1List, "Maintenance entry 1 should be deleted")

		maint2List, err := tRepos.MaintEntry.GetMaintenanceByItemID(context.Background(), tGroup.ID, entity2.ID, MaintenanceFilters{})
		require.NoError(t, err)
		assert.Empty(t, maint2List, "Maintenance entry 2 should be deleted")

		// Verify tags are deleted
		_, err = tRepos.Tags.GetOneByGroup(context.Background(), tGroup.ID, tag1.ID)
		require.Error(t, err, "Tag 1 should be deleted")

		_, err = tRepos.Tags.GetOneByGroup(context.Background(), tGroup.ID, tag2.ID)
		require.Error(t, err, "Tag 2 should be deleted")
	})
}

func TestEntityRepository_WipeInventory_OnlyItems(t *testing.T) {
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	// Create test data
	cf := containerFactory()
	cf.EntityTypeID = containerET.ID
	cf.Name = "Test Container"
	cf.Description = "Test container for wipe test"
	container, err := tRepos.Entities.Create(context.Background(), tGroup.ID, cf)
	require.NoError(t, err)

	tagObj, err := tRepos.Tags.Create(context.Background(), tGroup.ID, TagCreate{
		Name:        "Test Tag",
		Description: "Test tag for wipe test",
	})
	require.NoError(t, err)

	ef := entityFactory()
	ef.ParentID = container.ID
	ef.EntityTypeID = itemET.ID
	ef.Name = "Test Item"
	ef.Description = "Test item for wipe test"
	ef.TagIDs = []uuid.UUID{tagObj.ID}
	e, err := tRepos.Entities.Create(context.Background(), tGroup.ID, ef)
	require.NoError(t, err)

	_, err = tRepos.MaintEntry.Create(context.Background(), tGroup.ID, e.ID, MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(time.Now()),
		Name:          "Test Maintenance",
		Description:   "Test maintenance entry",
		Cost:          100.0,
	})
	require.NoError(t, err)

	// Test: Wipe inventory with only items (no tags, containers, or maintenance)
	deleted, err := tRepos.Entities.WipeInventory(context.Background(), tGroup.ID, false, false, false)
	require.NoError(t, err)
	assert.Positive(t, deleted, "Should have deleted at least the entity")

	// Verify item entity is deleted
	_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, e.ID)
	require.Error(t, err, "Entity should be deleted")

	// Verify maintenance entry is deleted due to cascade
	maintList, err := tRepos.MaintEntry.GetMaintenanceByItemID(context.Background(), tGroup.ID, e.ID, MaintenanceFilters{})
	require.NoError(t, err)
	assert.Empty(t, maintList, "Maintenance entry should be cascade deleted with entity")

	// Verify tag still exists
	_, err = tRepos.Tags.GetOneByGroup(context.Background(), tGroup.ID, tagObj.ID)
	require.NoError(t, err, "Tag should still exist")

	// Verify container still exists
	_, err = tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, container.ID)
	require.NoError(t, err, "Container should still exist")

	// Cleanup
	_ = tRepos.Tags.DeleteByGroup(context.Background(), tGroup.ID, tagObj.ID)
}

// mustCreateEntity is a helper for the hierarchy tests below: creates an
// entity with the given type/parent and registers cleanup.
func mustCreateEntity(t *testing.T, name string, entityTypeID, parentID uuid.UUID) EntityOut {
	t.Helper()
	e, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         name,
		Description:  "hierarchy test entity",
		EntityTypeID: entityTypeID,
		ParentID:     parentID,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), e.ID) })
	return e
}

// TestEntityRepository_SyncChildLocations_KeepsChildrenAttached guards
// against #1591: updating a box that has SyncChildEntityLocations enabled
// (with or without a parent change) must NOT reparent the box's children to
// the box's own parent. Children stay attached to the box and follow it
// through the ancestor chain.
func TestEntityRepository_SyncChildLocations_KeepsChildrenAttached(t *testing.T) {
	ctx := context.Background()
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	// Location1 > Box1, Box2 > Box2.1 > Item1, Item2  (issue #1591 repro)
	loc1 := mustCreateEntity(t, "Location1", containerET.ID, uuid.Nil)
	box1 := mustCreateEntity(t, "Box1", itemET.ID, loc1.ID)
	box2 := mustCreateEntity(t, "Box2", itemET.ID, loc1.ID)
	box21 := mustCreateEntity(t, "Box2.1", itemET.ID, box2.ID)
	item1 := mustCreateEntity(t, "Item1", itemET.ID, box21.ID)
	item2 := mustCreateEntity(t, "Item2", itemET.ID, box21.ID)

	assertParent := func(childID, wantParent uuid.UUID, msg string) {
		t.Helper()
		out, err := tRepos.Entities.GetOne(ctx, childID)
		require.NoError(t, err)
		require.NotNil(t, out.Parent, msg)
		assert.Equal(t, wantParent, out.Parent.ID, msg)
	}

	update := EntityUpdate{
		ID:                       box21.ID,
		Name:                     box21.Name,
		Description:              box21.Description,
		Quantity:                 1,
		EntityTypeID:             itemET.ID,
		SyncChildEntityLocations: true,
		ParentID:                 box2.ID,
	}

	// Plain save with sync ON and unchanged parent must not touch children.
	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
	require.NoError(t, err)
	assertParent(item1.ID, box21.ID, "item1 must stay in box2.1 after plain save")
	assertParent(item2.ID, box21.ID, "item2 must stay in box2.1 after plain save")

	// Move Box2.1 from Box2 into Box1 — the issue's repro.
	update.ParentID = box1.ID
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
	require.NoError(t, err)
	assertParent(box21.ID, box1.ID, "box2.1 must move under box1")
	assertParent(item1.ID, box21.ID, "item1 must stay in box2.1 after move")
	assertParent(item2.ID, box21.ID, "item2 must stay in box2.1 after move")

	// Same guarantee for the Patch path.
	err = tRepos.Entities.Patch(ctx, tGroup.ID, box21.ID, EntityPatch{ID: box21.ID, ParentID: box2.ID})
	require.NoError(t, err)
	assertParent(box21.ID, box2.ID, "box2.1 must move back under box2 via patch")
	assertParent(item1.ID, box21.ID, "item1 must stay in box2.1 after patch")
	assertParent(item2.ID, box21.ID, "item2 must stay in box2.1 after patch")
}

// TestEntityRepository_GetOne_DerivedLocation covers the Location field used
// by the frontend to show where an item lives (#1589): the nearest ancestor
// whose entity type is a location, however deeply the item is nested.
func TestEntityRepository_GetOne_DerivedLocation(t *testing.T) {
	ctx := context.Background()
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	loc := mustCreateEntity(t, "Attic", containerET.ID, uuid.Nil)
	box := mustCreateEntity(t, "Testbox", itemET.ID, loc.ID)
	nested := mustCreateEntity(t, "Testbox2", itemET.ID, box.ID)
	direct := mustCreateEntity(t, "DirectItem", itemET.ID, loc.ID)

	out, err := tRepos.Entities.GetOne(ctx, nested.ID)
	require.NoError(t, err)
	require.NotNil(t, out.Location, "nested item must derive a location")
	assert.Equal(t, loc.ID, out.Location.ID, "nested item's location is the box's location")
	require.NotNil(t, out.Parent)
	assert.Equal(t, box.ID, out.Parent.ID, "parent stays the box itself")

	out, err = tRepos.Entities.GetOne(ctx, direct.ID)
	require.NoError(t, err)
	require.NotNil(t, out.Location)
	assert.Equal(t, loc.ID, out.Location.ID, "direct child's location is its parent")

	out, err = tRepos.Entities.GetOne(ctx, loc.ID)
	require.NoError(t, err)
	assert.Nil(t, out.Location, "top-level location has no derived location")
}

// TestEntityRepository_GetOne_ChildrenSortedByName guards #1644: the location
// page must list child locations in the same order as the locations tree,
// which sorts by name case-insensitively (ties broken by id), not in
// insertion order.
func TestEntityRepository_GetOne_ChildrenSortedByName(t *testing.T) {
	containerET := useContainerEntityType(t)

	parent := mustCreateEntity(t, "Garage", containerET.ID, uuid.Nil)
	for _, name := range []string{"Shelf C", "shelf a", "Shelf B", "Shelf A"} {
		mustCreateEntity(t, name, containerET.ID, parent.ID)
	}

	out, err := tRepos.Entities.GetOneByGroup(context.Background(), tGroup.ID, parent.ID)
	require.NoError(t, err)

	names := make([]string, len(out.Children))
	ids := make([]uuid.UUID, len(out.Children))
	for i, c := range out.Children {
		names[i] = strings.ToLower(c.Name)
		ids[i] = c.ID
	}
	assert.Equal(t, []string{"shelf a", "shelf a", "shelf b", "shelf c"}, names)

	// "Shelf A" and "shelf a" tie on the name key; both queries must break
	// the tie the same way.
	tree, err := tRepos.Entities.Tree(context.Background(), tGroup.ID, TreeQuery{})
	require.NoError(t, err)
	for _, root := range tree {
		if root.ID != parent.ID {
			continue
		}
		treeIDs := make([]uuid.UUID, len(root.Children))
		for i, c := range root.Children {
			treeIDs[i] = c.ID
		}
		assert.Equal(t, treeIDs, ids)
		return
	}
	t.Fatal("parent location not found in tree")
}

// TestEntityRepository_Create_WithManufacturerModel guards #1578: the barcode
// import flow creates items with manufacturer/model in the create payload.
func TestEntityRepository_Create_WithManufacturerModel(t *testing.T) {
	itemET := useItemEntityType(t)

	e, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         "Barcode Item",
		Description:  "created via barcode import",
		EntityTypeID: itemET.ID,
		Manufacturer: "ACME",
		ModelNumber:  "X-1000",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), e.ID) })

	assert.Equal(t, "ACME", e.Manufacturer)
	assert.Equal(t, "X-1000", e.ModelNumber)
}

// TestEntityRepository_RejectsNegativeQuantity guards #1231 across all
// quantity-accepting write paths.
func TestEntityRepository_RejectsNegativeQuantity(t *testing.T) {
	ctx := context.Background()
	itemET := useItemEntityType(t)

	_, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{
		Name:         "Negative",
		EntityTypeID: itemET.ID,
		Quantity:     -1,
	})
	require.ErrorContains(t, err, "must not be negative")

	e := mustCreateEntity(t, "QuantityGuard", itemET.ID, uuid.Nil)

	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, EntityUpdate{
		ID:           e.ID,
		Name:         e.Name,
		EntityTypeID: itemET.ID,
		Quantity:     -3,
	})
	require.ErrorContains(t, err, "must not be negative")

	negative := -2.0
	err = tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, Quantity: &negative})
	require.ErrorContains(t, err, "must not be negative")
}

func TestEntityRepository_GetWarrantyExpiringOn(t *testing.T) {
	ctx := context.Background()
	target := types.DateFromTime(time.Now().AddDate(0, 0, 30))

	entities := useEntities(t, 5)

	set := func(e EntityOut, expires types.Date, notify, lifetime bool) {
		u := EntityUpdate{
			ID:                       e.ID,
			Name:                     e.Name,
			WarrantyExpires:          expires,
			NotifyWarrantyExpiration: notify,
			LifetimeWarranty:         lifetime,
		}
		if e.EntityType != nil {
			u.EntityTypeID = e.EntityType.ID
		}
		_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, u)
		require.NoError(t, err)
	}

	// Opted-in and expiring on the target day should match.
	set(entities[0], target, true, false)
	set(entities[1], types.DateFromTime(target.Time().AddDate(0, 0, -1)), true, false)
	set(entities[2], types.DateFromTime(target.Time().AddDate(0, 0, 1)), true, false)
	set(entities[3], target, false, false)
	set(entities[4], target, true, true)

	results, err := tRepos.Entities.GetWarrantyExpiringOn(ctx, tGroup.ID, target)
	require.NoError(t, err)

	ids := make([]uuid.UUID, len(results))
	for i, r := range results {
		ids[i] = r.ID
	}

	assert.Contains(t, ids, entities[0].ID)
	assert.NotContains(t, ids, entities[1].ID)
	assert.NotContains(t, ids, entities[2].ID)
	assert.NotContains(t, ids, entities[3].ID)
	assert.NotContains(t, ids, entities[4].ID)
}

// TestEntityRepository_QueryByGroup_OrderByLocation verifies that ordering by
// "location" uses the nearest location ancestor rather than the direct parent:
// an item nested inside another item must sort under the location that item
// ultimately lives in, and items without any location ancestor sort last in
// both directions.
func TestEntityRepository_QueryByGroup_OrderByLocation(t *testing.T) {
	ctx := context.Background()
	containerET := useContainerEntityType(t)
	itemET := useItemEntityType(t)

	// Alpha Room > direct-item
	// Zulu Room  > nested-box > nested-item
	// (no parent) > orphan-item
	alpha := mustCreateEntity(t, "Alpha Room", containerET.ID, uuid.Nil)
	zulu := mustCreateEntity(t, "Zulu Room", containerET.ID, uuid.Nil)
	box := mustCreateEntity(t, "nested-box", itemET.ID, zulu.ID)
	nested := mustCreateEntity(t, "nested-item", itemET.ID, box.ID)
	direct := mustCreateEntity(t, "direct-item", itemET.ID, alpha.ID)
	orphan := mustCreateEntity(t, "orphan-item", itemET.ID, uuid.Nil)

	// The test group is shared, so only the entities created here are ordered.
	mine := map[uuid.UUID]bool{box.ID: true, nested.ID: true, direct.ID: true, orphan.ID: true}
	order := func(direction string) []uuid.UUID {
		t.Helper()
		res, err := tRepos.Entities.QueryByGroup(ctx, tGroup.ID, EntityQuery{
			Page:           -1,
			PageSize:       -1,
			OrderBy:        "location",
			OrderDirection: direction,
		})
		require.NoError(t, err)

		ids := make([]uuid.UUID, 0, len(mine))
		for _, e := range res.Items {
			if mine[e.ID] {
				ids = append(ids, e.ID)
			}
		}
		return ids
	}

	// Alpha Room, then Zulu Room (nested-box and nested-item tie on location
	// and fall back to their own name), then the location-less item.
	assert.Equal(t, []uuid.UUID{direct.ID, box.ID, nested.ID, orphan.ID}, order("asc"))
	assert.Equal(t, []uuid.UUID{box.ID, nested.ID, direct.ID, orphan.ID}, order("desc"))
}

// TestEntityRepository_QueryByGroup_TimestampOrderDefaultsDesc verifies that
// ordering by createdAt/updatedAt without a direction returns the newest
// entities first, while an explicit direction is still respected.
func TestEntityRepository_QueryByGroup_TimestampOrderDefaultsDesc(t *testing.T) {
	ctx := context.Background()
	itemET := useItemEntityType(t)

	first := mustCreateEntity(t, "ts-first", itemET.ID, uuid.Nil)
	second := mustCreateEntity(t, "ts-second", itemET.ID, uuid.Nil)
	third := mustCreateEntity(t, "ts-third", itemET.ID, uuid.Nil)

	// Touch the first entity so it becomes the most recently updated.
	_, err := tClient.Entity.UpdateOneID(first.ID).SetDescription("touched").Save(ctx)
	require.NoError(t, err)

	// The test group is shared, so only the entities created here are ordered.
	mine := map[uuid.UUID]bool{first.ID: true, second.ID: true, third.ID: true}
	order := func(orderBy, direction string) []uuid.UUID {
		t.Helper()
		res, err := tRepos.Entities.QueryByGroup(ctx, tGroup.ID, EntityQuery{
			Page:           -1,
			PageSize:       -1,
			OrderBy:        orderBy,
			OrderDirection: direction,
		})
		require.NoError(t, err)

		ids := make([]uuid.UUID, 0, len(mine))
		for _, e := range res.Items {
			if mine[e.ID] {
				ids = append(ids, e.ID)
			}
		}
		return ids
	}

	assert.Equal(t, []uuid.UUID{third.ID, second.ID, first.ID}, order("createdAt", ""))
	assert.Equal(t, []uuid.UUID{third.ID, second.ID, first.ID}, order("createdAt", "desc"))
	assert.Equal(t, []uuid.UUID{first.ID, second.ID, third.ID}, order("createdAt", "asc"))

	assert.Equal(t, []uuid.UUID{first.ID, third.ID, second.ID}, order("updatedAt", ""))
	assert.Equal(t, []uuid.UUID{second.ID, third.ID, first.ID}, order("updatedAt", "asc"))
}

// The product-barcode inventory check finds stored codes by custom field and
// fuzzy-matches manufacturer/model from the same list response.
func TestEntityRepository_QueryByGroup_ProductBarcodeMatching(t *testing.T) {
	itemType := useItemEntityType(t)
	created, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         "Cordless drill",
		EntityTypeID: itemType.ID,
		Manufacturer: "DeWalt",
		ModelNumber:  "DCD771",
		Fields: []EntityFieldData{
			{Type: "text", Name: "Product Barcode", TextValue: "036000291452"},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), created.ID) })

	result, err := tRepos.Entities.QueryByGroup(context.Background(), tGroup.ID, EntityQuery{
		Page:     -1,
		PageSize: -1,
		Fields: []FieldQuery{
			{Name: "Product Barcode", Value: "036000291452"},
			{Name: "Product Barcode", Value: "0036000291452"},
		},
	})
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	assert.Equal(t, created.ID, result.Items[0].ID)
	assert.Equal(t, "DeWalt", result.Items[0].Manufacturer)
	assert.Equal(t, "DCD771", result.Items[0].ModelNumber)
	// EntityOut's own fields shadow the embedded summary ones; both must agree.
	assert.Equal(t, "DeWalt", created.Manufacturer)
	assert.Equal(t, "DCD771", created.ModelNumber)
}

func TestEntityRepository_PatchArchived(t *testing.T) {
	item := useEntities(t, 1)[0]
	tags := useTags(t, 1)
	ctx := context.Background()

	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, item.ID, EntityPatch{TagIDs: []uuid.UUID{tags[0].ID}}))

	get := func() EntityOut {
		t.Helper()
		out, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, item.ID)
		require.NoError(t, err)
		return out
	}
	archive := func(v bool) {
		t.Helper()
		require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, item.ID, EntityPatch{Archived: &v}))
	}

	archive(true)
	got := get()
	assert.True(t, got.Archived)
	assert.Equal(t, item.Name, got.Name)
	require.NotNil(t, got.Parent)
	assert.Equal(t, item.Parent.ID, got.Parent.ID)
	assert.Len(t, got.Tags, 1)

	// A patch that does not mention archived leaves it alone.
	quantity := 3.0
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, item.ID, EntityPatch{Quantity: &quantity}))
	assert.True(t, get().Archived)

	archive(false)
	assert.False(t, get().Archived)
}
