package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (f valueFixture) coverage() map[string]CoverageItem {
	f.t.Helper()
	r, err := tRepos.Entities.Coverage(context.Background(), f.gid)
	require.NoError(f.t, err)
	require.NotNil(f.t, r.Items)
	byName := map[string]CoverageItem{}
	for _, it := range r.Items {
		byName[it.Name] = it
	}
	return byName
}

func TestCoverage_Selection(t *testing.T) {
	ctx := context.Background()
	f, other := newValueFixture(t), newValueFixture(t)
	assert.Empty(t, f.coverage())

	other.item("elsewhere", 1)
	f.location("shed", uuid.Nil)
	f.create("owned", f.itemType, uuid.Nil, uuid.Nil)
	archived := f.item("archived", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(archived).SetArchived(true).Exec(ctx))
	sold := f.item("sold", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(sold).SetSoldDate(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(ctx))
	legacy := f.item("legacy", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(legacy).SetSoldDate(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)).Exec(ctx))

	items := f.coverage()
	assert.Len(t, items, 2)
	assert.Contains(t, items, "owned")
	assert.Contains(t, items, "legacy")
}

func TestCoverage_Values(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	price := func(name string, purchase float64, estimate *float64) {
		id := f.create(name, f.itemType, uuid.Nil, uuid.Nil)
		require.NoError(t, tClient.Entity.UpdateOneID(id).
			SetPurchasePrice(purchase).SetNillableEstimatedMarketValue(estimate).Exec(ctx))
	}
	v := func(x float64) *float64 { return &x }
	price("estimated", 100, v(60))
	price("worthless", 100, v(0))
	price("bought", 100, nil)

	items := f.coverage()
	assert.InDelta(t, 60, items["estimated"].Value, 0.001)
	assert.InDelta(t, 0, items["worthless"].Value, 0.001)
	assert.InDelta(t, 100, items["bought"].Value, 0.001)
}

func TestCoverage_Warranty(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	f.create("bare", f.itemType, uuid.Nil, uuid.Nil)
	covered := f.create("covered", f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(covered).
		SetInsured(true).SetLifetimeWarranty(true).
		SetWarrantyExpires(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)).Exec(ctx))

	items := f.coverage()
	assert.True(t, items["covered"].Insured)
	assert.True(t, items["covered"].LifetimeWarranty)
	assert.Equal(t, "2027-03-01", items["covered"].WarrantyExpires.String())
	assert.False(t, items["bare"].Insured)
	assert.Empty(t, items["bare"].WarrantyExpires.String())
}

func TestEntityRepository_QueryOnlyArchived(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	f.create("kept", f.itemType, uuid.Nil, uuid.Nil)
	gone := f.create("gone", f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(gone).SetArchived(true).Exec(ctx))

	for _, include := range []bool{false, true} {
		got, err := tRepos.Entities.QueryByGroup(ctx, f.gid, EntityQuery{
			Page: -1, PageSize: -1, OnlyArchived: true, IncludeArchived: include,
		})
		require.NoError(t, err)
		require.Len(t, got.Items, 1)
		assert.Equal(t, "gone", got.Items[0].Name)
		assert.Equal(t, 1, got.Total)
	}
}
