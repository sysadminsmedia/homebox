package services

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// TestImportRejectsCaseVariantColumns covers archives that repeat a guarded
// column under a different case. The exact-name guards never see the variant,
// while SQLite resolves it to the real column.
func TestImportRejectsCaseVariantColumns(t *testing.T) {
	ctx := context.Background()

	victim, err := tRepos.Groups.GroupCreate(ctx, "victim-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	src, err := tRepos.Groups.GroupCreate(ctx, "attacker-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)
	probe := "probe-" + fk.Str(8)
	item, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: probe, EntityTypeID: itemType.ID})
	require.NoError(t, err)
	_, err = tRepos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{
		Title:   probe + ".txt",
		Content: strings.NewReader("hello"),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)

	expRow, err := tRepos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	artifactPath, _, err := tSvc.Exports.buildArtifact(ctx, expRow.ID, src.ID)
	require.NoError(t, err)

	cases := []struct {
		table, col string
		val        any
	}{
		{"attachments", "PATH", "homebox.db"},
		{"attachments", "Path", victim.ID.String() + "/documents/abc"},
		{"entities", "Group_Entities", victim.ID.String()},
		{"entities", "ID", uuid.NewString()},
		{"entities", "rowid", 1},
	}
	for _, tc := range cases {
		t.Run(tc.table+"."+tc.col, func(t *testing.T) {
			dst, err := tRepos.Groups.GroupCreate(ctx, "attacker-dst-"+fk.Str(4), uuid.Nil)
			require.NoError(t, err)

			tampered := 0
			importKey, size := tamperedImportZip(t, ctx, artifactPath, dst.ID, tc.table, func(rows []map[string]any) {
				for _, r := range rows {
					r[tc.col] = tc.val
					tampered++
				}
			})
			require.Positive(t, tampered)
			impRow, err := tRepos.Exports.CreateImport(ctx, dst.ID, importKey, size)
			require.NoError(t, err)

			err = tSvc.Exports.runImport(ctx, dst.ID, tUser.ID, impRow.ID, importKey)
			require.ErrorContains(t, err, "unknown column")

			for _, gid := range []uuid.UUID{dst.ID, victim.ID} {
				n, err := tClient.Entity.Query().
					Where(entity.HasGroupWith(group.ID(gid)), entity.Name(probe)).
					Count(ctx)
				require.NoError(t, err)
				assert.Zero(t, n, "nothing from the archive may be inserted")
			}
		})
	}
}

// Column checks compare exact lower-case names, so the schema must stay lower case.
func TestExportTableColumnsAreValidIdentifiers(t *testing.T) {
	for _, spec := range exportTables {
		cols, err := tableColumns(context.Background(), tClient.Sql(), tSvc.Exports.dialect, spec.name)
		require.NoError(t, err)
		require.NotEmpty(t, cols, spec.name)
		for col := range cols {
			assert.True(t, isValidSQLIdent(col), "%s.%s", spec.name, col)
		}
	}
}
