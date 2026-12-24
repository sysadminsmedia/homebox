package services

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/valuesnapshot"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func exportGroup(t *testing.T, gid uuid.UUID) (string, int64) {
	t.Helper()
	row, err := tRepos.Exports.Create(context.Background(), gid)
	require.NoError(t, err)
	path, size, err := tSvc.Exports.buildArtifact(context.Background(), row.ID, gid)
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
	importKey, size := tamperedImportZip(t, ctx, key, dst.ID, "value_snapshots", func([]map[string]any) {})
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
