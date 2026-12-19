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
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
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

	if svc.autoIncrementAssetID {
		highest, err := svc.repo.Entities.GetHighestAssetID(ctx, ctx.GID)
		if err != nil {
			recordServiceSpanError(span, err)
			return repo.EntityOut{}, err
		}

		entity.AssetID = highest + 1
		span.SetAttributes(attribute.Int64("entity.asset_id", int64(entity.AssetID)))
	}

	out, err := svc.repo.Entities.Create(ctx, ctx.GID, entity)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.String("entity.id", out.ID.String()))
	return out, nil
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

// checkCSVExternalCodes rejects a sheet, before anything is written, when it
// assigns the same external code to more than one row, or a code that already
// belongs to an entity the row does not update (matched by import ref).
// Without this the import would stop half-way with a conflict.
func (svc *EntityService) checkCSVExternalCodes(ctx Context, rows []reporting.ExportCSVRow) error {
	seen := make(map[string]int, len(rows))
	codes := make([]string, 0, len(rows))
	for i, row := range rows {
		code := repo.NormalizeExternalCode(row.ExternalCode)
		if code == "" {
			continue
		}
		// Check everything the repository would reject before any row is
		// written: a failure mid-import would leave the rows created so far.
		if len(code) > repo.ExternalCodeMaxLen {
			return externalCodeRowError(fmt.Sprintf("external code in data row %d is too long (at most %d bytes)", i+1, repo.ExternalCodeMaxLen))
		}
		if repo.LooksLikeHomeboxLink(code) {
			return externalCodeRowError(fmt.Sprintf("the external code in data row %d is a Homebox link and cannot be used as an external code", i+1))
		}
		if first, dup := seen[code]; dup {
			return externalCodeRowError(fmt.Sprintf("data rows %d and %d have the same external code", first+1, i+1))
		}
		seen[code] = i
		codes = append(codes, code)
	}

	// One query for all codes instead of one per row.
	owners, err := svc.repo.Entities.ExternalCodeOwners(ctx, ctx.GID, codes)
	if err != nil {
		return err
	}
	for i, row := range rows {
		code := repo.NormalizeExternalCode(row.ExternalCode)
		owner, taken := owners[code]
		if code == "" || !taken {
			continue
		}
		if row.ImportRef != "" && owner.ImportRef == row.ImportRef {
			continue // the row updates the entity that already has this code
		}
		// Name the owner: after an interrupted import it is often a row of the
		// same sheet that was already imported (without an import ref).
		return externalCodeRowError(fmt.Sprintf("the external code in data row %d is already assigned to %q", i+1, owner.Name))
	}
	return nil
}

func externalCodeRowError(msg string) error {
	return validate.NewFieldErrors(validate.NewFieldError(reporting.ExternalCodeColumn, msg))
}

// csvRowStage says how far the failing row of a CSV import got, so the error
// states what it may have left behind.
type csvRowStage int

const (
	// csvRowUntouched: nothing was written for the row.
	csvRowUntouched csvRowStage = iota
	// csvRowPrepared: tags or locations for the row may have been created.
	csvRowPrepared
	// csvRowCreating: the item may also have been created (creating it
	// commits before it is read back).
	csvRowCreating
	// csvRowUpdating: the item exists (new or matched by import ref) and may
	// have been partly updated.
	csvRowUpdating
)

// csvRowFailure explains an error while importing a row. The import isn't
// atomic: the rows before the failing one were imported, and the failing row
// may have been partly written, depending on its stage. An external code
// conflict (another user took the code after the preflight, which can't
// reserve codes) is the client's to resolve, so it becomes a field error
// (422); other errors keep their status. External codes are left out of the
// messages, since errors are logged and traced; the row number identifies
// the code.
//
// Links to parent items (HB.parent_import_ref) are set after all rows, so when
// the sheet has any, the imported rows are reported as not linked yet.
func csvRowFailure(err error, index int, row reporting.ExportCSVRow, imported int, stage csvRowStage, parentLinks bool) error {
	n := index + 1
	conflict := repo.IsExternalCodeConflict(err)
	if conflict && stage == csvRowCreating {
		// A code conflict fails the insert itself, so the item wasn't
		// created; other errors can come after the commit (reading the item
		// back).
		stage = csvRowPrepared
	}
	var state string
	switch stage {
	case csvRowUntouched:
		state = fmt.Sprintf("data row %d was not imported", n)
	case csvRowPrepared:
		state = fmt.Sprintf("data row %d was not imported, but tags or locations for it may have been created", n)
	case csvRowCreating:
		state = fmt.Sprintf("data row %d may have been partly imported: its tags, locations and item may have been created", n)
	default:
		state = fmt.Sprintf("data row %d may have been partly imported: its tags or locations may have been created and its item may have been created or partly updated", n)
	}
	if imported > 0 {
		links := ""
		if parentLinks {
			links = " (without their links to parent items)"
		}
		state = fmt.Sprintf("data rows 1-%d were imported%s; %s", imported, links, state)
	}
	state += "; the rows after it were not imported"
	if conflict {
		return externalCodeRowError(fmt.Sprintf(
			"the external code in data row %d (%q) was assigned to another entity during the import; %s", n, row.Name, state))
	}
	return fmt.Errorf("import stopped at data row %d (%s): %w", n, state, err)
}

