package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func tagInGroup(gid uuid.UUID) predicate.Tag {
	return tag.HasGroupWith(group.ID(gid))
}

// TestExportRoundTrip writes some entities into a fresh source group, runs
// the export to produce a zip artifact, and then replays that artifact into
// a separate empty destination group. Counts and selected fields are
// asserted on the destination side.
//
// This is the load-bearing integration test for the raw-SQL dump/restore
// path: anything that doesn't round-trip cleanly (timestamps, UUIDs, JSON
// columns, self-referential FKs) shows up here.
func TestExportRoundTrip(t *testing.T) {
	ctx := context.Background()

	// --- Source group with data ----------------------------------------
	src, err := tRepos.Groups.GroupCreate(ctx, "export-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	containerET, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, true)
	require.NoError(t, err)
	itemET, err := tRepos.EntityTypes.Create(ctx, src.ID, repo.EntityTypeCreate{
		Name:   "Tool",
		Fields: []repo.EntityTypeFieldData{{Name: "Voltage", Type: "number", Required: true}},
	})
	require.NoError(t, err)

	// One location, one item nested in it.
	loc, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         defaultLocationGarage,
		Description:  "primary",
		EntityTypeID: containerET.ID,
	})
	require.NoError(t, err)

	item, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Drill",
		Description:  "cordless",
		ParentID:     loc.ID,
		EntityTypeID: itemET.ID,
		Fields:       []repo.EntityFieldData{{Name: "Voltage", Type: "number", TextValue: "18"}},
	})
	require.NoError(t, err)

	// Tag and link to the item (exercises the tag_entities junction).
	tg, err := tRepos.Tags.Create(ctx, src.ID, repo.TagCreate{
		Name:        "tools",
		Description: "stuff that hits other stuff",
	})
	require.NoError(t, err)
	_, err = tClient.Entity.UpdateOneID(item.ID).AddTagIDs(tg.ID).Save(ctx)
	require.NoError(t, err)

	// Real attachment + a fabricated thumbnail row pointing at it.
	// This is the scenario that broke before: the thumbnail row has
	// entity_attachments=NULL and is reachable only via the parent's
	// attachment_thumbnail FK, so the original entity-only scope missed it.
	parentAtt, err := tRepos.Attachments.Create(ctx, item.ID,
		repo.ItemCreateAttachment{
			Title:   "manual.pdf",
			Content: bytes.NewReader([]byte("dummy pdf body")),
		},
		attachment.TypeManual, false)
	require.NoError(t, err)

	srcGroup, err := tClient.Group.Get(ctx, src.ID)
	require.NoError(t, err)
	thumbUpload, err := tRepos.Attachments.UploadFile(ctx, srcGroup,
		repo.ItemCreateAttachment{
			Title:   "manual-thumb",
			Content: bytes.NewReader([]byte("dummy thumbnail body")),
		})
	require.NoError(t, err)
	thumbAtt, err := tClient.Attachment.Create().
		SetType(attachment.TypeThumbnail).
		SetTitle("manual-thumb").
		SetPath(thumbUpload.Path).
		SetMimeType("image/webp").
		Save(ctx)
	require.NoError(t, err)
	_, err = tClient.Attachment.UpdateOneID(parentAtt.ID).SetThumbnailID(thumbAtt.ID).Save(ctx)
	require.NoError(t, err)

	// --- Export --------------------------------------------------------
	expRow, err := tRepos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)

	artifactPath, sizeBytes, err := tSvc.Exports.buildArtifact(ctx, expRow.ID, src.ID)
	require.NoError(t, err)
	require.NotEmpty(t, artifactPath)
	require.Positive(t, sizeBytes)

	// Artifact must live under the source group's prefix.
	assert.True(t, strings.HasPrefix(artifactPath, src.ID.String()+"/exports/"),
		"artifact path %q must be scoped to source group", artifactPath)

	// --- Destination: fresh group with seeded defaults -----------------
	// Mirror what real registration does: a new group has default locations
	// and tags but no items. The import must tolerate this and wipe them.
	dst, err := tRepos.Groups.GroupCreate(ctx, "export-dst-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	dstContainerET, err := tRepos.EntityTypes.GetDefault(ctx, dst.ID, true)
	require.NoError(t, err)
	for _, name := range []string{"Living Room", defaultLocationGarage, "Kitchen"} {
		_, err := tRepos.Entities.Create(ctx, dst.ID, repo.EntityCreate{
			Name:         name,
			EntityTypeID: dstContainerET.ID,
		})
		require.NoError(t, err)
	}
	for _, name := range []string{"Appliances", "Electronics"} {
		_, err := tRepos.Tags.Create(ctx, dst.ID, repo.TagCreate{Name: name})
		require.NoError(t, err)
	}

	ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, dst.ID)
	require.NoError(t, err)
	require.True(t, ready, "dst group with only seeded defaults must be importable")

	// Stage the just-built artifact as if it had been uploaded for import.
	// We re-publish it under the destination's import prefix to satisfy the
	// worker's scope check.
	importKey := dst.ID.String() + "/imports/" + uuid.New().String() + ".zip"
	require.NoError(t, copyBlobUnderTest(ctx, tSvc.Exports, artifactPath, importKey))

	// Create the tracked import row the worker reads to find the upload key
	// and to report status/progress against.
	impRow, err := tRepos.Exports.CreateImport(ctx, dst.ID, importKey, sizeBytes)
	require.NoError(t, err)
	tSvc.Exports.RunImport(ctx, dst.ID, tUser.ID, impRow.ID)

	// --- Assertions ----------------------------------------------------
	dstEntities, err := tClient.Entity.Query().Where(entity.HasGroupWith(group.ID(dst.ID))).All(ctx)
	require.NoError(t, err)
	require.Len(t, dstEntities, 2, "exactly the location and the item should remain — seeded defaults wiped, source data restored")

	gotItem, err := tClient.Entity.Query().
		Where(entity.HasGroupWith(group.ID(dst.ID)), entity.Name("Drill")).
		Only(ctx)
	require.NoError(t, err)

	parent, err := gotItem.QueryParent().Only(ctx)
	require.NoError(t, err)
	assert.Equal(t, defaultLocationGarage, parent.Name, "parent FK must be restored on second pass")

	tags, err := gotItem.QueryTag().All(ctx)
	require.NoError(t, err)
	require.Len(t, tags, 1, "tag_entities junction must round-trip")
	assert.Equal(t, "tools", tags[0].Name)

	dstTypes, err := tRepos.EntityTypes.GetAll(ctx, dst.ID)
	require.NoError(t, err)
	tool, ok := lo.Find(dstTypes, func(et repo.EntityTypeSummary) bool { return et.Name == "Tool" })
	require.True(t, ok)
	require.Len(t, tool.Fields, 1)
	assert.NotEqual(t, itemET.Fields[0].ID, tool.Fields[0].ID, "import should remap PKs")
	imported, err := tRepos.Entities.GetOne(ctx, gotItem.ID)
	require.NoError(t, err)
	require.Len(t, imported.Fields, 1)
	assert.Equal(t, tool.Fields[0].ID, *imported.Fields[0].DefinitionID)

	// Seeded tags must be gone — only the imported "tools" tag should remain.
	allTags, err := tClient.Tag.Query().Where(tagInGroup(dst.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, allTags, 1, "seeded tags should have been wiped")
	assert.Equal(t, "tools", allTags[0].Name)

	// IDs are intentionally regenerated on import (so re-importing the same
	// archive into a server that already has the data doesn't conflict on
	// PK). Names + relationship structure are what matters.
	assert.NotEqual(t, item.ID, gotItem.ID, "import should remap PKs")
	assert.NotEqual(t, tg.ID, tags[0].ID, "import should remap PKs")

	// Attachment + thumbnail must both round-trip with the parent→thumbnail
	// link intact and both blobs present at their new on-disk paths.
	gotAtts, err := gotItem.QueryAttachments().All(ctx)
	require.NoError(t, err)
	require.Len(t, gotAtts, 1, "parent attachment row must round-trip")

	gotThumb, err := gotAtts[0].QueryThumbnail().Only(ctx)
	require.NoError(t, err, "parent attachment must have its thumbnail edge restored")
	assert.Equal(t, "image/webp", gotThumb.MimeType)

	// Imported paths must be rewritten to the destination group's prefix —
	// otherwise the DB would point at the source group and on-delete cascade
	// would leak blobs.
	dstPrefix := dst.ID.String() + "/"
	assert.True(t, strings.HasPrefix(gotAtts[0].Path, dstPrefix),
		"parent attachment path must point at dst group (got %q)", gotAtts[0].Path)
	assert.True(t, strings.HasPrefix(gotThumb.Path, dstPrefix),
		"thumbnail path must point at dst group (got %q)", gotThumb.Path)
	assert.NotContains(t, gotAtts[0].Path, src.ID.String(),
		"source gid must not appear anywhere in the imported path")

	bk, err := blob.OpenBucket(ctx, tRepos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bk.Close() }()

	parentBlob, err := bk.ReadAll(ctx, tRepos.Attachments.GetFullPath(gotAtts[0].Path))
	require.NoError(t, err, "parent attachment blob must be present at the rewritten path")
	assert.Equal(t, "dummy pdf body", string(parentBlob))

	thumbBlob, err := bk.ReadAll(ctx, tRepos.Attachments.GetFullPath(gotThumb.Path))
	require.NoError(t, err, "thumbnail blob must be present at the rewritten path")
	assert.Equal(t, "dummy thumbnail body", string(thumbBlob))
}

