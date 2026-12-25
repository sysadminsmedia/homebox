package services

import (
	"archive/zip"
	"bytes"
	"context"
	"hash/crc32"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/valuesnapshot"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

func exportGroup(t *testing.T, gid uuid.UUID) (string, int64) {
	t.Helper()
	ctx := context.Background()
	row, err := tRepos.Exports.Create(ctx, gid)
	require.NoError(t, err)
	path, size, err := tSvc.Exports.buildArtifact(ctx, row.ID, gid)
	require.NoError(t, err)

	// The archive is a fixture for the import tests. Release the export slot
	// and keep the fixture in the test bucket until the suite cleans it up.
	_, err = tRepos.Exports.Delete(ctx, gid, row.ID)
	require.NoError(t, err)
	return path, size
}

func runImportInto(t *testing.T, dst uuid.UUID, key string, size int64) {
	t.Helper()
	row, err := tRepos.Exports.CreateImport(context.Background(), dst, key, size)
	require.NoError(t, err)
	tSvc.Exports.RunImport(context.Background(), dst, tUser.ID, row.ID)
	got, err := tRepos.Exports.Get(context.Background(), dst, row.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", got.Status, got.Error)
}

func valueHistory(t *testing.T, gid uuid.UUID) []*ent.ValueSnapshot {
	t.Helper()
	rows, err := tClient.ValueSnapshot.Query().
		Where(valuesnapshot.GroupID(gid)).
		Order(ent.Asc(valuesnapshot.FieldDate)).
		All(context.Background())
	require.NoError(t, err)
	return rows
}

func addSnapshot(t *testing.T, gid uuid.UUID, date string, total float64) {
	t.Helper()
	_, err := tClient.ValueSnapshot.Create().
		SetGroupID(gid).SetDate(date).SetTotal(total).SetItemCount(1).
		Save(context.Background())
	require.NoError(t, err)
}

func newValueGroup(t *testing.T) repo.Group {
	t.Helper()
	g, err := tRepos.Groups.GroupCreate(context.Background(), "value-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	return g
}

func TestExportRoundTripsVehicleFlagAndValueHistory(t *testing.T) {
	ctx := context.Background()
	src, dst := newValueGroup(t), newValueGroup(t)

	tg, err := tRepos.Tags.Create(ctx, src.ID, repo.TagCreate{Name: "Vehicles"})
	require.NoError(t, err)
	_, err = tClient.Tag.UpdateOneID(tg.ID).SetIsVehicle(true).Save(ctx)
	require.NoError(t, err)
	addSnapshot(t, src.ID, "2026-01-01", 10)

	key, size := exportGroup(t, src.ID)
	importKey := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, copyBlobUnderTest(ctx, tSvc.Exports, key, importKey))
	runImportInto(t, dst.ID, importKey, size)

	tags, err := tClient.Tag.Query().Where(tagInGroup(dst.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, tags, 1)
	assert.True(t, tags[0].IsVehicle)

	history := valueHistory(t, dst.ID)
	require.Len(t, history, 1)
	assert.Equal(t, "2026-01-01", history[0].Date)
	assert.InDelta(t, 10, history[0].Total, 0.001)
	assert.Nil(t, history[0].Household)
}

func TestImport_KeepsValueHistory(t *testing.T) {
	ctx := context.Background()
	src, dst := newValueGroup(t), newValueGroup(t)
	addSnapshot(t, dst.ID, "2026-01-01", 1)

	// An archive with no history (as made before this feature) leaves it alone.
	key, _ := exportGroup(t, src.ID)
	importKey, size := rewrittenImportZip(t, ctx, key, dst.ID, func(zw *zip.Writer, name string, data []byte) {
		if name != "value_snapshots.json" {
			writeZipEntry(t, zw, name, data)
		}
	})
	runImportInto(t, dst.ID, importKey, size)
	require.Len(t, valueHistory(t, dst.ID), 1)

	// An overlapping date keeps the existing row; a new date is added.
	addSnapshot(t, src.ID, "2026-01-01", 99)
	addSnapshot(t, src.ID, "2026-02-01", 2)
	key, _ = exportGroup(t, src.ID)
	importKey, size = tamperedImportZip(t, ctx, key, dst.ID, "value_snapshots", func([]map[string]any) {})
	runImportInto(t, dst.ID, importKey, size)

	history := valueHistory(t, dst.ID)
	require.Len(t, history, 2)
	assert.InDelta(t, 1, history[0].Total, 0.001, "existing row must not be overwritten")
	assert.InDelta(t, 2, history[1].Total, 0.001)
}

func writeZipEntry(t *testing.T, zw *zip.Writer, name string, data []byte) {
	t.Helper()
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(data)
	require.NoError(t, err)
}

// rewrittenImportZip passes every entry of the export at srcKey through write,
// which decides what goes into the archive staged for dst.
func rewrittenImportZip(t *testing.T, ctx context.Context, srcKey string, dst uuid.UUID, write func(zw *zip.Writer, name string, data []byte)) (string, int64) {
	t.Helper()
	att := tSvc.Exports.repos.Attachments
	bk, err := blob.OpenBucket(ctx, att.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bk.Close() }()

	raw, err := bk.ReadAll(ctx, att.GetFullPath(srcKey))
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		require.NoError(t, err)
		write(zw, f.Name, data)
	}
	require.NoError(t, zw.Close())

	importKey := dst.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bk.WriteAll(ctx, att.GetFullPath(importKey), out.Bytes(), nil))
	return importKey, int64(out.Len())
}

// A restore that fails after its rows are committed is undone, history included.
func TestImport_FailedRestoreRemovesOnlyItsHistory(t *testing.T) {
	ctx := context.Background()
	src, dst := newValueGroup(t), newValueGroup(t)
	addSnapshot(t, dst.ID, "2026-01-01", 1)
	addSnapshot(t, src.ID, "2026-01-01", 99)
	addSnapshot(t, src.ID, "2026-02-01", 2)

	itemType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Drill", EntityTypeID: itemType.ID})
	require.NoError(t, err)
	_, err = tRepos.Attachments.Create(ctx, item.ID,
		repo.ItemCreateAttachment{Title: "manual.pdf", Content: bytes.NewReader([]byte("body"))},
		attachment.TypeManual, false)
	require.NoError(t, err)

	key, _ := exportGroup(t, src.ID)
	// A wrong checksum makes reading the blob back fail.
	importKey, size := rewrittenImportZip(t, ctx, key, dst.ID, func(zw *zip.Writer, name string, data []byte) {
		if !strings.HasPrefix(name, attachmentsDir) {
			writeZipEntry(t, zw, name, data)
			return
		}
		w, err := zw.CreateRaw(&zip.FileHeader{
			Name: name, Method: zip.Store, CRC32: crc32.ChecksumIEEE(data) + 1,
			CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data)),
		})
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	})

	row, err := tRepos.Exports.CreateImport(ctx, dst.ID, importKey, size)
	require.NoError(t, err)
	tSvc.Exports.RunImport(ctx, dst.ID, tUser.ID, row.ID)
	got, err := tRepos.Exports.Get(ctx, dst.ID, row.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)

	history := valueHistory(t, dst.ID)
	require.Len(t, history, 1)
	assert.Equal(t, "2026-01-01", history[0].Date)
	assert.InDelta(t, 1, history[0].Total, 0.001)
}

