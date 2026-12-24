package reporting

import (
	"github.com/gocarina/gocsv"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// =================================================================================================

type BillOfMaterialsEntry struct {
	PurchaseDate         types.Date `csv:"Purchase Date"`
	Name                 string     `csv:"Name"`
	Description          string     `csv:"Description"`
	Manufacturer         string     `csv:"Manufacturer"`
	SerialNumber         string     `csv:"Serial Number"`
	ModelNumber          string     `csv:"Model Number"`
	Quantity             float64    `csv:"Quantity"`
	Price                float64    `csv:"Price"`
	EstimatedMarketValue *float64   `csv:"Estimated Market Value"`
	TotalPrice           float64    `csv:"Total Price"`
}

// BillOfMaterialsCSV returns a byte slice of the Bill of Materials for a given GID in CSV format
// See BillOfMaterialsEntry for the format of the output.
// Price, Estimated Market Value and Total Price are whole-record amounts, so
// none of them is scaled by Quantity.
func BillOfMaterialsCSV(entities []repo.EntityOut) ([]byte, error) {
	return gocsv.MarshalBytes(new(lo.Map(entities, func(entity repo.EntityOut, _ int) BillOfMaterialsEntry {
		effectiveValue := entity.PurchasePrice
		if entity.EstimatedMarketValue != nil {
			effectiveValue = *entity.EstimatedMarketValue
		}
		return BillOfMaterialsEntry{
			PurchaseDate:         entity.PurchaseDate,
			Name:                 neutralizeCSVCell(entity.Name),
			Description:          neutralizeCSVCell(entity.Description),
			Manufacturer:         neutralizeCSVCell(entity.Manufacturer),
			SerialNumber:         neutralizeCSVCell(entity.SerialNumber),
			ModelNumber:          neutralizeCSVCell(entity.ModelNumber),
			Quantity:             entity.Quantity,
			Price:                entity.PurchasePrice,
			EstimatedMarketValue: entity.EstimatedMarketValue,
			TotalPrice:           effectiveValue,
		}
	})))
}