func TestCSVExportImportPreservesItemParent(t *testing.T) {
	ctx := context.Background()

	src, err := tRepos.Groups.GroupCreate(ctx, "csv-parent-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	locationType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, true)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)

	location, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "loc-ref",
		Name:         defaultLocationGarage,
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)

	parent, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "parent-ref",
		Name:         "Toolbox",
		ParentID:     location.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	_, err = tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "child-ref",
		Name:         "Screwdriver",
		ParentID:     parent.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	rows, err := tSvc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
	require.NoError(t, err)

	header := rows[0]
	col := func(name string) int {
		t.Helper()
		for i, h := range header {
			if h == name {
				return i
			}
		}
		require.FailNowf(t, "missing CSV column", "column %q not found in %v", name, header)
		return -1
	}

	nameCol := col("HB.name")
	parentRefCol := col("HB.parent_import_ref")
	locationCol := col("HB.location")

	var childRow []string
	for _, row := range rows[1:] {
		if row[nameCol] == "Screwdriver" {
			childRow = row
			break
		}
	}
	require.NotNil(t, childRow)
	assert.Equal(t, "parent-ref", childRow[parentRefCol])
	assert.Equal(t, defaultLocationGarage, childRow[locationCol])

	importRows := [][]string{header}
	for _, row := range rows[1:] {
		if row[nameCol] != defaultLocationGarage {
			importRows = append(importRows, row)
		}
	}

	var csvBuf bytes.Buffer
	writer := csv.NewWriter(&csvBuf)
	require.NoError(t, writer.WriteAll(importRows))
	require.NoError(t, writer.Error())

	dst, err := tRepos.Groups.GroupCreate(ctx, "csv-parent-dst-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	imported, err := tSvc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(csvBuf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, len(importRows)-1, imported)

	importedChild, err := tRepos.Entities.GetByRef(ctx, dst.ID, "child-ref")
	require.NoError(t, err)
	require.NotNil(t, importedChild.Parent)
	assert.Equal(t, "Toolbox", importedChild.Parent.Name)
}

func TestCSVExportImportPreservesRepeatedCustomFields(t *testing.T) {
	const (
		importRef = "pressing-ref"
		matrix    = "Matrix / Runout"
		pressedBy = "Pressed By"
	)
	ctx := t.Context()
	src, err := tRepos.Groups.GroupCreate(ctx, "csv-fields-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	dst, err := tRepos.Groups.GroupCreate(ctx, "csv-fields-dst-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	locationType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, true)
	require.NoError(t, err)
	location, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Record shelf",
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)

	fields := []repo.EntityFieldData{
		{Name: matrix, Type: "text", TextValue: "SIDE A-1"},
		{Name: matrix, Type: "text", TextValue: "SIDE B-2"},
		{Name: pressedBy, Type: "text", TextValue: "Plant A, Berlin"},
		{Name: pressedBy, Type: "text", TextValue: "Plant B"},
	}
	_, err = tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:      "Original pressing",
		ImportRef: importRef,
		Quantity:  1,
		ParentID:  location.ID,
		Fields:    fields,
	})
	require.NoError(t, err)

	rows, err := tSvc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
	require.NoError(t, err)
	require.Len(t, rows, 3)
	refCol := slices.Index(rows[0], "HB.import_ref")
	require.GreaterOrEqual(t, refCol, 0)
	// Only import the pressing; CSV imports create locations from HB.location.
	importRows := [][]string{rows[0]}
	for _, row := range rows[1:] {
		if row[refCol] == importRef {
			importRows = append(importRows, row)
		}
	}
	require.Len(t, importRows, 2)

	var file bytes.Buffer
	require.NoError(t, csv.NewWriter(&file).WriteAll(importRows))

	// A repeated import updates the same item without accumulating field copies.
	var importedID uuid.UUID
	for run := range 2 {
		count, err := tSvc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(file.Bytes()))
		require.NoError(t, err)
		require.Equal(t, 1, count)

		got, err := tRepos.Entities.GetByRef(ctx, dst.ID, importRef)
		require.NoError(t, err)
		if run == 0 {
			importedID = got.ID
		} else {
			assert.Equal(t, importedID, got.ID)
		}
		for i := range got.Fields {
			got.Fields[i].ID = uuid.Nil
		}
		assert.ElementsMatch(t, fields, got.Fields)
	}
}