// csvRowExternalCode returns the code to write for a row: nil (keep the
// current code) when the sheet has no external code column.
// An empty cell also keeps the code of an existing location matched by
// import ref: the CSV export leaves location codes out, so re-importing it
// must not remove them.
func csvRowExternalCode(hasColumn bool, row reporting.ExportCSVRow, existing repo.EntityOut) *string {
	if !hasColumn {
		return nil
	}
	// Empty after the same normalization the repository applies, so a cell
	// with only spaces counts as empty too.
	code := repo.NormalizeExternalCode(row.ExternalCode)
	if code == "" && existing.EntityType != nil && existing.EntityType.IsLocation {
		return nil
	}
	return &code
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

	// Without the column, existing codes are left alone; with it, the sheet is
	// authoritative (an empty cell removes the code).
	importExternalCodes := sheet.HasExternalCodeColumn()
	if err := svc.checkCSVExternalCodes(Context{Context: ctx, GID: gid}, sheet.Rows); err != nil {
		recordServiceSpanError(span, err)
		return 0, err
	}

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
	parentLinks := lo.SomeBy(sheet.Rows, func(r reporting.ExportCSVRow) bool { return r.ParentImportRef != "" })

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
				wrapped := csvRowFailure(fmt.Errorf("error checking for existing entity with ref %q: %w", row.ImportRef, err), i, row, finished, csvRowUntouched, parentLinks)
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
						err = csvRowFailure(err, i, row, finished, csvRowPrepared, parentLinks)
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
			err = csvRowFailure(err, i, row, finished, csvRowPrepared, parentLinks)
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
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
			// Create the entity with its code in one write, so a code taken in
			// the meantime fails the row before it exists (no entity is left
			// behind without the code the sheet asked for).
			if code := csvRowExternalCode(importExternalCodes, row, repo.EntityOut{}); code != nil {
				newEntity.ExternalCode = *code
			}

			entity, err = svc.repo.Entities.Create(ctx, gid, newEntity)
			if err != nil {
				err = csvRowFailure(err, i, row, finished, csvRowCreating, parentLinks)
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		default:
			entity, err = svc.repo.Entities.GetByRef(ctx, gid, row.ImportRef)
			if err != nil {
				err = csvRowFailure(err, i, row, finished, csvRowPrepared, parentLinks)
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		}

		if entity.ID == uuid.Nil {
			wrapped := csvRowFailure(fmt.Errorf("entity ID is nil for entity with import ref %q", row.ImportRef), i, row, finished, csvRowCreating, parentLinks)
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

		updateEntity.ExternalCode = csvRowExternalCode(importExternalCodes, row, entity)

		_, err = svc.repo.Entities.UpdateByGroup(ctx, gid, updateEntity)
		if err != nil {
			err = csvRowFailure(err, i, row, finished, csvRowUpdating, parentLinks)
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		finished++
		rowSpan.End()
	}

	if err := svc.patchCSVParentRefs(ctx, gid, sheet.Rows); err != nil {
		err = fmt.Errorf("all %d data rows were imported, but linking them to their parent items failed: %w", finished, err)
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

func (svc *EntityService) patchCSVParentRefs(ctx context.Context, gid uuid.UUID, rows []reporting.ExportCSVRow) error {
	for i := range rows {
		row := rows[i]
		if row.ImportRef == "" || row.ParentImportRef == "" {
			continue
		}

		child, err := svc.repo.Entities.GetByRef(ctx, gid, row.ImportRef)
		if err != nil {
			return fmt.Errorf("error resolving child entity with ref %q: %w", row.ImportRef, err)
		}

		parent, err := svc.repo.Entities.GetByRef(ctx, gid, row.ParentImportRef)
		if err != nil {
			return fmt.Errorf("error resolving parent entity with ref %q: %w", row.ParentImportRef, err)
		}

		if child.ID == parent.ID {
			return fmt.Errorf("invalid parent relationship: entity %q cannot be its own parent", row.ImportRef)
		}

		if err := svc.repo.Entities.Patch(ctx, gid, child.ID, repo.EntityPatch{ParentID: parent.ID}); err != nil {
			return err
		}
	}

	return nil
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
