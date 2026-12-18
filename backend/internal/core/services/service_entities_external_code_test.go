package services

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

const externalCodeHeader = "HB.external_code"

func TestCsvImport_ExternalCodes(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-external-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	withCodes := "HB.import_ref,HB.location,HB.name,HB.external_code\n" +
		"ref-1,Office,Laptop,INV-0001\n" +
		"ref-2,Office,Monitor,\n"

	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(withCodes))
	require.NoError(t, err)

	laptop, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)
	assert.Equal(t, "INV-0001", laptop.ExternalCode)

	monitor, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-2")
	require.NoError(t, err)
	assert.Empty(t, monitor.ExternalCode)

	// Re-importing a sheet without the column must not wipe codes.
	withoutColumn := "HB.import_ref,HB.location,HB.name\n" +
		"ref-1,Office,Laptop (renamed)\n"
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(withoutColumn))
	require.NoError(t, err)

	laptop, err = tRepos.Entities.GetByRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)
	assert.Equal(t, "Laptop (renamed)", laptop.Name)
	assert.Equal(t, "INV-0001", laptop.ExternalCode)

	// With the column, an empty cell removes the code.
	cleared := "HB.import_ref,HB.location,HB.name,HB.external_code\n" +
		"ref-1,Office,Laptop,\n"
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(cleared))
	require.NoError(t, err)

	laptop, err = tRepos.Entities.GetByRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)
	assert.Empty(t, laptop.ExternalCode)
}

func TestCsvImport_ExternalCodes_DuplicateRowsRejectedUpFront(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-external-dup-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	dup := "HB.import_ref,HB.location,HB.name,HB.external_code\n" +
		"ref-1,Office,Laptop,INV-0001\n" +
		"ref-2,Office,Monitor, INV-0001 \n"

	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(dup))
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))

	// Nothing was written.
	exists, err := tRepos.Entities.CheckRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestCsvExport_ExternalCodeColumnOnlyWhenUsed(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-external-export-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)

	plain, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Plain", EntityTypeID: itemType.ID})
	require.NoError(t, err)

	// Collections that don't use the feature export exactly as before.
	rows, err := tSvc.Entities.ExportCSV(ctx, grp.ID, "https://homebox.example")
	require.NoError(t, err)
	assert.NotContains(t, rows[0], externalCodeHeader)

	empty := ""
	code := "https://acme.example/asset/7"
	require.NoError(t, tRepos.Entities.Patch(ctx, grp.ID, plain.ID, repo.EntityPatch{ID: plain.ID, ExternalCode: &code}))

	rows, err = tSvc.Entities.ExportCSV(ctx, grp.ID, "https://homebox.example")
	require.NoError(t, err)
	col := slices.Index(rows[0], externalCodeHeader)
	require.GreaterOrEqual(t, col, 0, "column must be exported once a code exists")
	assert.Equal(t, code, rows[1][col])

	require.NoError(t, tRepos.Entities.Patch(ctx, grp.ID, plain.ID, repo.EntityPatch{ID: plain.ID, ExternalCode: &empty}))
}

func TestCsvImport_ExternalCodes_ConflictWithExistingEntityRejectedUpFront(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-external-existing-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)
	_, err = tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Owner", EntityTypeID: itemType.ID, ExternalCode: "TAKEN-1"})
	require.NoError(t, err)

	sheet := "HB.import_ref,HB.location,HB.name,HB.external_code\n" +
		"ref-new-1,Office,Fresh,FREE-1\n" +
		"ref-new-2,Office,Thief,TAKEN-1\n"

	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(sheet))
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))

	// Nothing from the sheet was written, not even the valid first row.
	exists, err := tRepos.Entities.CheckRef(ctx, grp.ID, "ref-new-1")
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestCsvImport_ExternalCodes_ReimportKeepsOwnCode(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-external-reimport-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	sheet := "HB.import_ref,HB.location,HB.name,HB.external_code\n" +
		"ref-1,Office,Laptop,INV-9\n"
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(sheet))
	require.NoError(t, err)

	// Importing the same file again is not a conflict with itself.
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(sheet))
	require.NoError(t, err)
}

func TestCsvImport_ExternalCodes_InvalidCodesRejectedUpFront(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-invalid-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)

	tooLong := strings.Repeat("ä", 200) // 400 bytes
	for _, code := range []string{tooLong, "https://hb.example/a/000-001"} {
		sheet := "HB.location\tHB.name\tHB.external_code\n" +
			"Shelf\tFirst\tOK-1\n" +
			"Shelf\tSecond\t" + code + "\n"
		_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(sheet))
		require.Error(t, err, code)
		assert.True(t, validate.IsFieldError(err), "field error for %q", code)

		// Nothing was written, so a corrected re-import can't create duplicates.
		all, err := tRepos.Entities.GetAll(ctx, grp.ID)
		require.NoError(t, err)
		assert.Empty(t, all, "no entities after a rejected import")
	}
}