func TestCSVImportRejectsSelfParentRef(t *testing.T) {
	ctx := context.Background()

	dst, err := tRepos.Groups.GroupCreate(ctx, "csv-self-parent-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	csvData := strings.Join([]string{
		"HB.import_ref,HB.parent_import_ref,HB.location,HB.name",
		"self-ref,self-ref," + defaultLocationGarage + ",Loop",
		"",
	}, "\n")

	_, err = tSvc.Entities.CsvImport(ctx, dst.ID, strings.NewReader(csvData))
	require.Error(t, err)
	assert.ErrorContains(t, err, `entity "self-ref" cannot be its own parent`)
}

// TestIsGroupReadyForImport_BlocksUserCreatedRows asserts that the import
// gate blocks not just on items but on user-created rows in any table the
// import would wipe (tags, entity_templates, notifiers, custom entity_types,
// and custom locations beyond the seeded baseline). The pure-seed and
// pure-empty cases must still pass.
func TestIsGroupReadyForImport_BlocksUserCreatedRows(t *testing.T) {
	ctx := context.Background()

	t.Run("empty group passes", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-empty-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.True(t, ready, "empty group must be importable")
	})

	t.Run("only seeded defaults passes", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-seed-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		locET, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, true)
		require.NoError(t, err)
		for _, name := range []string{"Living Room", defaultLocationGarage, "Kitchen", "Bedroom", "Bathroom", "Office", "Attic", "Basement"} {
			_, err := tRepos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: name, EntityTypeID: locET.ID})
			require.NoError(t, err)
		}
		for _, name := range []string{"Appliances", "IOT", "Electronics", "Servers", "General", "Important"} {
			_, err := tRepos.Tags.Create(ctx, g.ID, repo.TagCreate{Name: name})
			require.NoError(t, err)
		}
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.True(t, ready, "full seed baseline must be importable")
	})

	t.Run("extra tag blocks", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-tag-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		for i := 0; i <= len(defaultTags()); i++ {
			_, err := tRepos.Tags.Create(ctx, g.ID, repo.TagCreate{Name: fk.Str(8)})
			require.NoError(t, err)
		}
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.False(t, ready, "tag count beyond seed baseline must block")
	})

	t.Run("extra location blocks", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-loc-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		locET, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, true)
		require.NoError(t, err)
		for i := 0; i <= len(defaultLocations()); i++ {
			_, err := tRepos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: fk.Str(8), EntityTypeID: locET.ID})
			require.NoError(t, err)
		}
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.False(t, ready, "location count beyond seed baseline must block")
	})

	t.Run("notifier blocks", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-not-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		_, err = tRepos.Notifiers.Create(ctx, g.ID, tUser.ID, repo.NotifierCreate{
			Name:     "n",
			URL:      "ntfy://x/topic",
			IsActive: true,
		})
		require.NoError(t, err)
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.False(t, ready, "any notifier must block")
	})

	t.Run("template blocks", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-tpl-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		_, err = tRepos.EntityTemplates.Create(ctx, g.ID, repo.EntityTemplateCreate{Name: "t"})
		require.NoError(t, err)
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.False(t, ready, "any entity template must block")
	})

	t.Run("custom entity_type blocks", func(t *testing.T) {
		g, err := tRepos.Groups.GroupCreate(ctx, "ready-et-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		// Trigger lazy creation of both defaults, then add a third custom type.
		_, err = tRepos.EntityTypes.GetDefault(ctx, g.ID, true)
		require.NoError(t, err)
		_, err = tRepos.EntityTypes.GetDefault(ctx, g.ID, false)
		require.NoError(t, err)
		_, err = tRepos.EntityTypes.Create(ctx, g.ID, repo.EntityTypeCreate{Name: "Custom", IsLocation: false})
		require.NoError(t, err)
		ready, err := tSvc.Exports.IsGroupReadyForImport(ctx, g.ID)
		require.NoError(t, err)
		assert.False(t, ready, "entity_type beyond Item/Location defaults must block")
	})
}

