package services

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
