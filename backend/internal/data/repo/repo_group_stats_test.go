package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// purchasePrice and estimatedMarketValue are whole-record amounts, so quantity
// must never scale either of them in the group statistics.
func TestGroupRepository_StatsGroup_TotalItemPriceIgnoresQuantity(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name     string
		quantity float64
		purchase float64
		estimate *float64
		archived bool
		location bool
		want     float64
	}{
		{name: "multi-quantity set", quantity: 4, purchase: 50, estimate: new(200.0), want: 200},
		{name: "single quantity", quantity: 1, estimate: new(75.0), want: 75},
		{name: "explicit zero estimate", quantity: 3, purchase: 90, estimate: new(0.0), want: 0},
		{name: "purchase price fallback", quantity: 5, purchase: 60, want: 60},
		{name: "quantity zero with estimate", quantity: 0, estimate: new(40.0), want: 40},
		{name: "quantity zero with fallback", quantity: 0, purchase: 30, want: 30},
		{name: "archived", quantity: 2, estimate: new(500.0), archived: true, want: 0},
		{name: "location", quantity: 2, estimate: new(600.0), location: true, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, err := tRepos.Groups.GroupCreate(ctx, "stats-"+fk.Str(8), uuid.Nil)
			require.NoError(t, err)
			et, err := tRepos.EntityTypes.Create(ctx, g.ID, EntityTypeCreate{Name: "type", IsLocation: tt.location})
			require.NoError(t, err)

			e, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: tt.name, Quantity: tt.quantity, EntityTypeID: et.ID})
			require.NoError(t, err)
			_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{
				ID:                   e.ID,
				Name:                 e.Name,
				Quantity:             tt.quantity,
				EntityTypeID:         et.ID,
				PurchasePrice:        tt.purchase,
				EstimatedMarketValue: tt.estimate,
				Archived:             tt.archived,
			})
			require.NoError(t, err)

			stats, err := tRepos.Groups.StatsGroup(ctx, g.ID)
			require.NoError(t, err)
			assert.InDelta(t, tt.want, stats.TotalItemPrice, 0.001)
		})
	}
}