// TestPublishJobsTopicReuse guards against #1592: the mem:// pubsub driver
// returns a shared singleton topic per URL, so the old per-publish Shutdown
// permanently broke every publish after the first ("pubsub: Topic has been
// Shutdown") until the process restarted. Publishing twice on each topic
// must succeed.
func TestPublishJobsTopicReuse(t *testing.T) {
	ctx := context.Background()

	for i := 1; i <= 2; i++ {
		require.NoError(t, tSvc.Exports.publishExportJob(ctx, uuid.New(), uuid.New()),
			"export publish attempt %d", i)
		require.NoError(t, tSvc.Exports.publishImportJob(ctx, uuid.New(), uuid.New(), uuid.New()),
			"import publish attempt %d", i)
	}
}

// copyBlobUnderTest reuses the export service's bucket plumbing to copy a
// blob from one key to another in the same backing store. Used to "stage"
// the just-produced export under the destination group's import prefix.
func copyBlobUnderTest(ctx context.Context, svc *ExportService, srcKey, dstKey string) error {
	att := svc.repos.Attachments
	bk, err := blob.OpenBucket(ctx, att.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bk.Close() }()

	r, err := bk.NewReader(ctx, att.GetFullPath(srcKey), nil)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	w, err := bk.NewWriter(ctx, att.GetFullPath(dstKey), nil)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// tamperedImportZip rebuilds the export zip stored at srcKey with the rows of
// one table rewritten by mutate, stages the result as an import upload for
// dst, and returns the upload key and size.
func tamperedImportZip(t *testing.T, ctx context.Context, srcKey string, dst uuid.UUID, table string, mutate func(rows []map[string]any)) (string, int64) {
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
		if f.Name == table+".json" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			mutate(rows)
			data, err = json.Marshal(rows)
			require.NoError(t, err)
		}
		w, err := zw.Create(f.Name)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	importKey := dst.String() + "/imports/" + uuid.New().String() + ".zip"
	require.NoError(t, bk.WriteAll(ctx, att.GetFullPath(importKey), out.Bytes(), nil))
	return importKey, int64(out.Len())
}

