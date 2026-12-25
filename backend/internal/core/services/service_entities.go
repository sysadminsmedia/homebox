package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func entityServiceTracer() trace.Tracer {
	return otel.Tracer("service")
}

func recordServiceSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

var (
	ErrNotFound     = errors.New("not found")
	ErrFileNotFound = errors.New("file not found")
)

type EntityService struct {
	repo *repo.AllRepos

	filepath string

	autoIncrementAssetID bool
}

func (svc *EntityService) Create(ctx Context, entity repo.EntityCreate) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.Create",
		trace.WithAttributes(
			attribute.String("group.id", ctx.GID.String()),
			attribute.String("entity.name", entity.Name),
			attribute.Bool("svc.auto_increment_asset_id", svc.autoIncrementAssetID),
		))
	defer span.End()
	ctx.Context = spanCtx

	if err := svc.assignAssetID(ctx, &entity); err != nil {
		recordServiceSpanError(span, err)
		return repo.EntityOut{}, err
	}
	span.SetAttributes(attribute.Int64("entity.asset_id", int64(entity.AssetID)))

	out, err := svc.repo.Entities.Create(ctx, ctx.GID, entity)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.String("entity.id", out.ID.String()))
	return out, nil
}

// CreateContainer creates a location, giving it an asset ID the way Create does.
func (svc *EntityService) CreateContainer(ctx Context, entity repo.EntityCreate) (repo.EntityOut, error) {
	if err := svc.assignAssetID(ctx, &entity); err != nil {
		return repo.EntityOut{}, err
	}
	return svc.repo.Entities.CreateContainer(ctx, ctx.GID, entity)
}

// assignAssetID gives entity the group's next asset ID when auto-increment is on.
func (svc *EntityService) assignAssetID(ctx Context, entity *repo.EntityCreate) error {
	if !svc.autoIncrementAssetID {
		return nil
	}
	highest, err := svc.repo.Entities.GetHighestAssetID(ctx, ctx.GID)
	if err != nil {
		return err
	}
	entity.AssetID = highest + 1
	return nil
}

func (svc *EntityService) Duplicate(ctx Context, gid, id uuid.UUID, options repo.DuplicateOptions) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.Duplicate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.source_id", id.String()),
			attribute.Bool("options.copy_maintenance", options.CopyMaintenance),
			attribute.Bool("options.copy_attachments", options.CopyAttachments),
			attribute.Bool("options.copy_custom_fields", options.CopyCustomFields),
		))
	defer span.End()
	ctx.Context = spanCtx

	out, err := svc.repo.Entities.Duplicate(ctx, gid, id, options)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.String("entity.id", out.ID.String()))
	return out, nil
}

