package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/export"
)

func TestExportCreateReservesOneGroupSlot(t *testing.T) {
	ctx := context.Background()
	firstGroup, err := tRepos.Groups.GroupCreate(ctx, "export-slot-a-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	secondGroup, err := tRepos.Groups.GroupCreate(ctx, "export-slot-b-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	first, err := tRepos.Exports.Create(ctx, firstGroup.ID)
	require.NoError(t, err)
	assert.Equal(t, firstGroup.ID, first.GroupID)

	_, err = tRepos.Exports.Create(ctx, firstGroup.ID)
	require.ErrorIs(t, err, ErrExportAlreadyExists)

	// The database also rejects two reservations if both creators pass the lookup.
	_, err = tClient.Export.Create().SetGroupID(firstGroup.ID).SetCollectionSlot(firstGroup.ID).Save(ctx)
	require.True(t, ent.IsConstraintError(err), "duplicate reservation returned %v", err)

	_, err = tRepos.Exports.CreateImport(ctx, firstGroup.ID, "import.zip", 0)
	require.NoError(t, err)

	other, err := tRepos.Exports.Create(ctx, secondGroup.ID)
	require.NoError(t, err)
	assert.Equal(t, secondGroup.ID, other.GroupID)

	deleted, err := tRepos.Exports.Delete(ctx, firstGroup.ID, first.ID)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)

	replacement, err := tRepos.Exports.Create(ctx, firstGroup.ID)
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, replacement.ID)

	// A second deletion for the old generation must leave its replacement alone.
	deleted, err = tRepos.Exports.Delete(ctx, firstGroup.ID, first.ID)
	require.NoError(t, err)
	assert.Zero(t, deleted)
	_, err = tRepos.Exports.Get(ctx, firstGroup.ID, replacement.ID)
	require.NoError(t, err)
}

func TestExportCreateHonorsPreexistingRandomID(t *testing.T) {
	ctx := context.Background()
	group, err := tRepos.Groups.GroupCreate(ctx, "export-slot-legacy-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	legacyID := group.ID
	legacyID[0] ^= 0xff
	legacy, err := tClient.Export.Create().SetID(legacyID).SetGroupID(group.ID).Save(ctx)
	require.NoError(t, err)
	require.Equal(t, legacyID, legacy.ID)

	_, err = tRepos.Exports.Create(ctx, group.ID)
	require.ErrorIs(t, err, ErrExportAlreadyExists)
}

func TestFailStaleCollectionExports(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "export-recovery-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	now := time.Now()
	stale := now.Add(-2 * time.Hour)
	tests := []struct {
		name      string
		kind      export.Kind
		status    export.Status
		updatedAt time.Time
		failed    bool
	}{
		{"abandoned pending", export.KindExport, export.StatusPending, stale, true},
		{"abandoned running", export.KindExport, export.StatusRunning, stale, true},
		{"recent pending", export.KindExport, export.StatusPending, now, false},
		{"recent running", export.KindExport, export.StatusRunning, now, false},
		{"completed", export.KindExport, export.StatusCompleted, stale, false},
		{"import", export.KindImport, export.StatusRunning, stale, false},
	}
	rows := make([]*ent.Export, 0, len(tests))
	for _, tc := range tests {
		row, err := tClient.Export.Create().
			SetGroupID(g.ID).SetKind(tc.kind).SetStatus(tc.status).
			SetCreatedAt(stale).SetUpdatedAt(tc.updatedAt).Save(ctx)
		require.NoError(t, err)
		rows = append(rows, row)
	}

	groups, err := tRepos.Exports.FailStaleCollectionExports(ctx, now.Add(-30*time.Minute), now.Add(-65*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{g.ID, g.ID}, groups)
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row, err := tRepos.Exports.Get(ctx, g.ID, rows[i].ID)
			require.NoError(t, err)
			if tc.failed {
				assert.Equal(t, string(export.StatusFailed), row.Status)
				require.Error(t, tRepos.Exports.ClaimCollectionExport(ctx, g.ID, row.ID, ""))
			} else {
				assert.Equal(t, string(tc.status), row.Status)
			}
		})
	}
}

func TestClaimCollectionExportOnce(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "export-claim-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	row, err := tRepos.Exports.Create(ctx, g.ID)
	require.NoError(t, err)

	const artifactPath = "archive.zip"
	require.NoError(t, tRepos.Exports.ClaimCollectionExport(ctx, g.ID, row.ID, artifactPath))
	err = tRepos.Exports.ClaimCollectionExport(ctx, g.ID, row.ID, "other.zip")
	require.True(t, ent.IsNotFound(err), "second claim returned %v", err)

	got, err := tRepos.Exports.Get(ctx, g.ID, row.ID)
	require.NoError(t, err)
	assert.Equal(t, artifactPath, got.ArtifactPath)
	assert.Equal(t, string(export.StatusRunning), got.Status)
}