// TestImportRejectsForeignKeyOutsideArchive asserts that an import cannot
// smuggle a reference to a row owned by another group. Every FK in a
// legitimate export resolves inside the archive; a UUID that is not in the
// archive's id map used to be passed through verbatim and accepted by the
// id-only DB FK constraint, which let an attacker parent their entity under
// a victim group's location and read its ancestor chain.
func TestImportRejectsForeignKeyOutsideArchive(t *testing.T) {
	ctx := context.Background()

	// Victim group with a location whose id the attacker "knows".
	victim, err := tRepos.Groups.GroupCreate(ctx, "victim-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	victimLocET, err := tRepos.EntityTypes.GetDefault(ctx, victim.ID, true)
	require.NoError(t, err)
	victimLoc, err := tRepos.Entities.Create(ctx, victim.ID, repo.EntityCreate{
		Name:         "Victim Vault",
		EntityTypeID: victimLocET.ID,
	})
	require.NoError(t, err)

	// Attacker's source group: produce a legitimate export to tamper with.
	src, err := tRepos.Groups.GroupCreate(ctx, "attacker-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	srcItemET, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)
	_, err = tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Probe",
		EntityTypeID: srcItemET.ID,
	})
	require.NoError(t, err)
	expRow, err := tRepos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	artifactPath, _, err := tSvc.Exports.buildArtifact(ctx, expRow.ID, src.ID)
	require.NoError(t, err)

	cases := []struct{ name, col string }{
		{"parent FK", "entity_children"},
		{"location override FK", "entity_location_entities"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst, err := tRepos.Groups.GroupCreate(ctx, "attacker-dst-"+fk.Str(4), uuid.Nil)
			require.NoError(t, err)

			importKey, size := tamperedImportZip(t, ctx, artifactPath, dst.ID, "entities", func(rows []map[string]any) {
				for _, r := range rows {
					if r["name"] == "Probe" {
						r[tc.col] = victimLoc.ID.String()
					}
				}
			})
			impRow, err := tRepos.Exports.CreateImport(ctx, dst.ID, importKey, size)
			require.NoError(t, err)

			err = tSvc.Exports.runImport(ctx, dst.ID, tUser.ID, impRow.ID, importKey)
			require.Error(t, err, "import pointing at another group's row must fail")
			require.ErrorContains(t, err, "not part of this export")

			// The tx rolled back: nothing from the archive landed in dst and no
			// row anywhere references the victim's location.
			n, err := tClient.Entity.Query().
				Where(entity.HasGroupWith(group.ID(dst.ID)), entity.Name("Probe")).
				Count(ctx)
			require.NoError(t, err)
			assert.Zero(t, n, "tampered row must not be inserted")

			refs, err := tClient.Entity.Query().
				Where(entity.Or(
					entity.HasParentWith(entity.ID(victimLoc.ID)),
					entity.HasLocationWith(entity.ID(victimLoc.ID)),
				)).
				Count(ctx)
			require.NoError(t, err)
			assert.Zero(t, refs, "no entity may reference the victim's location")
		})
	}
}

