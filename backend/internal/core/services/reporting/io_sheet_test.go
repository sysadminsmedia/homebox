package reporting

import (
	"bytes"
	"encoding/csv"
	"reflect"
	"testing"

	_ "embed"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// Repeated fixture column headers used across header-parse test cases.
const (
	headerHBField2 = "HB.field.2"
	headerHBField3 = "HB.field.3"
)

var (
	//go:embed .testdata/import/minimal.csv
	minimalImportCSV []byte

	//go:embed .testdata/import/fields.csv
	customFieldImportCSV []byte

	//go:embed .testdata/import/types.csv
	customTypesImportCSV []byte
)

func TestSheet_Read(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		want    []ExportCSVRow
		wantErr bool
	}{
		{
			name: "minimal import",
			data: minimalImportCSV,
			want: []ExportCSVRow{
				{Location: LocationString{"loc"}, Name: "Item 1", Quantity: 1, Description: "Description 1"},
				{Location: LocationString{"loc"}, Name: "Item 2", Quantity: 2, Description: "Description 2"},
				{Location: LocationString{"loc"}, Name: "Item 3", Quantity: 3, Description: "Description 3"},
			},
		},
		{
			name: "custom field import",
			data: customFieldImportCSV,
			want: []ExportCSVRow{
				{
					Location: LocationString{"loc"}, Name: "Item 1", Quantity: 1, Description: "Description 1",
					Fields: []ExportItemFields{
						{Name: "Custom Field 1", Value: "Value 1[1]"},
						{Name: "Custom Field 2", Value: "Value 1[2]"},
						{Name: "Custom Field 3", Value: "Value 1[3]"},
					},
				},
				{
					Location: LocationString{"loc"}, Name: "Item 2", Quantity: 2, Description: "Description 2",
					Fields: []ExportItemFields{
						{Name: "Custom Field 1", Value: "Value 2[1]"},
						{Name: "Custom Field 2", Value: "Value 2[2]"},
						{Name: "Custom Field 3", Value: "Value 2[3]"},
					},
				},
				{
					Location: LocationString{"loc"}, Name: "Item 3", Quantity: 3, Description: "Description 3",
					Fields: []ExportItemFields{
						{Name: "Custom Field 1", Value: "Value 3[1]"},
						{Name: "Custom Field 2", Value: "Value 3[2]"},
						{Name: "Custom Field 3", Value: "Value 3[3]"},
					},
				},
			},
		},
		{
			name: "custom types import",
			data: customTypesImportCSV,
			want: []ExportCSVRow{
				{
					Name:     "Item 1",
					AssetID:  repo.AssetID(1),
					Location: LocationString{"Path", "To", "Location 1"},
					TagStr:   TagString{"L1", "L2", "L3"},
				},
				{
					Name:     "Item 2",
					AssetID:  repo.AssetID(2),
					Location: LocationString{"Path", "To", "Location 2"},
					TagStr:   TagString{"L1", "L2", "L3"},
				},
				{
					Name:     "Item 3",
					AssetID:  repo.AssetID(1000003),
					Location: LocationString{"Path", "To", "Location 3"},
					TagStr:   TagString{"L1", "L2", "L3"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := bytes.NewReader(tt.data)

			sheet := &IOSheet{}
			err := sheet.Read(reader)

			switch {
			case tt.wantErr:
				require.Error(t, err)
			default:
				require.NoError(t, err)
				assert.ElementsMatch(t, tt.want, sheet.Rows)
			}
		})
	}
}

func TestSheet_ExportRepeatedCustomFields(t *testing.T) {
	const (
		matrix       = "Matrix / Runout"
		pressedBy    = "Pressed By"
		catalog      = "Catalog Number"
		catalogValue = "R-123"
	)
	items := []repo.EntityOut{
		{
			EntitySummary: repo.EntitySummary{Name: "Original pressing"},
			Fields: []repo.EntityFieldData{
				{Name: matrix, TextValue: "SIDE A-1"},
				{Name: pressedBy, TextValue: "Plant A, Berlin"},
				{Name: matrix, TextValue: "-SIDE B-2"},
				{Name: pressedBy, TextValue: "Plant B"},
				{Name: catalog, TextValue: catalogValue},
			},
		},
		{
			EntitySummary: repo.EntitySummary{Name: "Reissue"},
			Fields: []repo.EntityFieldData{
				{Name: matrix, TextValue: "RE-1"},
				{Name: pressedBy, TextValue: "Plant C"},
				{Name: pressedBy, TextValue: "Plant C"},
			},
		},
	}

	sheet := &IOSheet{}
	require.NoError(t, sheet.ReadItems(t.Context(), items, uuid.Nil, nil, "https://homebox.example"))
	out, err := sheet.CSV()
	require.NoError(t, err)
	require.Len(t, out, 3)

	firstCustom := len(out[0]) - 5
	require.Equal(t, []string{
		"HB.field.Catalog Number",
		"HB.field.Matrix / Runout", "HB.field.Matrix / Runout",
		"HB.field.Pressed By", "HB.field.Pressed By",
	}, out[0][firstCustom:])
	assert.Equal(t, []string{catalogValue, "SIDE A-1", "'-SIDE B-2", "Plant A, Berlin", "Plant B"}, out[1][firstCustom:])
	assert.Equal(t, []string{"", "RE-1", "", "Plant C", "Plant C"}, out[2][firstCustom:])

	for _, sep := range []rune{',', '\t'} {
		var buf bytes.Buffer
		writer := csv.NewWriter(&buf)
		writer.Comma = sep
		require.NoError(t, writer.WriteAll(out))

		imported := &IOSheet{}
		require.NoError(t, imported.Read(&buf), "delimiter %q", sep)
		require.Len(t, imported.Rows, len(items))
		for i, item := range items {
			assert.Equal(t, item.Name, imported.Rows[i].Name)
			expected := make([]ExportItemFields, 0, len(item.Fields))
			for _, f := range item.Fields {
				expected = append(expected, ExportItemFields{Name: f.Name, Value: f.TextValue})
			}
			assert.ElementsMatch(t, expected, imported.Rows[i].Fields)
		}
	}
}

func Test_parseHeaders(t *testing.T) {
	tests := []struct {
		name             string
		rawHeaders       []string
		wantHbHeaders    map[string]int
		wantFieldHeaders []string
		wantErr          bool
	}{
		{
			name:             "no hombox headers",
			rawHeaders:       []string{"Header 1", "Header 2", "Header 3"},
			wantHbHeaders:    nil,
			wantFieldHeaders: nil,
			wantErr:          true,
		},
		{
			name:       "field headers only",
			rawHeaders: []string{"HB.location", "HB.name", "HB.field.1", headerHBField2, headerHBField3},
			wantHbHeaders: map[string]int{
				"HB.location":  0,
				"HB.name":      1,
				"HB.field.1":   2,
				headerHBField2: 3,
				headerHBField3: 4,
			},
			wantFieldHeaders: []string{"HB.field.1", headerHBField2, headerHBField3},
			wantErr:          false,
		},
		{
			name:       "mixed headers",
			rawHeaders: []string{"Header 1", "HB.name", "Header 2", headerHBField2, "Header 3", headerHBField3, "HB.location"},
			wantHbHeaders: map[string]int{
				"HB.name":      1,
				headerHBField2: 3,
				headerHBField3: 5,
				"HB.location":  6,
			},
			wantFieldHeaders: []string{headerHBField2, headerHBField3},
			wantErr:          false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotHbHeaders, gotFieldHeaders, err := parseHeaders(tt.rawHeaders)
			if (err != nil) != tt.wantErr {
				t.Errorf("parseHeaders() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(gotHbHeaders, tt.wantHbHeaders) {
				t.Errorf("parseHeaders() gotHbHeaders = %v, want %v", gotHbHeaders, tt.wantHbHeaders)
			}
			if !reflect.DeepEqual(gotFieldHeaders, tt.wantFieldHeaders) {
				t.Errorf("parseHeaders() gotFieldHeaders = %v, want %v", gotFieldHeaders, tt.wantFieldHeaders)
			}
		})
	}
}

func Test_determineSeparator(t *testing.T) {
	type args struct {
		data []byte
	}
	tests := []struct {
		name    string
		args    args
		want    rune
		wantErr bool
	}{
		{
			name: "comma",
			args: args{
				data: []byte("a,b,c"),
			},
			want:    ',',
			wantErr: false,
		},
		{
			name: "tab",
			args: args{
				data: []byte("a\tb\tc"),
			},
			want:    '\t',
			wantErr: false,
		},
		{
			name: "invalid",
			args: args{
				data: []byte("a;b;c"),
			},
			want:    0,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := determineSeparator(tt.args.data)
			if (err != nil) != tt.wantErr {
				t.Errorf("determineSeparator() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("determineSeparator() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSheet_EstimatedMarketValueRoundTrip(t *testing.T) {
	pos := 425.50
	zero := 0.0
	items := []repo.EntityOut{
		{
			EntitySummary: repo.EntitySummary{
				Name:                 "Positive",
				PurchasePrice:        1000,
				EstimatedMarketValue: &pos,
			},
			EstimatedMarketValueDate:          types.DateFromString("2026-12-01"),
			EstimatedMarketValueJustification: "Completed eBay sales",
		},
		{
			EntitySummary: repo.EntitySummary{
				Name:                 "Zero",
				PurchasePrice:        500,
				EstimatedMarketValue: &zero,
			},
			EstimatedMarketValueDate:          types.DateFromString("2026-12-02"),
			EstimatedMarketValueJustification: "Obsolete",
		},
		{
			EntitySummary: repo.EntitySummary{
				Name:          "Unset",
				PurchasePrice: 200,
			},
		},
	}

	sheet := &IOSheet{}
	require.NoError(t, sheet.ReadItems(t.Context(), items, uuid.Nil, nil, "https://homebox.example"))
	out, err := sheet.CSV()
	require.NoError(t, err)

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	require.NoError(t, writer.WriteAll(out))

	imported := &IOSheet{}
	require.NoError(t, imported.Read(&buf))
	require.Len(t, imported.Rows, 3)

	// Positive
	require.NotNil(t, imported.Rows[0].EstimatedMarketValue)
	assert.InDelta(t, 425.50, *imported.Rows[0].EstimatedMarketValue, 0.001)
	assert.Equal(t, "2026-12-01", imported.Rows[0].EstimatedMarketValueDate.String())
	assert.Equal(t, "Completed eBay sales", imported.Rows[0].EstimatedMarketValueJustification)

	// Zero
	require.NotNil(t, imported.Rows[1].EstimatedMarketValue)
	assert.InDelta(t, 0.0, *imported.Rows[1].EstimatedMarketValue, 0.001)
	assert.Equal(t, "2026-12-02", imported.Rows[1].EstimatedMarketValueDate.String())
	assert.Equal(t, "Obsolete", imported.Rows[1].EstimatedMarketValueJustification)

	// Unset (must remain nil, not 0)
	assert.Nil(t, imported.Rows[2].EstimatedMarketValue)
	assert.True(t, imported.Rows[2].EstimatedMarketValueDate.Time().IsZero())
	assert.Empty(t, imported.Rows[2].EstimatedMarketValueJustification)
}

func TestSheet_EstimatedMarketValueInvalidNumber(t *testing.T) {
	for _, bad := range []string{"$450", "1,200", "N/A", "NaN", "Inf", "-Inf"} {
		t.Run(bad, func(t *testing.T) {
			data := []byte("HB.name,HB.estimated_market_value\nWidget,\"" + bad + "\"\n")
			sheet := &IOSheet{}
			err := sheet.Read(bytes.NewReader(data))
			require.Error(t, err)
		})
	}
}

func TestBillOfMaterialsCSV_EstimatedMarketValue(t *testing.T) {
	pos := 600.0
	zero := 0.0
	entities := []repo.EntityOut{
		{EntitySummary: repo.EntitySummary{Name: "Positive", Quantity: 2, PurchasePrice: 1000, EstimatedMarketValue: &pos}},
		{EntitySummary: repo.EntitySummary{Name: "Zero", Quantity: 1, PurchasePrice: 800, EstimatedMarketValue: &zero}},
		{EntitySummary: repo.EntitySummary{Name: "Unset", Quantity: 3, PurchasePrice: 100}},
	}

	raw, err := BillOfMaterialsCSV(entities)
	require.NoError(t, err)

	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 4)
	assert.Equal(t, []string{"Name", "Description", "Manufacturer", "Serial Number", "Model Number", "Quantity", "Price", "Estimated Market Value", "Total Price"}, records[0])
	// Positive: Price=1000, Estimated=600, Total=600 (not scaled by Quantity=2)
	assert.Equal(t, "1000", records[1][6])
	assert.Equal(t, "600", records[1][7])
	assert.Equal(t, "600", records[1][8])
	// Zero: Price=800, Estimated=0, Total=0
	assert.Equal(t, "800", records[2][6])
	assert.Equal(t, "0", records[2][7])
	assert.Equal(t, "0", records[2][8])
	// Unset: Price=100, Estimated="", Total=100 (not scaled by Quantity=3)
	assert.Equal(t, "100", records[3][6])
	assert.Empty(t, records[3][7])
	assert.Equal(t, "100", records[3][8])
}
