package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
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
	itemET, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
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
	assert.Equal(t, src.ID.String()+"/exports/"+expRow.ID.String()+".zip", artifactPath,
		"the group export slot must reuse one bounded artifact key")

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

func TestCSVExportImportPreservesExplicitPhysicalLocation(t *testing.T) {
	ctx := context.Background()

	src, err := tRepos.Groups.GroupCreate(ctx, "csv-override-src-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	locationType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, true)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)

	room, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Storage Room",
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)
	shelf, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Shelf 1",
		ParentID:     room.ID,
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)
	binA, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Bin A",
		ParentID:     shelf.ID,
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)
	binB, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		Name:         "Bin B",
		ParentID:     room.ID,
		EntityTypeID: locationType.ID,
	})
	require.NoError(t, err)

	device, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "device-ref",
		Name:         "Device",
		ParentID:     binB.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	adapter, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "adapter-ref",
		Name:         "Power Adapter",
		ParentID:     binA.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	// Reparent adapter to device while keeping its explicit physical location in Bin A.
	adapter, err = tRepos.Entities.UpdateByGroup(ctx, src.ID, repo.EntityUpdate{
		ID:         adapter.ID,
		Name:       adapter.Name,
		Quantity:   1,
		ParentID:   device.ID,
		LocationID: binA.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, adapter.Parent)
	assert.Equal(t, device.ID, adapter.Parent.ID)
	require.NotNil(t, adapter.Location)
	assert.Equal(t, binA.ID, adapter.Location.ID)

	// Inheriting child under the overridden adapter inherits Bin B (parent chain),
	// matching resolveEntityLocation.
	_, err = tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "cable-ref",
		Name:         "DC Cable",
		ParentID:     adapter.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	// Deeply nested inheriting items in Bin B must not leak item names into HB.location.
	tray, err := tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "tray-ref",
		Name:         "Organizer Tray",
		ParentID:     device.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)
	_, err = tRepos.Entities.Create(ctx, src.ID, repo.EntityCreate{
		ImportRef:    "screw-ref",
		Name:         "Mounting Screw",
		ParentID:     tray.ID,
		EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)

	exportRows := func() ([]string, map[string][]string) {
		t.Helper()
		rows, err := tSvc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
		require.NoError(t, err)
		header := rows[0]
		nameCol := slices.Index(header, "HB.name")
		require.GreaterOrEqual(t, nameCol, 0)
		byName := make(map[string][]string, len(rows)-1)
		for _, r := range rows[1:] {
			byName[r[nameCol]] = r
		}
		return header, byName
	}

	header, byName := exportRows()
	locCol := slices.Index(header, "HB.location")
	parentRefCol := slices.Index(header, "HB.parent_import_ref")
	require.GreaterOrEqual(t, locCol, 0)
	require.GreaterOrEqual(t, parentRefCol, 0)

	assert.Equal(t, "Storage Room / Bin B", byName["Device"][locCol])
	assert.Equal(t, "Storage Room / Shelf 1 / Bin A", byName["Power Adapter"][locCol])
	assert.Equal(t, "device-ref", byName["Power Adapter"][parentRefCol])
	assert.Equal(t, "Storage Room / Bin B", byName["DC Cable"][locCol])
	assert.Equal(t, "adapter-ref", byName["DC Cable"][parentRefCol])
	assert.Equal(t, "Storage Room / Bin B", byName["Organizer Tray"][locCol])
	assert.Equal(t, "device-ref", byName["Organizer Tray"][parentRefCol])
	assert.Equal(t, "Storage Room / Bin B", byName["Mounting Screw"][locCol])
	assert.Equal(t, "tray-ref", byName["Mounting Screw"][parentRefCol])

	// Round-trip CSV import into a clean group must preserve parent and differing
	// physical location without creating overrides on inheriting children.
	importRows := [][]string{
		header,
		byName["Mounting Screw"], // intentionally child-before-parent order
		byName["DC Cable"],
		byName["Power Adapter"],
		byName["Organizer Tray"],
		byName["Device"],
	}
	var csvBuf bytes.Buffer
	require.NoError(t, csv.NewWriter(&csvBuf).WriteAll(importRows))

	dst, err := tRepos.Groups.GroupCreate(ctx, "csv-override-dst-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	imported, err := tSvc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(csvBuf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, len(importRows)-1, imported)

	dstAdapter, err := tRepos.Entities.GetByRef(ctx, dst.ID, "adapter-ref")
	require.NoError(t, err)
	require.NotNil(t, dstAdapter.Parent)
	assert.Equal(t, "Device", dstAdapter.Parent.Name)
	require.NotNil(t, dstAdapter.Location)
	assert.Equal(t, "Bin A", dstAdapter.Location.Name)
	require.NotNil(t, dstAdapter.LocationID)
	assert.Equal(t, dstAdapter.Location.ID, *dstAdapter.LocationID)

	dstCable, err := tRepos.Entities.GetByRef(ctx, dst.ID, "cable-ref")
	require.NoError(t, err)
	require.NotNil(t, dstCable.Parent)
	assert.Equal(t, "Power Adapter", dstCable.Parent.Name)
	require.NotNil(t, dstCable.Location)
	assert.Equal(t, "Bin B", dstCable.Location.Name)
	assert.Nil(t, dstCable.LocationID, "inheriting child must not gain an explicit location override")

	dstScrew, err := tRepos.Entities.GetByRef(ctx, dst.ID, "screw-ref")
	require.NoError(t, err)
	require.NotNil(t, dstScrew.Parent)
	assert.Equal(t, "Organizer Tray", dstScrew.Parent.Name)
	require.NotNil(t, dstScrew.Location)
	assert.Equal(t, "Bin B", dstScrew.Location.Name)
	assert.Nil(t, dstScrew.LocationID)

	// Re-importing with adapter's HB.location changed to Bin B clears the override.
	updatedAdapterRow := slices.Clone(byName["Power Adapter"])
	updatedAdapterRow[locCol] = "Storage Room / Bin B"
	var reimportBuf bytes.Buffer
	require.NoError(t, csv.NewWriter(&reimportBuf).WriteAll([][]string{header, updatedAdapterRow}))
	_, err = tSvc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(reimportBuf.Bytes()))
	require.NoError(t, err)

	dstAdapterAfter, err := tRepos.Entities.GetByRef(ctx, dst.ID, "adapter-ref")
	require.NoError(t, err)
	require.NotNil(t, dstAdapterAfter.Parent)
	assert.Equal(t, "Device", dstAdapterAfter.Parent.Name)
	require.NotNil(t, dstAdapterAfter.Location)
	assert.Equal(t, "Bin B", dstAdapterAfter.Location.Name)
	assert.Nil(t, dstAdapterAfter.LocationID, "moving adapter to parent's location clears override")

	// Intentional child-location synchronization on the source group clears the
	// explicit override while keeping parentage intact, so CSV now exports Bin B.
	_, err = tRepos.Entities.UpdateByGroup(ctx, src.ID, repo.EntityUpdate{
		ID:                       device.ID,
		Name:                     device.Name,
		Quantity:                 1,
		ParentID:                 binB.ID,
		SyncChildEntityLocations: true,
	})
	require.NoError(t, err)

	header, byName = exportRows()
	locCol = slices.Index(header, "HB.location")
	parentRefCol = slices.Index(header, "HB.parent_import_ref")
	assert.Equal(t, "Storage Room / Bin B", byName["Power Adapter"][locCol])
	assert.Equal(t, "device-ref", byName["Power Adapter"][parentRefCol])
}

