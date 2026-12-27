package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func useTypeWithCapabilities(t *testing.T, c EntityTypeCapabilities) EntityTypeSummary {
	t.Helper()
	et, err := tRepos.EntityTypes.Create(context.Background(), tGroup.ID, EntityTypeCreate{Name: fk.Str(10), Capabilities: &c})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.EntityTypes.Delete(context.Background(), tGroup.ID, et.ID) })
	return et
}

func TestEntityTypeCapabilities_Defaults(t *testing.T) {
	ctx := context.Background()
	for _, isLocation := range []bool{false, true} {
		et, err := tRepos.EntityTypes.GetDefault(ctx, tGroup.ID, isLocation)
		require.NoError(t, err)
		assert.Equal(t, isLocation, et.IsLocation)
		assert.Equal(t, defaultCapabilities(isLocation), et.Capabilities)
	}
}

func TestEntityTypeCapabilities_LegacyClients(t *testing.T) {
	ctx := context.Background()
	custom := defaultCapabilities(false)
	custom.Warranty = false
	et := useTypeWithCapabilities(t, custom)

	// Same isLocation: capabilities are kept
	et, err := tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: "renamed"})
	require.NoError(t, err)
	assert.Equal(t, custom, et.Capabilities)

	et, err = tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: et.Name, IsLocation: true})
	require.NoError(t, err)
	assert.Equal(t, defaultCapabilities(true), et.Capabilities)

	// Capabilities win over isLocation, which is derived from them
	et, err = tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{
		ID: et.ID, Name: et.Name, Capabilities: &EntityTypeCapabilities{CanContain: true, Purchase: true},
	})
	require.NoError(t, err)
	assert.Equal(t, EntityTypeCapabilities{CanContain: true, Purchase: true}, et.Capabilities)
	assert.True(t, et.IsLocation)
	et, err = tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{
		ID: et.ID, Name: et.Name, IsLocation: true, Capabilities: &EntityTypeCapabilities{Purchase: true},
	})
	require.NoError(t, err)
	assert.False(t, et.IsLocation)

	_, err = tRepos.EntityTypes.Update(ctx, uuid.New(), EntityTypeUpdate{ID: et.ID, Name: "stolen"})
	require.Error(t, err)
}

func TestEntityTypeCapabilities_CanContain(t *testing.T) {
	ctx := context.Background()
	closed := defaultCapabilities(false)
	closed.CanContain = false
	et := useTypeWithCapabilities(t, closed)
	parent := useEntityOfType(t, et.ID)

	_, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{Name: "child", ParentID: parent.ID})
	assert.True(t, validate.IsFieldError(err))
	_, err = tRepos.Entities.CreateFromTemplate(ctx, tGroup.ID, EntityCreateFromTemplate{Name: "child", ParentID: parent.ID})
	assert.True(t, validate.IsFieldError(err))

	child := useEntityOfType(t, uuid.Nil)
	assert.True(t, validate.IsFieldError(tRepos.Entities.Patch(ctx, tGroup.ID, child.ID, EntityPatch{ParentID: parent.ID})))
	update := EntityUpdate{ID: child.ID, Name: child.Name, ParentID: parent.ID}
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
	assert.True(t, validate.IsFieldError(err))

	// A child from before the capability was turned off can still be saved
	_, err = tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: et.Name, Capabilities: lo.ToPtr(defaultCapabilities(false))})
	require.NoError(t, err)
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
	require.NoError(t, err)
	_, err = tRepos.EntityTypes.Update(ctx, tGroup.ID, EntityTypeUpdate{ID: et.ID, Name: et.Name, Capabilities: &closed})
	require.NoError(t, err)
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
	require.NoError(t, err)
}

func TestEntityTypeCapabilities_PurchaseTotals(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, fk.Str(10), uuid.Nil)
	require.NoError(t, err)

	priced := defaultCapabilities(true)
	priced.Purchase = true
	unpriced := defaultCapabilities(false)
	unpriced.Purchase = false
	for _, c := range []EntityTypeCapabilities{defaultCapabilities(false), defaultCapabilities(true), priced, unpriced} {
		et, err := tRepos.EntityTypes.Create(ctx, g.ID, EntityTypeCreate{Name: fk.Str(10), Capabilities: &c})
		require.NoError(t, err)
		e, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: fk.Str(10), Quantity: 1, EntityTypeID: et.ID})
		require.NoError(t, err)
		_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{ID: e.ID, Name: e.Name, Quantity: 1, PurchasePrice: 10})
		require.NoError(t, err)
	}

	stats, err := tRepos.Groups.StatsGroup(ctx, g.ID)
	require.NoError(t, err)
	assert.InDelta(t, 20, stats.TotalItemPrice, 0.001)
	assert.Equal(t, 2, stats.TotalItems)
	assert.Equal(t, 2, stats.TotalLocations)

	over, err := tRepos.Groups.StatsPurchasePrice(ctx, g.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.InDelta(t, 20, over.PriceAtEnd, 0.001)
	assert.Len(t, over.Entries, 2)
}
