package repo

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntityTypeRepository_ColorAndIcon(t *testing.T) {
	ctx := context.Background()

	et, err := tRepos.EntityTypes.Create(ctx, tGroup.ID, EntityTypeCreate{
		Name: fk.Str(10), IsLocation: true, Color: lo.ToPtr("#0af"), Icon: lo.ToPtr("bed-outline"),
	})
	require.NoError(t, err)
	assert.Equal(t, "#00AAFF", lo.FromPtr(et.Color))
	assert.Equal(t, "bed-outline", lo.FromPtr(et.Icon))

	loc, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{Name: fk.Str(10), EntityTypeID: et.ID})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = tRepos.Entities.Delete(ctx, loc.ID)
		_ = tRepos.EntityTypes.Delete(ctx, tGroup.ID, et.ID)
	})

	t.Run("containers include the entity type", func(t *testing.T) {
		all, err := tRepos.Entities.GetAllContainers(ctx, tGroup.ID, ContainerQuery{})
		require.NoError(t, err)
		got, ok := lo.Find(all, func(c EntityOutCount) bool { return c.ID == loc.ID })
		require.True(t, ok)
		require.NotNil(t, got.EntityType)
		assert.Equal(t, et.ID, got.EntityType.ID)
		assert.True(t, got.EntityType.IsLocation)
		assert.Equal(t, "#00AAFF", lo.FromPtr(got.EntityType.Color))
		assert.Equal(t, "bed-outline", lo.FromPtr(got.EntityType.Icon))
	})

	for _, withItems := range []bool{false, true} {
		tree, err := tRepos.Entities.Tree(ctx, tGroup.ID, TreeQuery{WithItems: withItems})
		require.NoError(t, err)
		node, ok := lo.Find(tree, func(n TreeItem) bool { return n.ID == loc.ID })
		require.True(t, ok)
		assert.Equal(t, "#00AAFF", lo.FromPtr(node.Color))
		assert.Equal(t, "bed-outline", lo.FromPtr(node.Icon))
	}

	t.Run("empty color clears it", func(t *testing.T) {
		got, err := tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{
			ID: et.ID, Name: et.Name, IsLocation: true, Color: lo.ToPtr(""), Icon: lo.ToPtr(""),
		})
		require.NoError(t, err)
		assert.Nil(t, got.Color)
		assert.Nil(t, got.Icon)
	})

	t.Run("invalid color is rejected", func(t *testing.T) {
		_, err := tRepos.EntityTypes.Create(ctx, tGroup.ID, EntityTypeCreate{Name: fk.Str(10), Color: lo.ToPtr("red;")})
		require.Error(t, err)
	})
}
