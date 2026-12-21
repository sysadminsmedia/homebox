package repo

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitylayout"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityplacement"
)

// These cover the two layout tables directly, before the repository code that
// uses them: the defaults, the unique rules and what a delete takes with it.

func newLayoutRows(t *testing.T, name string) (*ent.EntityLayout, *ent.EntityPlacement, locationFixture) {
	t.Helper()
	ctx := context.Background()
	fx := newLocationFixture(t, name)

	m, err := tClient.EntityLayout.Create().SetEntityID(fx.attic.ID).Save(ctx)
	require.NoError(t, err)

	rack, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{
		Name:         "Rack A",
		EntityTypeID: fx.basement.EntityType.ID,
		ParentID:     fx.attic.ID,
	})
	require.NoError(t, err)

	p, err := tClient.EntityPlacement.Create().
		SetEntityID(rack.ID).
		SetLayoutID(m.ID).
		SetX(10).SetY(20).SetW(100).SetH(50).
		Save(ctx)
	require.NoError(t, err)
	return m, p, fx
}

func TestEntityLayout_Defaults(t *testing.T) {
	m, p, _ := newLayoutRows(t, "layouts-defaults")

	assert.InDelta(t, 800.0, m.Width, 1e-9)
	assert.InDelta(t, 500.0, m.Height, 1e-9)
	assert.InDelta(t, 0.0, p.Rotate, 1e-9)
}

func TestEntityLayout_OneLayoutPerLocation(t *testing.T) {
	m, _, _ := newLayoutRows(t, "layouts-one-per-location")

	again, err := tClient.EntityLayout.Create().SetEntityID(m.QueryEntity().OnlyX(context.Background()).ID).Save(context.Background())
	require.Error(t, err)
	assert.Nil(t, again)
}

func TestEntityPlacement_OnePerEntityAndMap(t *testing.T) {
	ctx := context.Background()
	m, p, _ := newLayoutRows(t, "layouts-one-placement")

	_, err := tClient.EntityPlacement.Create().
		SetEntityID(p.QueryEntity().OnlyX(ctx).ID).
		SetLayoutID(m.ID).
		Save(ctx)
	require.Error(t, err)
}

func TestEntityPlacement_DeletedWithItsEntity(t *testing.T) {
	ctx := context.Background()
	_, p, _ := newLayoutRows(t, "layouts-delete-entity")

	require.NoError(t, tClient.Entity.DeleteOneID(p.QueryEntity().OnlyX(ctx).ID).Exec(ctx))

	exists, err := tClient.EntityPlacement.Query().Where(entityplacement.ID(p.ID)).Exist(ctx)
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestEntityLayout_DeletedWithItsLocationTakingPlacements(t *testing.T) {
	ctx := context.Background()
	m, p, _ := newLayoutRows(t, "layouts-delete-location")

	require.NoError(t, tClient.Entity.DeleteOneID(m.QueryEntity().OnlyX(ctx).ID).Exec(ctx))

	layoutExists, err := tClient.EntityLayout.Query().Where(entitylayout.ID(m.ID)).Exist(ctx)
	require.NoError(t, err)
	placementExists, err := tClient.EntityPlacement.Query().Where(entityplacement.ID(p.ID)).Exist(ctx)
	require.NoError(t, err)
	assert.False(t, layoutExists)
	assert.False(t, placementExists)
}
