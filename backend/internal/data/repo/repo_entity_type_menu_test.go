package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntityTypeMenu(t *testing.T) {
	ctx := context.Background()
	f := newLocationFixture(t, "type-menu")
	book, err := tRepos.EntityTypes.Create(ctx, f.gid, EntityTypeCreate{Name: "Book"})
	require.NoError(t, err)
	assert.Nil(t, book.MenuPosition)

	menu := func(types []EntityTypeSummary) map[string]int {
		inMenu := lo.Filter(types, func(et EntityTypeSummary, _ int) bool { return et.MenuPosition != nil })
		return lo.SliceToMap(inMenu, func(et EntityTypeSummary) (string, int) { return et.Name, *et.MenuPosition })
	}
	types, err := tRepos.EntityTypes.GetAll(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"Item": 0, "Location": 1}, menu(types))

	types, err = tRepos.EntityTypes.SetMenu(ctx, f.gid, []uuid.UUID{book.ID, f.itemType})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"Book": 0, "Item": 1}, menu(types))

	// Older clients that save a type leave the menu alone
	book, err = tRepos.EntityTypes.Update(ctx, f.gid, EntityTypeUpdate{ID: book.ID, Name: "Novel"})
	require.NoError(t, err)
	assert.Equal(t, 0, lo.FromPtrOr(book.MenuPosition, -1))

	other := newLocationFixture(t, "type-menu-other")
	_, err = tRepos.EntityTypes.SetMenu(ctx, f.gid, []uuid.UUID{f.itemType, other.itemType})
	require.Error(t, err)
	_, err = tRepos.EntityTypes.SetMenu(ctx, f.gid, []uuid.UUID{f.itemType, f.itemType})
	require.Error(t, err)
	types, err = tRepos.EntityTypes.GetAll(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"Novel": 0, "Item": 1}, menu(types), "a rejected menu changes nothing")

	types, err = tRepos.EntityTypes.SetMenu(ctx, f.gid, nil)
	require.NoError(t, err)
	assert.Empty(t, menu(types))
}

// Item and Location are ordinary types: deleted ones only come back when
// nothing else can take their place.
func TestEntityTypes_SeededTypesCanBeDeleted(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "seeded-types", uuid.Nil)
	require.NoError(t, err)
	for _, isLocation := range []bool{false, true} {
		et, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, isLocation)
		require.NoError(t, err)
		require.NoError(t, tRepos.EntityTypes.Delete(ctx, g.ID, et.ID))
	}
	crate, err := tRepos.EntityTypes.Create(ctx, g.ID, EntityTypeCreate{
		Name: "Crate", Capabilities: &EntityTypeCapabilities{CanContain: true, NeedsParent: true, Quantity: true},
	})
	require.NoError(t, err)

	container, err := tRepos.Entities.CreateContainer(ctx, g.ID, EntityCreate{Name: "A"})
	require.NoError(t, err)
	e, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "B", ParentID: container.ID, Quantity: 3})
	require.NoError(t, err)
	assert.Equal(t, crate.ID, e.EntityType.ID)

	types, err := tRepos.EntityTypes.GetAll(ctx, g.ID)
	require.NoError(t, err)
	assert.Len(t, types, 1)

	stats, err := tRepos.Groups.StatsGroup(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]int{crate.ID: 2}, stats.ByType)
	list, err := tRepos.Entities.QueryByGroup(ctx, g.ID, EntityQuery{AllTypes: true, Page: -1, PageSize: -1, OrderBy: "name"})
	require.NoError(t, err)
	require.Len(t, list.Items, 2)
	assert.InDelta(t, 3, list.Items[0].ItemCount, 0)
}
