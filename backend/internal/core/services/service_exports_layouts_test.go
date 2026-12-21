package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitylayout"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityplacement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// layoutSource is a group with one layout: a location with a floor plan, a rack
// placed on it with a picture, and a shelf placed on it without one.
type layoutSource struct {
	gid        uuid.UUID
	location   uuid.UUID
	drawing    uuid.UUID
	picture    uuid.UUID
	artifact   string
	archiveLen int64
}

func newLayoutSource(t *testing.T, ctx context.Context) layoutSource {
	t.Helper()
	src, err := tRepos.Groups.GroupCreate(ctx, "layout-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	locET, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, true)
	require.NoError(t, err)

	room, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Workshop", EntityTypeID: locET.ID})
	require.NoError(t, err)
	rack, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Rack 1", ParentID: room.ID, EntityTypeID: locET.ID})
	require.NoError(t, err)
	shelf, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Shelf A", ParentID: room.ID, EntityTypeID: locET.ID})
	require.NoError(t, err)
	_, err = tClient.Entity.UpdateOneID(shelf.ID).SetLayoutOrder(4).Save(ctx)
	require.NoError(t, err)

	drawing, err := tRepos.Attachments.Create(ctx, room.ID,
		repo.ItemCreateAttachment{Title: "layout-1.svg", Content: bytes.NewReader([]byte("<svg></svg>"))},
		attachment.TypeAttachment, false)
	require.NoError(t, err)
	picture, err := tRepos.Attachments.Create(ctx, rack.ID,
		repo.ItemCreateAttachment{Title: "rack.png", Content: bytes.NewReader([]byte("png body"))},
		attachment.TypePhoto, false)
	require.NoError(t, err)

	_, err = tRepos.Layouts.Create(ctx, src.ID, room.ID, 1200, 700)
	require.NoError(t, err)
	_, err = tRepos.Layouts.SetDrawing(ctx, src.ID, room.ID, &drawing.ID)
	require.NoError(t, err)
	_, err = tRepos.Layouts.SaveLayout(ctx, src.ID, room.ID, repo.LayoutSave{Placements: []repo.PlacementIn{
		{EntityID: rack.ID, X: 10.5, Y: 20.25, W: 80, H: 200, Rotate: -45, PictureID: &picture.ID},
		{EntityID: shelf.ID, X: 300, Y: 40, W: 120, H: 60},
	}})
	require.NoError(t, err)

	expRow, err := tRepos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	path, size, err := tSvc.Exports.buildArtifact(ctx, expRow.ID, src.ID)
	require.NoError(t, err)
	return layoutSource{gid: src.ID, location: room.ID, drawing: drawing.ID, picture: picture.ID, artifact: path, archiveLen: size}
}

// rewriteZip copies the archive at srcKey into a new upload for dst, letting
// edit change or drop each file. edit returns the file's new bytes, or false
// to leave the file out.
func rewriteZip(t *testing.T, ctx context.Context, srcKey string, dst uuid.UUID, edit func(name string, data []byte) ([]byte, bool)) (string, int64) {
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
		data, keep := edit(f.Name, data)
		if !keep {
			continue
		}
		w, err := zw.Create(f.Name)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	key := dst.String() + "/imports/" + uuid.New().String() + ".zip"
	require.NoError(t, bk.WriteAll(ctx, att.GetFullPath(key), out.Bytes(), nil))
	return key, int64(out.Len())
}

// editRows runs mutate over the rows of one table's file and leaves every other file as it is.
func editRows(t *testing.T, table string, mutate func(rows []map[string]any)) func(string, []byte) ([]byte, bool) {
	t.Helper()
	return func(name string, data []byte) ([]byte, bool) {
		if name != table+".json" {
			return data, true
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(data, &rows))
		mutate(rows)
		out, err := json.Marshal(rows)
		require.NoError(t, err)
		return out, true
	}
}

func importInto(t *testing.T, ctx context.Context, key string, size int64, dst uuid.UUID) error {
	t.Helper()
	row, err := tRepos.Exports.CreateImport(ctx, dst, key, size)
	require.NoError(t, err)
	return tSvc.Exports.runImport(ctx, dst, tUser.ID, row.ID, key)
}

func newEmptyGroup(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	g, err := tRepos.Groups.GroupCreate(ctx, "layout-dst-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	return g.ID
}

func TestExportRoundTripLayouts(t *testing.T) {
	ctx := context.Background()
	src := newLayoutSource(t, ctx)
	dst := newEmptyGroup(t, ctx)

	key := dst.String() + "/imports/" + uuid.New().String() + ".zip"
	require.NoError(t, copyBlobUnderTest(ctx, tSvc.Exports, src.artifact, key))
	require.NoError(t, importInto(t, ctx, key, src.archiveLen, dst))

	layouts, err := tClient.EntityLayout.Query().
		Where(entitylayout.HasEntityWith(entity.HasGroupWith(group.ID(dst)))).
		WithEntity().WithDrawing().
		All(ctx)
	require.NoError(t, err)
	require.Len(t, layouts, 1, "the layout must come across")
	l := layouts[0]
	assert.Equal(t, "Workshop", l.Edges.Entity.Name)
	assert.InDelta(t, 1200, l.Width, 0)
	assert.InDelta(t, 700, l.Height, 0)
	assert.NotEqual(t, src.location, l.Edges.Entity.ID, "import remaps the location")

	require.NotNil(t, l.Edges.Drawing, "the drawing link must be restored")
	assert.NotEqual(t, src.drawing, l.Edges.Drawing.ID, "the drawing is the imported attachment, not the old id")
	assert.Equal(t, "layout-1.svg", l.Edges.Drawing.Title)
	owner, err := l.Edges.Drawing.QueryEntity().Only(ctx)
	require.NoError(t, err)
	assert.Equal(t, l.Edges.Entity.ID, owner.ID, "the drawing belongs to the layout's own location")

	placements, err := l.QueryPlacements().WithEntity().WithPicture().Order(entityplacement.ByX()).All(ctx)
	require.NoError(t, err)
	require.Len(t, placements, 2)

	rack, shelf := placements[0], placements[1]
	assert.Equal(t, "Rack 1", rack.Edges.Entity.Name)
	assert.InDelta(t, 10.5, rack.X, 0)
	assert.InDelta(t, 20.25, rack.Y, 0)
	assert.InDelta(t, 80, rack.W, 0)
	assert.InDelta(t, 200, rack.H, 0)
	assert.InDelta(t, -45, rack.Rotate, 0)
	require.NotNil(t, rack.Edges.Picture, "the picture link must be restored")
	assert.NotEqual(t, src.picture, rack.Edges.Picture.ID)
	pictureOwner, err := rack.Edges.Picture.QueryEntity().Only(ctx)
	require.NoError(t, err)
	assert.Equal(t, rack.Edges.Entity.ID, pictureOwner.ID, "the picture belongs to the placed rack")

	assert.Equal(t, "Shelf A", shelf.Edges.Entity.Name)
	assert.Nil(t, shelf.Edges.Picture, "a placement with no picture stays without one")
	assert.Equal(t, 4, shelf.Edges.Entity.LayoutOrder, "layout_order is a column of entities and comes across with them")

	// The source group still has its own layout: an import copies, it does not move.
	n, err := tClient.EntityLayout.Query().
		Where(entitylayout.HasEntityWith(entity.HasGroupWith(group.ID(src.gid)))).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

// TestImportLayoutsRejectsRowsOutsideArchive covers a forged archive: a placement
// on a layout the archive does not have, or a drawing that is another group's
// attachment, must fail the import and leave nothing behind.
func TestImportLayoutsRejectsRowsOutsideArchive(t *testing.T) {
	ctx := context.Background()
	src := newLayoutSource(t, ctx)

	victim := newLayoutSource(t, ctx)

	cases := []struct {
		name  string
		table string
		set   func(row map[string]any)
	}{
		{"placement on a layout that is not in the archive", "entity_placements", func(r map[string]any) {
			r["entity_placement_layout"] = uuid.NewString()
		}},
		{"placement picture of another group", "entity_placements", func(r map[string]any) {
			r["entity_placement_picture"] = victim.picture.String()
		}},
		{"layout drawing of another group", "entity_layouts", func(r map[string]any) {
			r["entity_layout_drawing"] = victim.drawing.String()
		}},
		{"layout on a location of another group", "entity_layouts", func(r map[string]any) {
			r["entity_layout_entity"] = victim.location.String()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := newEmptyGroup(t, ctx)
			key, size := rewriteZip(t, ctx, src.artifact, dst, editRows(t, tc.table, func(rows []map[string]any) {
				require.NotEmpty(t, rows)
				tc.set(rows[0])
			}))

			err := importInto(t, ctx, key, size, dst)
			require.Error(t, err)
			require.ErrorContains(t, err, "not part of this export")

			n, err := tClient.EntityLayout.Query().
				Where(entitylayout.HasEntityWith(entity.HasGroupWith(group.ID(dst)))).Count(ctx)
			require.NoError(t, err)
			assert.Zero(t, n, "the rolled back import must leave no layout")
			entities, err := tClient.Entity.Query().Where(entity.HasGroupWith(group.ID(dst))).Count(ctx)
			require.NoError(t, err)
			assert.Zero(t, entities, "the rolled back import must leave no entity")
		})
	}
}

// TestImportArchiveWithoutLayouts is an archive from before layouts existed: the
// two files are not in the zip, and the import still works.
func TestImportArchiveWithoutLayouts(t *testing.T) {
	ctx := context.Background()
	src := newLayoutSource(t, ctx)
	dst := newEmptyGroup(t, ctx)

	key, size := rewriteZip(t, ctx, src.artifact, dst, func(name string, data []byte) ([]byte, bool) {
		return data, name != "entity_layouts.json" && name != "entity_placements.json"
	})
	require.NoError(t, importInto(t, ctx, key, size, dst))

	got, err := tClient.Entity.Query().Where(entity.HasGroupWith(group.ID(dst))).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, got, "the three locations still come across")
	n, err := tClient.EntityLayout.Query().
		Where(entitylayout.HasEntityWith(entity.HasGroupWith(group.ID(dst)))).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, n)
}

// dropBlob deletes an attachment's file from the blob store, as a drawing replace does after an export has read its row.
func dropBlob(t *testing.T, ctx context.Context, id uuid.UUID) {
	t.Helper()
	row, err := tClient.Attachment.Get(ctx, id)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, tRepos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	require.NoError(t, bucket.Delete(ctx, tRepos.Attachments.GetFullPath(row.Path)))
}

func rebuild(ctx context.Context, gid uuid.UUID) error {
	row, err := tRepos.Exports.Create(ctx, gid)
	if err != nil {
		return err
	}
	_, _, err = tSvc.Exports.buildArtifact(ctx, row.ID, gid)
	return err
}

// TestExportFailsWhenLayoutBlobIsMissing: a blob a layout or placement uses must not be left out of the archive, but a
// plain attachment whose blob is gone still is skipped, as it was before layouts.
func TestExportFailsWhenLayoutBlobIsMissing(t *testing.T) {
	ctx := context.Background()

	t.Run("drawing", func(t *testing.T) {
		src := newLayoutSource(t, ctx)
		dropBlob(t, ctx, src.drawing)
		err := rebuild(ctx, src.gid)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "used by a layout")
	})

	t.Run("placement picture", func(t *testing.T) {
		src := newLayoutSource(t, ctx)
		dropBlob(t, ctx, src.picture)
		require.Error(t, rebuild(ctx, src.gid))
	})

	t.Run("unrelated attachment", func(t *testing.T) {
		src := newLayoutSource(t, ctx)
		extra, err := tRepos.Attachments.Create(ctx, src.location,
			repo.ItemCreateAttachment{Title: "manual.pdf", Content: bytes.NewReader([]byte("pdf body"))},
			attachment.TypeAttachment, false)
		require.NoError(t, err)
		dropBlob(t, ctx, extra.ID)
		require.NoError(t, rebuild(ctx, src.gid), "a missing blob nothing points at is still skipped")
	})
}