func TestImport_KeepsOneAutomaticPointPerMonth(t *testing.T) {
	ctx := context.Background()
	src, dst := newValueGroup(t), newValueGroup(t)
	auto := func(gid uuid.UUID, date string) {
		t.Helper()
		require.NoError(t, tClient.ValueSnapshot.Create().
			SetGroupID(gid).SetDate(date).SetTotal(1).SetItemCount(1).SetAutomatic(true).Exec(ctx))
	}
	auto(dst.ID, "2026-01-10")
	auto(src.ID, "2026-01-15")
	auto(src.ID, "2026-02-15")

	key, size := exportGroup(t, src.ID)
	importKey := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, copyBlobUnderTest(ctx, tSvc.Exports, key, importKey))
	runImportInto(t, dst.ID, importKey, size)

	got := map[string]bool{}
	for _, s := range valueHistory(t, dst.ID) {
		got[s.Date] = s.Automatic
	}
	assert.Equal(t, map[string]bool{"2026-01-10": true, "2026-01-15": false, "2026-02-15": true}, got)
}

// Shutdown cancels the import's context; the clean-up still has to run.
func TestImport_UndoRunsAfterCancel(t *testing.T) {
	g := newValueGroup(t)
	addSnapshot(t, g.ID, "2026-01-01", 1)
	id := valueHistory(t, g.ID)[0].ID.String()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tSvc.Exports.undoImport(ctx, g.ID, []keptRow{{table: "value_snapshots", pkCol: "id", id: id}})

	assert.Empty(t, valueHistory(t, g.ID))
}

// A point a client writes while an import is still restoring files is theirs,
// and survives that import being undone.
func TestImport_UndoKeepsRewrittenPoint(t *testing.T) {
	ctx := context.Background()
	g := newValueGroup(t)
	addSnapshot(t, g.ID, "2026-01-01", 1)
	imported := valueHistory(t, g.ID)[0].ID.String()

	require.NoError(t, tRepos.Value.ImportSnapshot(ctx, g.ID, repo.ValueSnapshot{Date: "2026-01-01", Total: 5}))
	tSvc.Exports.undoImport(ctx, g.ID, []keptRow{{table: "value_snapshots", pkCol: "id", id: imported}})

	history := valueHistory(t, g.ID)
	require.Len(t, history, 1)
	assert.InDelta(t, 5, history[0].Total, 0.001)
}