func TestCSVPartialImportConsultsCSVParentRefsAcrossOmittedIntermediate(t *testing.T) {
	ctx := context.Background()

	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-partial-override-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	locType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, true)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, grp.ID, false)
	require.NoError(t, err)

	locA, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "A", EntityTypeID: locType.ID})
	require.NoError(t, err)
	locB, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{Name: "B", EntityTypeID: locType.ID})
	require.NoError(t, err)

	qItem, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "q-ref", Name: "Q", ParentID: locB.ID, EntityTypeID: itemType.ID})
	require.NoError(t, err)
	pItem, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "p-ref", Name: "P", ParentID: qItem.ID, LocationID: locA.ID, EntityTypeID: itemType.ID})
	require.NoError(t, err)
	eItem, err := tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "e-ref", Name: "E", ParentID: pItem.ID, EntityTypeID: itemType.ID})
	require.NoError(t, err)
	_, err = tRepos.Entities.Create(ctx, grp.ID, repo.EntityCreate{ImportRef: "c-ref", Name: "C", ParentID: eItem.ID, EntityTypeID: itemType.ID})
	require.NoError(t, err)

	// Partial CSV import contains C (parent E omitted) and P (parent Q omitted),
	// with C before P so P is temporarily parented to A during the first pass.
	csvData := strings.Join([]string{
		"HB.import_ref,HB.parent_import_ref,HB.location,HB.name",
		"c-ref,e-ref,B,C",
		"p-ref,q-ref,A,P",
		"",
	}, "\n")
	imported, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(csvData))
	require.NoError(t, err)
	require.Equal(t, 2, imported)

	gotP, err := tRepos.Entities.GetByRef(ctx, grp.ID, "p-ref")
	require.NoError(t, err)
	require.NotNil(t, gotP.Parent)
	assert.Equal(t, qItem.ID, gotP.Parent.ID)
	require.NotNil(t, gotP.LocationID)
	assert.Equal(t, locA.ID, *gotP.LocationID)

	gotC, err := tRepos.Entities.GetByRef(ctx, grp.ID, "c-ref")
	require.NoError(t, err)
	require.NotNil(t, gotC.Parent)
	assert.Equal(t, eItem.ID, gotC.Parent.ID)
	require.NotNil(t, gotC.Location)
	assert.Equal(t, locB.ID, gotC.Location.ID)
	assert.Nil(t, gotC.LocationID, "C should inherit B through E -> P -> Q without an explicit override")
}

