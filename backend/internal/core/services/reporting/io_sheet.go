package reporting

import (
	"context"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const customFieldHeaderPrefix = "HB.field."

// IOSheet is the representation of a CSV/TSV sheet that is used for importing/exporting
// items from homebox. It is used to read/write the data from/to a CSV/TSV file given
// the standard format of the file.
//
// See ExportCSVRow for the format of the data in the sheet.
type IOSheet struct {
	headers []string
	custom  []int
	index   map[string][]int
	Rows    []ExportCSVRow
}

func (s *IOSheet) indexHeaders() {
	s.index = make(map[string][]int, len(s.headers))
	s.custom = s.custom[:0]

	for i, h := range s.headers {
		if strings.HasPrefix(h, "HB.field") {
			s.custom = append(s.custom, i)
		}

		if strings.HasPrefix(h, "HB.") {
			s.index[h] = append(s.index[h], i)
		}
	}
}

// primaryCSVTag returns the primary header name from a csv struct tag which
// may contain alternatives separated by '|'. For example: "HB.tags|HB.labels"
// will return "HB.tags".
func primaryCSVTag(tag string) string {
	if tag == "" {
		return ""
	}
	if i := strings.Index(tag, "|"); i >= 0 {
		return strings.TrimSpace(tag[:i])
	}
	return tag
}

// csvTagAlternatives splits a tag with alternatives separated by '|'.
func csvTagAlternatives(tag string) []string {
	if tag == "" {
		return nil
	}
	parts := strings.Split(tag, "|")
	return lo.Map(parts, func(s string, _ int) string {
		return strings.TrimSpace(s)
	})
}

// findColumnForTag tries to find a column index for a csv tag. The tag may
// contain multiple alternatives separated by '|'. It will return the first
// matching column index it finds.
func (s *IOSheet) findColumnForTag(tag string) (int, bool) {
	if s.index == nil {
		s.indexHeaders()
	}

	// Try primary tag first and then alternatives.
	alts := csvTagAlternatives(tag)
	if len(alts) == 0 {
		return s.GetColumn(tag)
	}

	for _, t := range alts {
		if col, ok := s.GetColumn(t); ok {
			return col, true
		}
	}

	return 0, false
}

func (s *IOSheet) GetColumn(str string) (col int, ok bool) {
	if s.index == nil {
		s.indexHeaders()
	}

	columns := s.index[str]
	if len(columns) == 0 {
		return 0, false
	}
	return columns[len(columns)-1], true
}

// Read reads a CSV/TSV and populates the "Rows" field with the data from the sheet
// Custom Fields are supported via the `HB.field.*` headers. The `HB.field.*` the "Name"
// of the field is the part after the `HB.field.` prefix. Additionally, Custom Fields with
// no value are excluded from the row.Fields slice, this includes empty strings.
//
// Note That
//   - the first row is assumed to be the header
//   - at least 1 row of data is required
//   - rows and columns must be rectangular (i.e. all rows must have the same number of columns)
func (s *IOSheet) Read(data io.Reader) error {
	sheet, err := readRawCsv(data)
	if err != nil {
		return err
	}

	if len(sheet) < 2 {
		return fmt.Errorf("sheet must have at least 1 row of data (header + 1)")
	}

	s.headers = sheet[0]
	s.indexHeaders()
	s.Rows = make([]ExportCSVRow, len(sheet)-1)

	for i, row := range sheet[1:] {
		if len(row) != len(s.headers) {
			return fmt.Errorf("row has %d columns, expected %d", len(row), len(s.headers))
		}

		rowData := ExportCSVRow{}

		st := reflect.TypeOf(ExportCSVRow{})

		for i := 0; i < st.NumField(); i++ {
			field := st.Field(i)
			tag := field.Tag.Get("csv")
			if tag == "" || tag == "-" {
				continue
			}

			col, ok := s.findColumnForTag(tag)
			if !ok {
				continue
			}

			val := row[col]

			var v interface{}

			switch field.Type {
			case reflect.TypeOf(""):
				v = restoreCSVCell(val)
			case reflect.TypeOf(int(0)):
				v = parseInt(val)
			case reflect.TypeOf(bool(false)):
				v = parseBool(val)
			case reflect.TypeOf(float64(0)):
				v = parseFloat(val)
			case reflect.TypeOf((*float64)(nil)):
				trimmed := strings.TrimSpace(val)
				if trimmed == "" {
					v = (*float64)(nil)
				} else {
					parsed, err := strconv.ParseFloat(trimmed, 64)
					if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
						return fmt.Errorf("invalid number %q for %s", val, primaryCSVTag(tag))
					}
					v = &parsed
				}

			// Custom Types
			case reflect.TypeOf(types.Date{}):
				v = types.DateFromString(val)
			case reflect.TypeOf(repo.AssetID(0)):
				v, _ = repo.ParseAssetID(val)
			case reflect.TypeOf(LocationString{}):
				v = parseLocationString(restoreCSVCell(val))
			case reflect.TypeOf(TagString{}):
				v = parseTagString(restoreCSVCell(val))
			}

			log.Debug().
				Str("tag", tag).
				Interface("val", v).
				Str("type", fmt.Sprintf("%T", v)).
				Msg("parsed value")

			// Nil values are not allowed except for pointer fields (e.g. optional floats).
			if v == nil && field.Type.Kind() != reflect.Pointer {
				return fmt.Errorf("could not convert %q to %s", val, field.Type)
			}

			ptrField := reflect.ValueOf(&rowData).Elem().Field(i)
			if v == nil {
				ptrField.Set(reflect.Zero(field.Type))
			} else {
				ptrField.Set(reflect.ValueOf(v))
			}
		}

		for _, col := range s.custom {
			colName := strings.TrimPrefix(s.headers[col], customFieldHeaderPrefix)
			customVal := restoreCSVCell(row[col])
			if customVal == "" {
				continue
			}

			rowData.Fields = append(rowData.Fields, ExportItemFields{
				Name:  colName,
				Value: customVal,
			})
		}

		s.Rows[i] = rowData
	}

	return nil
}