func (svc *EntityService) EnsureAssetID(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.EnsureAssetID",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	items, err := svc.repo.Entities.GetAllZeroAssetID(ctx, gid)
	if err != nil {
		recordServiceSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("entities.zero_asset_id.count", len(items)))

	highest, err := svc.repo.Entities.GetHighestAssetID(ctx, gid)
	if err != nil {
		recordServiceSpanError(span, err)
		return 0, err
	}

	_, updateSpan := entityServiceTracer().Start(ctx, "service.EntityService.EnsureAssetID.update",
		trace.WithAttributes(attribute.Int("entities.count", len(items))))
	defer updateSpan.End()

	finished := 0
	for _, item := range items {
		highest++

		err = svc.repo.Entities.SetAssetID(ctx, gid, item.ID, highest)
		if err != nil {
			recordServiceSpanError(updateSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		finished++
	}

	updateSpan.SetAttributes(attribute.Int("entities.updated.count", finished))
	span.SetAttributes(attribute.Int("entities.updated.count", finished))
	return finished, nil
}

func (svc *EntityService) EnsureImportRef(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.EnsureImportRef",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	ids, err := svc.repo.Entities.GetAllZeroImportRef(ctx, gid)
	if err != nil {
		recordServiceSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("entities.zero_import_ref.count", len(ids)))

	_, patchSpan := entityServiceTracer().Start(ctx, "service.EntityService.EnsureImportRef.patch",
		trace.WithAttributes(attribute.Int("entities.count", len(ids))))
	defer patchSpan.End()

	finished := 0
	for _, entityID := range ids {
		ref := uuid.New().String()[0:8]
		err = svc.repo.Entities.Patch(ctx, gid, entityID, repo.EntityPatch{ImportRef: &ref})
		if err != nil {
			recordServiceSpanError(patchSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		finished++
	}

	patchSpan.SetAttributes(attribute.Int("entities.patched.count", finished))
	span.SetAttributes(attribute.Int("entities.patched.count", finished))
	return finished, nil
}

func serializeLocation[T ~[]string](location T) string {
	return strings.Join(location, "/")
}

// CsvImport imports entities from a CSV file using the standard defined format.
//
// CsvImport applies the following rules/operations
//
//  1. If the entity does not exist, it is created.
//  2. If the entity has an ImportRef and it exists it is skipped
//  3. Locations and Tags are created if they do not exist.
func (svc *EntityService) CsvImport(ctx context.Context, gid uuid.UUID, data io.Reader) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	_, readSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.readCsv")
	sheet := reporting.IOSheet{}

	err := sheet.Read(data)
	if err != nil {
		recordServiceSpanError(readSpan, err)
		readSpan.End()
		recordServiceSpanError(span, err)
		return 0, err
	}
	readSpan.SetAttributes(attribute.Int("rows.count", len(sheet.Rows)))
	readSpan.End()
	span.SetAttributes(attribute.Int("rows.count", len(sheet.Rows)))

	// ========================================
	// Tags

	var tagMap map[string]uuid.UUID
	{
		tagsCtx, tagsSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.loadTags")
		tags, err := svc.repo.Tags.GetAll(tagsCtx, gid)
		if err != nil {
			recordServiceSpanError(tagsSpan, err)
			tagsSpan.End()
			recordServiceSpanError(span, err)
			return 0, err
		}

		tagMap = lo.SliceToMap(tags, func(tag repo.TagSummary) (string, uuid.UUID) {
			return tag.Name, tag.ID
		})
		tagsSpan.SetAttributes(attribute.Int("tags.count", len(tags)))
		tagsSpan.End()
	}

	// ========================================
	// Locations

	locationMap := make(map[string]uuid.UUID)
	{
		locsCtx, locsSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.loadLocations")
		locations, err := svc.repo.Entities.Tree(locsCtx, gid, repo.TreeQuery{WithItems: false})
		if err != nil {
			recordServiceSpanError(locsSpan, err)
			locsSpan.End()
			recordServiceSpanError(span, err)
			return 0, err
		}

		// Traverse the tree and build a map of location full paths to IDs
		// where the full path is the location name joined by slashes.
		var traverse func(location *repo.TreeItem, path []string)
		traverse = func(location *repo.TreeItem, path []string) {
			path = append(path, location.Name)

			locationMap[serializeLocation(path)] = location.ID

			for _, child := range location.Children {
				traverse(child, path)
			}
		}

		for _, location := range locations {
			traverse(&location, []string{})
		}
		locsSpan.SetAttributes(
			attribute.Int("locations.tree.count", len(locations)),
			attribute.Int("locations.flat.count", len(locationMap)),
		)
		locsSpan.End()
	}

	// ========================================
	// Import entities

	// Asset ID Pre-Check
	highestAID := repo.AssetID(-1)
	if svc.autoIncrementAssetID {
		highestAID, err = svc.repo.Entities.GetHighestAssetID(ctx, gid)
		if err != nil {
			recordServiceSpanError(span, err)
			return 0, err
		}
	}

	importCtx, importSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.importRows",
		trace.WithAttributes(attribute.Int("rows.count", len(sheet.Rows))))
	defer importSpan.End()

	finished := 0
	rowLocationIDs := make(map[string]uuid.UUID, len(sheet.Rows))

	for i := range sheet.Rows {
		row := sheet.Rows[i]

		rowCtx, rowSpan := entityServiceTracer().Start(importCtx, "service.EntityService.CsvImport.row",
			trace.WithAttributes(
				attribute.Int("row.index", i),
				attribute.String("row.name", row.Name),
				attribute.String("row.import_ref", row.ImportRef),
				attribute.Int("row.tags.count", len(row.TagStr)),
				attribute.Int("row.location.depth", len(row.Location)),
			))
		ctx := rowCtx

		createRequired := true

		if row.ImportRef != "" {
			exists, err := svc.repo.Entities.CheckRef(ctx, gid, row.ImportRef)
			if err != nil {
				wrapped := fmt.Errorf("error checking for existing entity with ref %q: %w", row.ImportRef, err)
				recordServiceSpanError(rowSpan, wrapped)
				rowSpan.End()
				recordServiceSpanError(importSpan, wrapped)
				recordServiceSpanError(span, wrapped)
				return 0, wrapped
			}

			if exists {
				createRequired = false
			}
		}
		rowSpan.SetAttributes(attribute.Bool("row.create_required", createRequired))

		// ========================================
		// Pre-Create tags as necessary
		tagIds := make([]uuid.UUID, len(row.TagStr))

		if len(row.TagStr) > 0 {
			tagsCtx, tagsSpan := entityServiceTracer().Start(rowCtx, "service.EntityService.CsvImport.row.tags",
				trace.WithAttributes(attribute.Int("tags.count", len(row.TagStr))))
			tagsCreated := 0
			for j := range row.TagStr {
				tag := row.TagStr[j]

				id, ok := tagMap[tag]
				if !ok {
					newTag, err := svc.repo.Tags.Create(tagsCtx, gid, repo.TagCreate{Name: tag})
					if err != nil {
						recordServiceSpanError(tagsSpan, err)
						tagsSpan.End()
						recordServiceSpanError(rowSpan, err)
						rowSpan.End()
						recordServiceSpanError(importSpan, err)
						recordServiceSpanError(span, err)
						return 0, err
					}
					id = newTag.ID
					tagsCreated++
				}

				tagIds[j] = id
				tagMap[tag] = id
			}
			tagsSpan.SetAttributes(attribute.Int("tags.created.count", tagsCreated))
			tagsSpan.End()
		}

		// ========================================
		// Pre-Create Locations as necessary
		locationID, err := svc.csvImportRowLocation(rowCtx, gid, row, locationMap)
		if err != nil {
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		if row.ImportRef != "" && locationID != uuid.Nil {
			rowLocationIDs[row.ImportRef] = locationID
		}

		// Auto-incrementing an asset ID is only appropriate when a brand new
		// entity is being created. Re-importing a row whose import ref already
		// exists must not consume a new asset ID, otherwise repeated imports of
		// the same file keep bumping the item's asset ID (#1100).
		var effAID repo.AssetID
		if svc.autoIncrementAssetID && row.AssetID.Nil() && createRequired {
			effAID = highestAID + 1
			highestAID++
		} else {
			effAID = row.AssetID
		}

		// ========================================
		// Create Entity
		var entity repo.EntityOut
		switch {
		case createRequired:
			newEntity := repo.EntityCreate{
				ImportRef:   row.ImportRef,
				Name:        row.Name,
				Description: row.Description,
				AssetID:     effAID,
				ParentID:    locationID,
				TagIDs:      tagIds,
			}

			entity, err = svc.repo.Entities.Create(ctx, gid, newEntity)
			if err != nil {
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		default:
			entity, err = svc.repo.Entities.GetByRef(ctx, gid, row.ImportRef)
			if err != nil {
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		}

		if entity.ID == uuid.Nil {
			wrapped := fmt.Errorf("entity ID is nil for entity with import ref %q", row.ImportRef)
			recordServiceSpanError(rowSpan, wrapped)
			rowSpan.End()
			recordServiceSpanError(importSpan, wrapped)
			recordServiceSpanError(span, wrapped)
			return 0, wrapped
		}
		rowSpan.SetAttributes(attribute.String("entity.id", entity.ID.String()))

		// When updating an existing entity that was matched by import ref and the
		// CSV row does not carry its own asset ID, keep the entity's current asset
		// ID rather than overwriting it with a zero/reassigned value (#1100).
		if !createRequired && row.AssetID.Nil() {
			effAID = entity.AssetID
		}

		fields := lo.Map(row.Fields, func(f reporting.ExportItemFields, _ int) repo.EntityFieldData {
			return repo.EntityFieldData{
				Name:      f.Name,
				Type:      "text",
				TextValue: f.Value,
			}
		})

		updateEntity := repo.EntityUpdate{
			ID:       entity.ID,
			TagIDs:   tagIds,
			ParentID: locationID,

			Name:        row.Name,
			Description: row.Description,
			AssetID:     effAID,
			Insured:     row.Insured,
			Quantity:    row.Quantity,
			Archived:    row.Archived,

			PurchasePrice: row.PurchasePrice,
			PurchaseFrom:  row.PurchaseFrom,
			PurchaseDate:  row.PurchaseDate,

			EstimatedMarketValue:              row.EstimatedMarketValue,
			EstimatedMarketValueDate:          row.EstimatedMarketValueDate,
			EstimatedMarketValueJustification: row.EstimatedMarketValueJustification,

			Manufacturer: row.Manufacturer,
			ModelNumber:  row.ModelNumber,
			SerialNumber: row.SerialNumber,

			LifetimeWarranty: row.LifetimeWarranty,
			WarrantyExpires:  row.WarrantyExpires,
			WarrantyDetails:  row.WarrantyDetails,

			SoldTo:    row.SoldTo,
			SoldDate:  row.SoldDate,
			SoldPrice: row.SoldPrice,
			SoldNotes: row.SoldNotes,

			Notes:  row.Notes,
			Fields: fields,
		}

		_, err = svc.repo.Entities.UpdateByGroup(ctx, gid, updateEntity)
		if err != nil {
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		finished++
		rowSpan.End()
	}

	if err := svc.patchCSVParentRefs(ctx, gid, sheet.Rows, rowLocationIDs); err != nil {
		recordServiceSpanError(importSpan, err)
		recordServiceSpanError(span, err)
		return 0, err
	}

	importSpan.SetAttributes(attribute.Int("rows.imported.count", finished))
	span.SetAttributes(attribute.Int("rows.imported.count", finished))
	return finished, nil
}

// csvImportRowLocation resolves the leaf location for a CSV import row, creating
// any missing locations in the row's location path as it goes. locationMap acts
// as a cache of already-known location paths and is updated in place with any
// locations that are created. It returns the ID of the row's leaf location.
func (svc *EntityService) csvImportRowLocation(ctx context.Context, gid uuid.UUID, row reporting.ExportCSVRow, locationMap map[string]uuid.UUID) (uuid.UUID, error) {
	path := serializeLocation(row.Location)

	locationID, ok := locationMap[path]
	if ok {
		return locationID, nil
	}

	locsCtx, locsSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.row.locations",
		trace.WithAttributes(attribute.Int("location.depth", len(row.Location))))
	defer locsSpan.End()

	locsCreated := 0
	paths := []string{}
	for i, pathElement := range row.Location {
		paths = append(paths, pathElement)
		subPath := serializeLocation(paths)

		locationID, ok = locationMap[subPath]
		if !ok {
			parentID := uuid.Nil

			if i > 0 {
				parentPath := serializeLocation(row.Location[:i])
				parentID = locationMap[parentPath]
			}

			newLocation, err := svc.repo.Entities.CreateContainer(locsCtx, gid, repo.EntityCreate{
				ParentID: parentID,
				Name:     pathElement,
			})
			if err != nil {
				recordServiceSpanError(locsSpan, err)
				return uuid.Nil, err
			}
			locationID = newLocation.ID
			locsCreated++
		}

		locationMap[subPath] = locationID
	}
	locsSpan.SetAttributes(attribute.Int("locations.created.count", locsCreated))

	locationID, ok = locationMap[path]
	if !ok {
		return uuid.Nil, errors.New("failed to create location")
	}

	return locationID, nil
}

type inheritedLocResult struct {
	locID    uuid.UUID
	hasCycle bool
}

func (svc *EntityService) patchCSVParentRefs(
	ctx context.Context,
	gid uuid.UUID,
	rows []reporting.ExportCSVRow,
	rowLocationIDs map[string]uuid.UUID,
) error {
	rowByRef := make(map[string]reporting.ExportCSVRow, len(rows))
	needsPatch := false
	for _, row := range rows {
		if row.ImportRef != "" {
			rowByRef[row.ImportRef] = row
			if row.ParentImportRef != "" {
				needsPatch = true
			}
		}
	}
	if !needsPatch {
		return nil
	}

	// Load the group's raw parent/type graph in a single query. GetAll eager-
	// loads Parent and EntityType without calling resolveEntityLocation per row,
	// avoiding O(N * depth) ancestor queries when walking omitted intermediates.
	allEntities, err := svc.repo.Entities.GetAll(ctx, gid)
	if err != nil {
		return err
	}
	entityByRef := make(map[string]repo.EntityOut, len(allEntities))
	entityByID := make(map[uuid.UUID]repo.EntityOut, len(allEntities))
	for _, ent := range allEntities {
		entityByID[ent.ID] = ent
		if ent.ImportRef != "" {
			entityByRef[ent.ImportRef] = ent
		}
	}
	memo := make(map[uuid.UUID]inheritedLocResult, len(rows))
	getByRef := func(ref string) (repo.EntityOut, error) {
		ent, ok := entityByRef[ref]
		if !ok {
			return repo.EntityOut{}, ErrNotFound
		}
		return ent, nil
	}
	getByID := func(id uuid.UUID) (repo.EntityOut, error) {
		ent, ok := entityByID[id]
		if !ok {
			return repo.EntityOut{}, ErrNotFound
		}
		return ent, nil
	}

	for i := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := rows[i]
		if row.ImportRef == "" || row.ParentImportRef == "" {
			continue
		}

		child, err := getByRef(row.ImportRef)
		if err != nil {
			return fmt.Errorf("error resolving child entity with ref %q: %w", row.ImportRef, err)
		}

		parent, err := getByRef(row.ParentImportRef)
		if err != nil {
			return fmt.Errorf("error resolving parent entity with ref %q: %w", row.ParentImportRef, err)
		}

		if child.ID == parent.ID {
			return fmt.Errorf("invalid parent relationship: entity %q cannot be its own parent", row.ImportRef)
		}

		patch := repo.EntityPatch{ParentID: parent.ID}
		parentIsLocation := parent.EntityType != nil && parent.EntityType.IsLocation
		if childLocID := rowLocationIDs[row.ImportRef]; childLocID != uuid.Nil && !parentIsLocation {
			res, err := svc.resolveCSVInheritedLocation(ctx, row, child.ID, rowByRef, rowLocationIDs, getByRef, getByID, memo)
			if err != nil {
				return err
			}
			if !res.hasCycle && childLocID != res.locID {
				patch.LocationID = childLocID
			}
		}

		if err := svc.repo.Entities.Patch(ctx, gid, child.ID, patch); err != nil {
			return fmt.Errorf("error setting the parent of entity with ref %q: %w", row.ImportRef, err)
		}
	}

	return nil
}

// resolveCSVInheritedLocation finds the nearest location ancestor that row
// would inherit from its CSV parent chain, ignoring intermediate item location
// overrides. It consults rowByRef whenever the walk reaches an ancestor present
// in the CSV (even after crossing omitted persisted entities) and memoizes
// results per entity ID so long acyclic chains run in O(N) total work.
func (svc *EntityService) resolveCSVInheritedLocation(
	ctx context.Context,
	row reporting.ExportCSVRow,
	childID uuid.UUID,
	rowByRef map[string]reporting.ExportCSVRow,
	rowLocationIDs map[string]uuid.UUID,
	getByRef func(ref string) (repo.EntityOut, error),
	getByID func(id uuid.UUID) (repo.EntityOut, error),
	memo map[uuid.UUID]inheritedLocResult,
) (inheritedLocResult, error) {
	seenRefs := map[string]bool{row.ImportRef: true}
	seenIDs := map[uuid.UUID]bool{childID: true}
	var path []uuid.UUID
	cachePath := func(res inheritedLocResult) inheritedLocResult {
		for _, id := range path {
			memo[id] = res
		}
		return res
	}

	curRef := row.ParentImportRef
	var curEnt *repo.EntityOut

	for {
		if err := ctx.Err(); err != nil {
			return inheritedLocResult{}, err
		}
		var ent repo.EntityOut
		var ref string
		switch {
		case curRef != "":
			if seenRefs[curRef] {
				return cachePath(inheritedLocResult{hasCycle: true}), nil
			}
			seenRefs[curRef] = true
			var err error
			ent, err = getByRef(curRef)
			if err != nil {
				if ctx.Err() != nil {
					return inheritedLocResult{}, ctx.Err()
				}
				return inheritedLocResult{}, nil
			}
			ref = curRef
		case curEnt != nil:
			if curEnt.Parent == nil {
				return cachePath(inheritedLocResult{}), nil
			}
			next, err := getByID(curEnt.Parent.ID)
			if err != nil {
				if ctx.Err() != nil {
					return inheritedLocResult{}, ctx.Err()
				}
				return inheritedLocResult{}, nil
			}
			ent = next
			ref = ent.ImportRef
			if ref != "" {
				if seenRefs[ref] {
					return cachePath(inheritedLocResult{hasCycle: true}), nil
				}
				seenRefs[ref] = true
			}
		default:
			return cachePath(inheritedLocResult{}), nil
		}

		if cached, ok := memo[ent.ID]; ok {
			return cachePath(cached), nil
		}
		if seenIDs[ent.ID] {
			return cachePath(inheritedLocResult{hasCycle: true}), nil
		}
		seenIDs[ent.ID] = true
		path = append(path, ent.ID)

		if ent.EntityType != nil && ent.EntityType.IsLocation {
			return cachePath(inheritedLocResult{locID: ent.ID}), nil
		}
		if ref != "" {
			if pr, ok := rowByRef[ref]; ok {
				if pr.ParentImportRef != "" {
					curRef = pr.ParentImportRef
					curEnt = nil
					continue
				}
				return cachePath(inheritedLocResult{locID: rowLocationIDs[ref]}), nil
			}
		}

		curRef = ""
		curEnt = &ent
	}
}

func (svc *EntityService) ExportCSV(ctx context.Context, gid uuid.UUID, hbURL string) ([][]string, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	loadCtx, loadSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.load")
	items, err := svc.repo.Entities.GetAll(loadCtx, gid)
	if err != nil {
		recordServiceSpanError(loadSpan, err)
		loadSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(items)))
	loadSpan.End()
	span.SetAttributes(attribute.Int("entities.count", len(items)))

	readCtx, readSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.readItems")
	sheet := reporting.IOSheet{}
	err = sheet.ReadItems(readCtx, items, gid, svc.repo, hbURL)
	if err != nil {
		recordServiceSpanError(readSpan, err)
		readSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	readSpan.End()

	_, csvSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.encode")
	defer csvSpan.End()
	rows, err := sheet.CSV()
	if err != nil {
		recordServiceSpanError(csvSpan, err)
		recordServiceSpanError(span, err)
		return nil, err
	}
	csvSpan.SetAttributes(attribute.Int("rows.count", len(rows)))
	return rows, nil
}

func (svc *EntityService) ExportBillOfMaterialsCSV(ctx context.Context, gid uuid.UUID) ([]byte, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	loadCtx, loadSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV.load")
	items, err := svc.repo.Entities.GetAll(loadCtx, gid)
	if err != nil {
		recordServiceSpanError(loadSpan, err)
		loadSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(items)))
	loadSpan.End()
	span.SetAttributes(attribute.Int("entities.count", len(items)))

	_, encodeSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV.encode")
	defer encodeSpan.End()
	out, err := reporting.BillOfMaterialsCSV(items)
	if err != nil {
		recordServiceSpanError(encodeSpan, err)
		recordServiceSpanError(span, err)
		return nil, err
	}
	encodeSpan.SetAttributes(attribute.Int("bytes.size", len(out)))
	return out, nil
}
