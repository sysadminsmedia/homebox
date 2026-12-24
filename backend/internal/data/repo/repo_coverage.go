package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type (
	// CoverageItem is what the insurance and warranty overviews need of one
	// owned item. Value is the estimate if there is one, else the purchase
	// price, for the whole record.
	CoverageItem struct {
		ID               uuid.UUID  `json:"id"`
		Name             string     `json:"name"`
		Quantity         float64    `json:"quantity"`
		Value            float64    `json:"value"`
		Insured          bool       `json:"insured"`
		LifetimeWarranty bool       `json:"lifetimeWarranty"`
		WarrantyExpires  types.Date `json:"warrantyExpires"`
	}

	CoverageReport struct {
		Items []CoverageItem `json:"items"`
	}
)

// Coverage returns every item of a collection that is neither archived nor
// sold, in one query.
func (r *EntityRepository) Coverage(ctx context.Context, gid uuid.UUID) (CoverageReport, error) {
	report := CoverageReport{Items: []CoverageItem{}}

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Archived(false),
			entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		Select(
			entity.FieldName,
			entity.FieldQuantity,
			entity.FieldPurchasePrice,
			entity.FieldEstimatedMarketValue,
			entity.FieldInsured,
			entity.FieldLifetimeWarranty,
			entity.FieldWarrantyExpires,
			entity.FieldSoldDate,
		).
		All(ctx)
	if err != nil {
		return report, err
	}

	for _, e := range entities {
		// A year below 100 is the old way of writing "no date".
		if e.SoldDate.Year() >= 100 {
			continue
		}
		value := e.PurchasePrice
		if e.EstimatedMarketValue != nil {
			value = *e.EstimatedMarketValue
		}
		report.Items = append(report.Items, CoverageItem{
			ID:               e.ID,
			Name:             e.Name,
			Quantity:         e.Quantity,
			Value:            value,
			Insured:          e.Insured,
			LifetimeWarranty: e.LifetimeWarranty,
			WarrantyExpires:  types.DateFromDBTime(e.WarrantyExpires),
		})
	}
	return report, nil
}