// TestExportTablesCoverAllForeignKeys guards against schema drift: every FK
// column the destination database has on an exported table must be handled
// by the tableSpec (group/user/fk/defer). A FK column the spec does not know
// about would otherwise be inserted verbatim from the archive — which is
// exactly what rejectUnmappedFKColumns refuses at import time, so this test
// makes a legitimate export carrying such a column fail here first.
func TestExportTablesCoverAllForeignKeys(t *testing.T) {
	ctx := context.Background()
	db := tSvc.Exports.db.Sql()
	for _, spec := range exportTables {
		dbFKs, err := fkColumns(ctx, db, tSvc.Exports.dialect, spec.name)
		require.NoError(t, err)
		require.NotEmpty(t, dbFKs, "introspection returned no FK columns for %s", spec.name)

		known := map[string]struct{}{}
		for _, c := range spec.groupCols {
			known[c] = struct{}{}
		}
		for _, c := range spec.userCols {
			known[c] = struct{}{}
		}
		for c := range spec.fkCols {
			known[c] = struct{}{}
		}
		for c := range spec.deferCols {
			known[c] = struct{}{}
		}
		for col := range dbFKs {
			_, ok := known[col]
			assert.True(t, ok, "table %s: FK column %q is not covered by exportTables", spec.name, col)
		}
	}
}