// resolvePhysicalLocationID returns the entity ID whose parent chain forms the
// CSV HB.location path for item: its explicit location override when valid,
// otherwise its nearest location ancestor along the parent chain (ignoring
// intermediate items' overrides). Falls back to the first missing parent ID if
// entitiesByID is a partial slice. inheritedMemo caches nearest-location-
// ancestor results per entity ID so deep acyclic chains run in O(N) total work.
func resolvePhysicalLocationID(
	ctx context.Context,
	entitiesByID map[uuid.UUID]repo.EntityOut,
	item repo.EntityOut,
	inheritedMemo map[uuid.UUID]uuid.UUID,
) (uuid.UUID, error) {
	var overrideID uuid.UUID
	switch {
	case item.EntitySummary.Location != nil:
		overrideID = item.EntitySummary.Location.ID
	case item.LocationID != nil:
		overrideID = *item.LocationID
	}
	if overrideID != uuid.Nil {
		if loc, ok := entitiesByID[overrideID]; ok && loc.EntityType != nil && loc.EntityType.IsLocation {
			return loc.ID, nil
		}
	}

	if cached, ok := inheritedMemo[item.ID]; ok {
		return cached, nil
	}

	var path []uuid.UUID
	cachePath := func(res uuid.UUID) uuid.UUID {
		for _, id := range path {
			inheritedMemo[id] = res
		}
		return res
	}

	seen := map[uuid.UUID]bool{item.ID: true}
	path = append(path, item.ID)
	cur := item
	for cur.Parent != nil {
		if err := ctx.Err(); err != nil {
			return uuid.Nil, err
		}
		parentID := cur.Parent.ID
		if seen[parentID] {
			return cachePath(uuid.Nil), nil
		}
		parent, ok := entitiesByID[parentID]
		if !ok {
			return cachePath(parentID), nil
		}
		if parent.EntityType != nil && parent.EntityType.IsLocation {
			return cachePath(parent.ID), nil
		}
		if cached, ok := inheritedMemo[parentID]; ok {
			return cachePath(cached), nil
		}
		seen[parentID] = true
		path = append(path, parentID)
		cur = parent
	}
	return cachePath(uuid.Nil), nil
}

