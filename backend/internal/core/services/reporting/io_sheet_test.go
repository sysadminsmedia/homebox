package reporting

import (
	"bytes"
	"encoding/csv"
	"reflect"
	"testing"

	_ "embed"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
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

// The debug log of parsed values leaves external codes out: they can be
// confidential, and the log runs before the import validates the sheet.
func TestSheet_Read_DebugLogLeavesOutExternalCodes(t *testing.T) {
	var buf bytes.Buffer
	prevLogger, prevLevel := log.Logger, zerolog.GlobalLevel()
	log.Logger = zerolog.New(&buf)
	zerolog.SetGlobalLevel(zerolog.DebugLevel)
	t.Cleanup(func() {
		log.Logger = prevLogger
		zerolog.SetGlobalLevel(prevLevel)
	})

	sheet := &IOSheet{}
	err := sheet.Read(bytes.NewBufferString("HB.location\tHB.name\tHB.external_code\nShelf\tSaw\tSECRET-CODE-1\n"))
	require.NoError(t, err)
	require.Len(t, sheet.Rows, 1)
	assert.Equal(t, "SECRET-CODE-1", sheet.Rows[0].ExternalCode)

	out := buf.String()
	assert.Contains(t, out, `"tag":"HB.external_code"`)
	assert.Contains(t, out, `"val.length":13`)
	assert.Contains(t, out, `"val":"Saw"`, "other values are still logged")
	assert.NotContains(t, out, "SECRET-CODE-1")
}