func TestUpgradeEntityTypeRows(t *testing.T) {
	const createdAt, needsParent = "created_at", "needs_parent"
	const older, newer = "2024-01-01T00:00:00Z", "2025-01-01T00:00:00Z"
	book := map[string]any{"name": "Book", "is_location": float64(0), createdAt: newer}
	item := map[string]any{"name": "Item", "is_location": false, createdAt: older}
	location := map[string]any{"name": "Location", "is_location": float64(1), createdAt: older}
	upgradeRows("entity_types", []map[string]any{book, item, location})

	assert.Equal(t, map[string]any{"name": "Book", needsParent: true, createdAt: newer}, book)
	assert.Equal(t, map[string]any{"name": "Item", needsParent: true, "menu_position": 0, createdAt: older}, item)
	assert.Equal(t, map[string]any{
		"name": "Location", needsParent: false, "menu_position": 1, createdAt: older,
		"has_quantity": false, "has_identification": false, "has_purchase": false,
		"has_warranty": false, "has_sold": false, "has_maintenance": false,
	}, location)

	current := map[string]any{"name": "Shelf", needsParent: false, "has_purchase": true}
	upgradeRows("entity_types", []map[string]any{current})
	assert.Equal(t, map[string]any{"name": "Shelf", needsParent: false, "has_purchase": true}, current)
}

func TestRejectUnmappedFKColumns(t *testing.T) {
	dbFKs := map[string]struct{}{"a_fk": {}, "b_fk": {}}
	known := map[string]struct{}{"a_fk": {}}

	require.NoError(t, rejectUnmappedFKColumns(map[string]any{"a_fk": "x", "name": "n"}, "t", dbFKs, known))
	require.NoError(t, rejectUnmappedFKColumns(map[string]any{"b_fk": nil}, "t", dbFKs, known))
	require.NoError(t, rejectUnmappedFKColumns(map[string]any{"b_fk": ""}, "t", dbFKs, known))

	err := rejectUnmappedFKColumns(map[string]any{"b_fk": uuid.NewString()}, "t", dbFKs, known)
	require.Error(t, err)
	assert.ErrorContains(t, err, `"b_fk"`)
}

// TestExportOmitsNotifierURLs guards against cross-user credential disclosure:
// any group member can create and download an export, but notifier URLs carry
// each member's third-party credentials and are otherwise only visible to their
// owner. The archive must not contain them.
func TestExportOmitsNotifierURLs(t *testing.T) {
	ctx := context.Background()

	g, err := tRepos.Groups.GroupCreate(ctx, "export-notifier-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	const secretURL = "smtp://user:s3cret-pass@mail.example:25/?fromAddress=a@example.com&toAddresses=b@example.com"
	_, err = tRepos.Notifiers.Create(ctx, g.ID, tUser.ID, repo.NotifierCreate{
		Name:     "mail",
		URL:      secretURL,
		IsActive: true,
	})
	require.NoError(t, err)

	expRow, err := tRepos.Exports.Create(ctx, g.ID)
	require.NoError(t, err)
	artifactPath, _, err := tSvc.Exports.buildArtifact(ctx, expRow.ID, g.ID)
	require.NoError(t, err)

	att := tSvc.Exports.repos.Attachments
	bk, err := blob.OpenBucket(ctx, att.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bk.Close() }()
	raw, err := bk.ReadAll(ctx, att.GetFullPath(artifactPath))
	require.NoError(t, err)

	assert.NotContains(t, string(raw), "s3cret-pass", "raw archive must not contain notifier credentials")

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	found := false
	for _, f := range zr.File {
		if f.Name != "notifiers.json" {
			continue
		}
		found = true
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		require.NoError(t, err)
		assert.JSONEq(t, "[]", string(data))
	}
	assert.True(t, found, "notifiers.json should still be present so the archive layout is unchanged")
}