func TestCSVImportLongParentChainMemoized(t *testing.T) {
	ctx := context.Background()

	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-long-chain-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	// Build a leaf-first chain of 64 items sharing the same location.
	const n = 64
	lines := make([]string, 0, n+2)
	lines = append(lines, "HB.import_ref,HB.parent_import_ref,HB.location,HB.name")
	for i := n - 1; i >= 1; i-- {
		lines = append(lines, "item-"+strconv.Itoa(i)+",item-"+strconv.Itoa(i-1)+",Bin B,Item "+strconv.Itoa(i))
	}
	lines = append(lines, "item-0,,Bin B,Item 0", "")

	imported, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(strings.Join(lines, "\n")))
	require.NoError(t, err)
	require.Equal(t, n, imported)

	leaf, err := tRepos.Entities.GetByRef(ctx, grp.ID, "item-"+strconv.Itoa(n-1))
	require.NoError(t, err)
	require.NotNil(t, leaf.Parent)
	assert.Equal(t, "Item "+strconv.Itoa(n-2), leaf.Parent.Name)
	require.NotNil(t, leaf.Location)
	assert.Equal(t, "Bin B", leaf.Location.Name)
	assert.Nil(t, leaf.LocationID)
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

func TestCSVImportParentLoops(t *testing.T) {
	ctx := context.Background()

	dst, err := tRepos.Groups.GroupCreate(ctx, "csv-parent-loop-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	importRows := func(rows ...string) error {
		lines := append([]string{"HB.import_ref,HB.parent_import_ref,HB.location,HB.name"}, rows...)
		_, err := tSvc.Entities.CsvImport(ctx, dst.ID, strings.NewReader(strings.Join(append(lines, ""), "\n")))
		return err
	}
	box, bag := "box,,"+defaultLocationGarage+",Box", "bag,box,"+defaultLocationGarage+",Bag"
	require.NoError(t, importRows(box, bag))

	// Re-importing with the nesting reversed is a valid move, not a loop.
	require.NoError(t, importRows("box,bag,"+defaultLocationGarage+",Box", "bag,,"+defaultLocationGarage+",Bag"))
	got, err := tRepos.Entities.GetByRef(ctx, dst.ID, "box")
	require.NoError(t, err)
	require.NotNil(t, got.Parent)
	assert.Equal(t, "Bag", got.Parent.Name)

	err = importRows("box,bag,"+defaultLocationGarage+",Box", bag)
	require.ErrorContains(t, err, `"bag"`)
	assert.ErrorContains(t, err, "inside itself")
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
