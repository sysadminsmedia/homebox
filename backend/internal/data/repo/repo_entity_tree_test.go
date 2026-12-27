package repo

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// drawTree writes a tree as "Attic(Box(Drill) Shelf)".
func drawTree(nodes []*TreeItem) string {
	parts := make([]string, len(nodes))
	for i, n := range nodes {
		parts[i] = n.Name
		if len(n.Children) > 0 {
			parts[i] += "(" + drawTree(n.Children) + ")"
		}
	}
	return strings.Join(parts, " ")
}

func treeOf(t *testing.T, gid uuid.UUID, q TreeQuery) string {
	t.Helper()
	tree, err := tRepos.Entities.Tree(context.Background(), gid, q)
	require.NoError(t, err)
	roots := make([]*TreeItem, len(tree))
	for i := range tree {
		roots[i] = &tree[i]
	}
	return drawTree(roots)
}

func TestEntityTree(t *testing.T) {
	ctx := context.Background()
	f := newLocationFixture(t, "tree-all-types")
	add := func(name string, typeID, parentID, locationID uuid.UUID) uuid.UUID {
		t.Helper()
		e, err := tRepos.Entities.Create(ctx, f.gid, EntityCreate{Name: name, EntityTypeID: typeID, ParentID: parentID, LocationID: locationID})
		require.NoError(t, err)
		return e.ID
	}
	cabinet := add("Cabinet", f.itemType, f.attic.ID, uuid.Nil)
	add("Drawer", f.attic.EntityType.ID, cabinet, uuid.Nil)
	drill := add("Drill", f.itemType, cabinet, f.basement.ID)
	add("Loose", f.itemType, uuid.Nil, uuid.Nil)

	assert.Equal(t, "Attic(Cabinet(Drawer Drill)) Basement Loose", treeOf(t, f.gid, TreeQuery{AllTypes: true}))
	// What older clients get: a location inside an item moves up to the next one
	assert.Equal(t, "Attic(Drawer) Basement", treeOf(t, f.gid, TreeQuery{}))
	assert.Equal(t, "Attic(Cabinet(Drawer)) Basement(Drill)", treeOf(t, f.gid, TreeQuery{WithItems: true}))

	tree, err := tRepos.Entities.Tree(ctx, f.gid, TreeQuery{AllTypes: true})
	require.NoError(t, err)
	node := tree[0].Children[0]
	assert.Equal(t, f.itemType, node.TypeID)
	assert.Nil(t, node.LocationID)
	require.Equal(t, drill, node.Children[1].ID)
	require.NotNil(t, node.Children[1].LocationID)
	assert.Equal(t, f.basement.ID, *node.Children[1].LocationID)
}

func TestEntityTree_LoopsStayVisible(t *testing.T) {
	ctx := context.Background()
	f := newLocationFixture(t, "tree-loops")

	// Through an override: a shelf in the attic, which is stored on the shelf
	shelf, err := tRepos.Entities.Create(ctx, f.gid, EntityCreate{Name: "Shelf", EntityTypeID: f.attic.EntityType.ID, ParentID: f.attic.ID})
	require.NoError(t, err)
	require.NoError(t, tClient.Entity.UpdateOneID(f.attic.ID).SetLocationID(shelf.ID).Exec(ctx))
	assert.Equal(t, "Attic(Shelf) Basement", treeOf(t, f.gid, TreeQuery{WithItems: true}))

	// Writes reject a loop of parents, so it can only come from bad data
	require.NoError(t, tClient.Entity.UpdateOneID(f.attic.ID).SetParentID(shelf.ID).Exec(ctx))
	for _, q := range []TreeQuery{{AllTypes: true}, {WithItems: true}} {
		drawn := treeOf(t, f.gid, q)
		assert.Contains(t, drawn, "Attic")
		assert.Contains(t, drawn, "Shelf")
	}
}