// ReadItems writes the sheet to a writer.
func (s *IOSheet) ReadItems(ctx context.Context, entities []repo.EntityOut, gid uuid.UUID, repos *repo.AllRepos, hbURL string) error {
	s.Rows = make([]ExportCSVRow, len(entities))

	maxFieldCounts := map[string]int{}
	fieldCounts := map[string]int{}
	entitiesByID := lo.SliceToMap(entities, func(item repo.EntityOut) (uuid.UUID, repo.EntityOut) {
		return item.ID, item
	})
	inheritedMemo := make(map[uuid.UUID]uuid.UUID, len(entities))
	pathCache := map[uuid.UUID]LocationString{}

	for i := range entities {
		item := entities[i]

		var locString LocationString
		var parentImportRef string
		if item.Parent != nil {
			if parent, ok := entitiesByID[item.Parent.ID]; ok && parent.EntityType != nil && !parent.EntityType.IsLocation {
				parentImportRef = parent.ImportRef
			}
		}
		locationID, err := resolvePhysicalLocationID(ctx, entitiesByID, item, inheritedMemo)
		if err != nil {
			return err
		}
		if locationID != uuid.Nil {
			if cached, ok := pathCache[locationID]; ok {
				locString = cached
			} else {
				locPaths, err := repos.Entities.PathForEntity(ctx, gid, locationID)
				if err != nil {
					log.Error().Err(err).Msg("could not get entity path")
					return err
				}
				locString = fromPathSlice(locPaths)
				pathCache[locationID] = locString
			}
		}

		tagString := lo.Map(item.Tags, func(l repo.TagSummary, _ int) string {
			return l.Name
		})

		url := generateEntityURL(item, hbURL)

		clear(fieldCounts)
		customFields := lo.Map(item.Fields, func(f repo.EntityFieldData, _ int) ExportItemFields {
			fieldCounts[f.Name]++
			maxFieldCounts[f.Name] = max(maxFieldCounts[f.Name], fieldCounts[f.Name])
			val := f.TextValue
			switch f.Type {
			case "number":
				if val == "" {
					val = strconv.Itoa(f.NumberValue)
				}
			case "boolean":
				if val == "" {
					val = strconv.FormatBool(f.BooleanValue)
				}
			case "time":
				if val == "" && f.TimeValue != nil {
					val = f.TimeValue.UTC().Format(time.RFC3339)
				}
			}
			return ExportItemFields{
				Name:  f.Name,
				Value: val,
			}
		})

		s.Rows[i] = ExportCSVRow{
			ID: item.ID.String(),
			// fill struct
			Location: locString,
			TagStr:   tagString,

			ImportRef:       item.ImportRef,
			ParentImportRef: parentImportRef,
			AssetID:         item.AssetID,
			Name:            item.Name,
			Quantity:        item.Quantity,
			Description:     item.Description,
			Insured:         item.Insured,
			Archived:        item.Archived,
			URL:             url,

			PurchasePrice: item.PurchasePrice,
			PurchaseFrom:  item.PurchaseFrom,
			PurchaseDate:  item.PurchaseDate,

			EstimatedMarketValue:              item.EstimatedMarketValue,
			EstimatedMarketValueDate:          item.EstimatedMarketValueDate,
			EstimatedMarketValueJustification: item.EstimatedMarketValueJustification,

			Manufacturer: item.Manufacturer,
			ModelNumber:  item.ModelNumber,
			SerialNumber: item.SerialNumber,

			LifetimeWarranty: item.LifetimeWarranty,
			WarrantyExpires:  item.WarrantyExpires,
			WarrantyDetails:  item.WarrantyDetails,

			SoldTo:    item.SoldTo,
			SoldDate:  item.SoldDate,
			SoldPrice: item.SoldPrice,
			SoldNotes: item.SoldNotes,

			Notes:  item.Notes,
			Fields: customFields,
		}
	}

	// Extract and sort additional headers for deterministic output
	customHeaders := lo.Keys(maxFieldCounts)

	sort.Strings(customHeaders)

	st := reflect.TypeOf(ExportCSVRow{})

	s.headers = nil
	// Write headers (use the primary tag when alternatives are provided)
	for i := 0; i < st.NumField(); i++ {
		field := st.Field(i)
		tag := field.Tag.Get("csv")
		if tag == "" || tag == "-" {
			continue
		}

		s.headers = append(s.headers, primaryCSVTag(tag))
	}

	// Repeated columns retain the original field name. The importer already
	// reads custom fields by column position, ignoring unused cells.
	for _, name := range customHeaders {
		for range maxFieldCounts[name] {
			s.headers = append(s.headers, customFieldHeaderPrefix+name)
		}
	}
	s.indexHeaders()

	return nil
}