func TestCsvExport_LeavesOutLocationCodes(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-loc-code-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	locType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, true)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)

	_, err = tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Shelf", EntityTypeID: locType.ID, ExternalCode: "LOC-CODE-1"})
	require.NoError(t, err)

	// Only a location has a code: nothing to export, no column.
	rows, err := tSvc.Entities.ExportCSV(ctx, grp.ID, "https://homebox.example")
	require.NoError(t, err)
	assert.NotContains(t, rows[0], externalCodeHeader)

	_, err = tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Drill", EntityTypeID: itemType.ID, ExternalCode: "ITEM-CODE-1"})
	require.NoError(t, err)
	rows, err = tSvc.Entities.ExportCSV(ctx, grp.ID, "https://homebox.example")
	require.NoError(t, err)
	col := slices.Index(rows[0], externalCodeHeader)
	require.GreaterOrEqual(t, col, 0)
	for _, r := range rows[1:] {
		assert.NotEqual(t, "LOC-CODE-1", r[col], "location codes are not exported")
	}
	assert.True(t, slices.ContainsFunc(rows[1:], func(r []string) bool { return r[col] == "ITEM-CODE-1" }))
}

func TestCsvImport_ExternalCodes_ConflictNamesTheOwner(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-owner-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)
	_, err = tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Old drill", EntityTypeID: itemType.ID, ExternalCode: "TAKEN-1"})
	require.NoError(t, err)

	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader("HB.location\tHB.name\tHB.external_code\nShelf\tNew drill\tTAKEN-1\n"))
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
	assert.Contains(t, err.Error(), "Old drill")
}

func TestCsvRowFailure_ReportsImportedRows(t *testing.T) {
	row := reporting.ExportCSVRow{Name: "Saw", ExternalCode: " SECRET-C-9 "}
	conflict := validate.NewRequestError(repo.ErrExternalCodeConflict, http.StatusConflict)

	err := csvRowFailure(conflict, 3, row, 3, csvRowPrepared, false)
	require.True(t, validate.IsFieldError(err))
	msg := err.Error()
	assert.Contains(t, msg, "data row 4")
	assert.Contains(t, msg, "Saw")
	assert.Contains(t, msg, "data rows 1-3 were imported;")
	assert.Contains(t, msg, "data row 4 was not imported, but tags or locations for it may have been created")
	assert.Contains(t, msg, "the rows after it were not imported")
	assert.NotContains(t, msg, "SECRET-C-9", "codes stay out of logged errors")

	// A conflict fails the insert, so creating didn't leave an item behind.
	err = csvRowFailure(conflict, 3, row, 3, csvRowCreating, false)
	assert.Contains(t, err.Error(), "data row 4 was not imported, but tags or locations for it may have been created")

	err = csvRowFailure(conflict, 0, row, 0, csvRowPrepared, false)
	assert.NotContains(t, err.Error(), "were imported;")

	// Pending parent links are mentioned for the imported rows.
	err = csvRowFailure(conflict, 3, row, 3, csvRowPrepared, true)
	assert.Contains(t, err.Error(), "data rows 1-3 were imported (without their links to parent items)")

	// Other errors keep their type and status, with the row's state added.
	other := errors.New("disk full")
	for stage, want := range map[csvRowStage]string{
		csvRowUntouched: "data row 4 was not imported;",
		csvRowPrepared:  "tags or locations for it may have been created",
		// Creating commits before reading the item back: it may exist.
		csvRowCreating: "data row 4 may have been partly imported: its tags, locations and item may have been created",
		csvRowUpdating: "its item may have been created or partly updated",
	} {
		wrapped := csvRowFailure(other, 3, row, 3, stage, false)
		require.ErrorIs(t, wrapped, other)
		assert.False(t, validate.IsFieldError(wrapped))
		assert.Contains(t, wrapped.Error(), "import stopped at data row 4")
		assert.Contains(t, wrapped.Error(), "data rows 1-3 were imported;")
		assert.Contains(t, wrapped.Error(), want)
	}
	// Only a row that was never started is reported as not imported.
	for _, stage := range []csvRowStage{csvRowCreating, csvRowUpdating} {
		assert.NotContains(t, csvRowFailure(other, 3, row, 3, stage, false).Error(), "data row 4 was not imported")
	}
}

func TestCsvImport_ExternalCodes_MessagesLeaveOutCodes(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-redact-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	for _, sheet := range []string{
		"HB.location\tHB.name\tHB.external_code\nShelf\tA\tSECRET-1\nShelf\tB\tSECRET-1\n",
		"HB.location\tHB.name\tHB.external_code\nShelf\tA\thttps://hb.example/a/000-001\n",
		"HB.location\tHB.name\tHB.external_code\nShelf\tA\t" + strings.Repeat("S", 300) + "\n",
	} {
		_, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(sheet))
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET-1")
		assert.NotContains(t, err.Error(), "hb.example")
		assert.NotContains(t, err.Error(), "SSSSSSSS")
	}
}

func TestCsvImport_NewRowIsCreatedWithItsCode(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-create-code-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader("HB.location\tHB.name\tHB.external_code\nShelf\tLevel\tLVL-1\n"))
	require.NoError(t, err)
	got, err := tRepos.Entities.GetOneByExternalCode(ctx, grp.ID, "LVL-1")
	require.NoError(t, err)
	assert.Equal(t, "Level", got.Name)
}

// Re-importing rows that match existing entities by import ref keeps the code
// of a location when its cell is empty (the CSV export leaves location codes
// out), and still applies codes to items.
func TestCsvImport_ReimportKeepsLocationCodes(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-reimport-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	locType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, true)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)

	room, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "Room", EntityTypeID: locType.ID})
	require.NoError(t, err)
	shelf, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "loc-ri-1", Name: "Shelf", EntityTypeID: locType.ID, ParentID: room.ID, ExternalCode: "LOC-RI-1"})
	require.NoError(t, err)
	drill, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "item-ri-1", Name: "Drill", EntityTypeID: itemType.ID, ParentID: shelf.ID, ExternalCode: "ITEM-RI-1"})
	require.NoError(t, err)

	// The location row and the item row as the CSV export writes them.
	rows, err := tSvc.Entities.ExportCSV(ctx, grp.ID, "https://homebox.example")
	require.NoError(t, err)
	header := rows[0]
	refCol := slices.Index(header, "HB.import_ref")
	require.GreaterOrEqual(t, refCol, 0)
	sheet := [][]string{header}
	for _, r := range rows[1:] {
		if r[refCol] != "" {
			sheet = append(sheet, r)
		}
	}
	require.Len(t, sheet, 3)
	codeCol := slices.Index(header, externalCodeHeader)
	require.GreaterOrEqual(t, codeCol, 0)
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	w.Comma = '\t'
	require.NoError(t, w.WriteAll(sheet))

	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(buf.String()))
	require.NoError(t, err)

	gotShelf, err := tRepos.Entities.GetOneByGroup(ctx, grp.ID, shelf.ID)
	require.NoError(t, err)
	assert.Equal(t, "LOC-RI-1", gotShelf.ExternalCode, "an empty cell keeps the location's code")
	gotDrill, err := tRepos.Entities.GetOneByGroup(ctx, grp.ID, drill.ID)
	require.NoError(t, err)
	assert.Equal(t, "ITEM-RI-1", gotDrill.ExternalCode)

	// A cell with only spaces counts as empty: the location keeps its code.
	for i := range sheet[1:] {
		if sheet[i+1][codeCol] == "" {
			sheet[i+1][codeCol] = "   "
		}
	}
	buf.Reset()
	w = csv.NewWriter(&buf)
	w.Comma = '\t'
	require.NoError(t, w.WriteAll(sheet))
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(buf.String()))
	require.NoError(t, err)
	gotShelf, err = tRepos.Entities.GetOneByGroup(ctx, grp.ID, shelf.ID)
	require.NoError(t, err)
	assert.Equal(t, "LOC-RI-1", gotShelf.ExternalCode, "a cell with only spaces keeps the location's code")

	// An empty cell still removes an item's code.
	for i := range sheet[1:] {
		sheet[i+1][codeCol] = ""
	}
	buf.Reset()
	w = csv.NewWriter(&buf)
	w.Comma = '\t'
	require.NoError(t, w.WriteAll(sheet))
	_, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(buf.String()))
	require.NoError(t, err)
	gotDrill, err = tRepos.Entities.GetOneByGroup(ctx, grp.ID, drill.ID)
	require.NoError(t, err)
	assert.Empty(t, gotDrill.ExternalCode)
	gotShelf, err = tRepos.Entities.GetOneByGroup(ctx, grp.ID, shelf.ID)
	require.NoError(t, err)
	assert.Equal(t, "LOC-RI-1", gotShelf.ExternalCode)
}