func generateEntityURL(entity repo.EntityOut, d string) string {
	if entity.ID == uuid.Nil {
		return ""
	}
	prefix := "item"
	if entity.EntityType != nil && entity.EntityType.IsLocation {
		prefix = "location"
	}
	return fmt.Sprintf("%s/%s/%s", d, prefix, entity.ID.String())
}

// CSV writes the current sheet to a 2d array, for compatibility with TSV/CSV files.
func (s *IOSheet) CSV() ([][]string, error) {
	memcsv := make([][]string, len(s.Rows)+1)

	memcsv[0] = s.headers
	if s.index == nil {
		s.indexHeaders()
	}
	fieldPositions := map[string]int{}

	// use struct tags in rows to dertmine column order
	for i, row := range s.Rows {
		rowIdx := i + 1

		memcsv[rowIdx] = make([]string, len(s.headers))

		st := reflect.TypeOf(row)

		for i := 0; i < st.NumField(); i++ {
			field := st.Field(i)
			tag := field.Tag.Get("csv")
			if tag == "" || tag == "-" {
				continue
			}

			col, ok := s.findColumnForTag(tag)
			if !ok {
				continue
			}

			val := reflect.ValueOf(row).Field(i)

			var v string

			switch field.Type {
			case reflect.TypeOf(""):
				v = neutralizeCSVCell(val.String())
			case reflect.TypeOf(int(0)):
				v = strconv.Itoa(int(val.Int()))
			case reflect.TypeOf(bool(false)):
				v = strconv.FormatBool(val.Bool())
			case reflect.TypeOf(float64(0)):
				v = strconv.FormatFloat(val.Float(), 'f', -1, 64)
			case reflect.TypeOf((*float64)(nil)):
				if val.IsNil() {
					v = ""
				} else {
					v = strconv.FormatFloat(val.Elem().Float(), 'f', -1, 64)
				}

			// Custom Types
			case reflect.TypeOf(types.Date{}):
				v = val.Interface().(types.Date).String()
			case reflect.TypeOf(repo.AssetID(0)):
				v = val.Interface().(repo.AssetID).String()
			case reflect.TypeOf(LocationString{}):
				v = neutralizeCSVCell(val.Interface().(LocationString).String())
			case reflect.TypeOf(TagString{}):
				v = neutralizeCSVCell(val.Interface().(TagString).String())
			default:
				log.Debug().Str("type", field.Type.String()).Msg("unknown type")
			}

			memcsv[rowIdx][col] = v
		}

		clear(fieldPositions)
		for _, f := range row.Fields {
			columns := s.index[customFieldHeaderPrefix+f.Name]
			pos := fieldPositions[f.Name]
			if pos >= len(columns) {
				continue
			}

			memcsv[rowIdx][columns[pos]] = neutralizeCSVCell(f.Value)
			fieldPositions[f.Name] = pos + 1
		}
	}

	return memcsv, nil
}
