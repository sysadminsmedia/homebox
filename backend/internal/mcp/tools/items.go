package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func itemTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "items_list",
			Description: "List or search items in the current group. Returns items only; set isLocation=true to list locations instead.",
			Write:       false,
			UI:          &ToolUIMeta{ResourceURI: "ui://homebox/inventory-explorer.html"},
			InputSchema: schemaObj(map[string]any{
				"q":                propStr("Search query text; prefix asset ID with # for exact lookup"),
				keyIsLocation:      propBool("List locations (true) instead of items. Defaults to items only."),
				"parentIds":        propStrArray("Filter by parent location UUIDs", 0),
				keyTagIDs:          propStrArray("Filter by tag UUIDs", 0),
				"entityTypeIds":    propStrArray("Filter by entity type UUIDs", 0),
				"matchAllTags":     propBool("Require all specified tags (AND)"),
				"negateTags":       propBool("Exclude specified tags"),
				"onlyWithoutPhoto": propBool("Only entities without a photo"),
				"onlyWithPhoto":    propBool("Only entities with a photo"),
				keyIncludeArchived: propBool("Include archived entities"),
				"sortBy":           propStr("Sort field"),
				"orderBy":          propStr("Order field"),
				"orderDirection":   propStr("asc or desc"),
				"page":             propInt("Page number (1-based)", intPtr(1), nil),
				"pageSize":         propInt("Items per page (default 50, max 200)", intPtr(1), intPtr(200)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				q := repo.EntityQuery{
					IsLocation: getBoolPtr(args, keyIsLocation),
					Page:       1,
					PageSize:   50,
				}
				if s, ok := getString(args, "q"); ok {
					q.Search = s
					if strings.HasPrefix(s, "#") {
						if aid, valid := repo.ParseAssetID(strings.TrimPrefix(s, "#")); valid && !aid.Nil() {
							q.Search = ""
							q.AssetID = aid
						}
					}
				}
				if s, ok := getString(args, "sortBy"); ok {
					q.SortBy = s
				}
				if s, ok := getString(args, "orderBy"); ok {
					q.OrderBy = s
				}
				if s, ok := getString(args, "orderDirection"); ok {
					q.OrderDirection = s
				}
				if b, ok := getBool(args, "matchAllTags"); ok {
					q.MatchAllTags = b
				}
				if b, ok := getBool(args, "negateTags"); ok {
					q.NegateTags = b
				}
				if b, ok := getBool(args, "onlyWithoutPhoto"); ok {
					q.OnlyWithoutPhoto = b
				}
				if b, ok := getBool(args, "onlyWithPhoto"); ok {
					q.OnlyWithPhoto = b
				}
				if b, ok := getBool(args, keyIncludeArchived); ok {
					q.IncludeArchived = b
				}
				if p, ok := getInt(args, "page"); ok && p > 0 {
					q.Page = p
				}
				if ps, ok := getInt(args, "pageSize"); ok && ps > 0 {
					if ps > 200 {
						ps = 200
					}
					q.PageSize = ps
				}
				if ids, err := parseUUIDSlice(args, "parentIds"); err != nil {
					return nil, err
				} else {
					q.ParentIDs = ids
				}
				if ids, err := parseUUIDSlice(args, keyTagIDs); err != nil {
					return nil, err
				} else {
					q.TagIDs = ids
				}
				if ids, err := parseUUIDSlice(args, "entityTypeIds"); err != nil {
					return nil, err
				} else {
					q.EntityTypeIDs = ids
				}
				return env.Repos.Entities.QueryByGroup(ctx, sc.GID, q)
			},
		},
		{
			Name:        "items_get",
			Description: "Get full details of a single item or location by UUID.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "items_get_path",
			Description: "Get the logical parent containment path for an item or location (follows parent edges). Set pathType='location' to get the physical location path instead (follows the item's explicit location override or nearest location ancestor).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID("Entity UUID"),
				"pathType": propEnum("Which hierarchy to walk: 'parent' (default, logical containment path) or 'location' (physical location path through explicit location override or nearest location ancestor)", "parent", "location"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				pathType, _ := getString(args, "pathType")
				if pathType == "" || pathType == "parent" {
					return env.Repos.Entities.PathForEntity(ctx, sc.GID, id)
				}
				if pathType != "location" {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("invalid pathType %q: must be 'parent' or 'location'", pathType))
				}
				e, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				targetID := uuid.Nil
				if e.EntityType != nil && e.EntityType.IsLocation {
					targetID = e.ID
				} else if e.Location != nil {
					targetID = e.Location.ID
				}
				if targetID == uuid.Nil {
					return []repo.EntityPath{}, nil
				}
				path, err := env.Repos.Entities.PathForEntity(ctx, sc.GID, targetID)
				if err != nil {
					return nil, err
				}
				if path == nil {
					return []repo.EntityPath{}, nil
				}
				return path, nil
			},
		},
		{
			Name:        "items_create",
			Description: "Create a new item (or entity) in the current group with optional identification, purchase, warranty, valuation (whole-record), sold, and custom field details.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":                               propStr(""),
				keyDescription:                       propStr(""),
				keyQuantity:                          propNum("Default 1"),
				keyParentID:                          propSafeID("Parent location or item UUID"),
				keyLocationID:                        propSafeID("Optional explicit location UUID when parentId is another item"),
				keyEntityTypeID:                      propSafeID("Optional entity type UUID"),
				keySerialNumber:                      propStr(""),
				"modelNumber":                        propStr(""),
				keyManufacturer:                      propStr(""),
				keyPurchasePrice:                     propNum(""),
				keyPurchaseFrom:                      propStr(""),
				keyPurchaseDate:                      propStr("YYYY-MM-DD"),
				keyEstimatedMarketValue:              propNullableNum("Estimated used-market value for the whole record (null to leave unset; 0 is distinct from null)"),
				keyEstimatedMarketValueDate:          propStr("YYYY-MM-DD"),
				keyEstimatedMarketValueJustification: propStr("Max 1000 chars"),
				keyNotes:                             propStr(""),
				keyInsured:                           propBool(""),
				keyArchived:                          propBool(""),
				keyLifetimeWarranty:                  propBool(""),
				keyWarrantyDetails:                   propStr(""),
				keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
				"notifyWarrantyExpiration":           propBool(""),
				"soldDate":                           propStr("YYYY-MM-DD"),
				"soldTo":                             propStr(""),
				"soldPrice":                          propNum(""),
				"soldNotes":                          propStr(""),
				"importRef":                          propStr("Optional stable import/idempotency reference"),
				keyTagIDs:                            propStrArray("Tag UUIDs", 0),
				"fields": map[string]any{
					"type":   schemaTypeArray,
					keyItems: map[string]any{"type": schemaTypeObject},
				},
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return createItemWithFullArgs(sc, env, args)
			},
		},
		{
			Name:        "items_update",
			Description: "Update an existing item or entity by UUID. Only provided fields are changed. Supports optional ifUpdatedAt optimistic concurrency precondition. Note: purchasePrice and estimatedMarketValue represent whole-record values.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                                 propSafeID("Entity UUID"),
				keyIfUpdatedAt:                       propStr("Optional optimistic concurrency precondition (RFC3339 updatedAt from prior read)"),
				"name":                               propStr(""),
				keyDescription:                       propStr(""),
				keyQuantity:                          propNum(""),
				keyInsured:                           propBool(""),
				keyArchived:                          propBool(""),
				"syncChildEntityLocations":           propBool(""),
				keySerialNumber:                      propStr(""),
				"modelNumber":                        propStr(""),
				keyManufacturer:                      propStr(""),
				keyPurchasePrice:                     propNum(""),
				keyPurchaseFrom:                      propStr(""),
				keyPurchaseDate:                      propStr("YYYY-MM-DD"),
				"purchaseTime":                       propStr("Deprecated alias for purchaseDate"),
				keyEstimatedMarketValue:              propNullableNum("Estimated used-market value for the whole record (null to clear; 0 sets zero)"),
				keyEstimatedMarketValueDate:          propStr("YYYY-MM-DD date the used-market value was determined (empty string to clear)"),
				keyEstimatedMarketValueJustification: propStr("Justification for the estimated used-market value (max 1000 chars)"),
				keyNotes:                             propStr(""),
				keyLifetimeWarranty:                  propBool(""),
				keyWarrantyDetails:                   propStr(""),
				keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
				"notifyWarrantyExpiration":           propBool(""),
				"soldDate":                           propStr("YYYY-MM-DD"),
				"soldTo":                             propStr(""),
				"soldPrice":                          propNum(""),
				"soldNotes":                          propStr(""),
				keyParentID:                          propSafeID(""),
				keyLocationID:                        propSafeID(""),
				keyEntityTypeID:                      propSafeID(""),
				keyTagIDs:                            propStrArray("Tag UUIDs", 0),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if err := claimIfUpdatedAt(ctx, env, sc.GID, id, args, existing.UpdatedAt); err != nil {
					return nil, err
				}
				upd, err := entityUpdateFrom(existing)
				if err != nil {
					return nil, err
				}
				clean := maps.Clone(args)
				delete(clean, keyIfUpdatedAt)
				if err := applyItemUpdate(clean, existing, &upd); err != nil {
					return nil, err
				}
				return env.Repos.Entities.UpdateByGroup(ctx, sc.GID, upd)
			},
		},
		{
			Name:        "items_patch",
			Description: "Partially update an item's quantity, parent, location, entity type, or tags.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":            propSafeID("Entity UUID"),
				keyQuantity:     propNum(""),
				keyParentID:     propSafeID(""),
				keyLocationID:   propSafeID(""),
				keyEntityTypeID: propSafeID(""),
				keyTagIDs:       propStrArray("Tag UUIDs", 0),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				var patch repo.EntityPatch
				if err := decodeValid(args, &patch); err != nil {
					return nil, err
				}
				patch.ID = id
				if err := env.Repos.Entities.Patch(ctx, sc.GID, id, patch); err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "items_delete",
			Description: "Delete an item or entity by UUID.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if err := env.Repos.Entities.DeleteByGroup(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "items_duplicate",
			Description: "Duplicate an existing item by UUID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Entity UUID"),
				"copyMaintenance":  propBool(""),
				"copyAttachments":  propBool(""),
				"copyCustomFields": propBool(""),
				"copyPrefix":       propStr(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				var opts repo.DuplicateOptions
				if err := decodeInto(args, &opts); err != nil {
					return nil, err
				}
				return env.Services.Entities.Duplicate(sc, sc.GID, id, opts)
			},
		},
		{
			Name:        "items_custom_field_names",
			Description: "List all custom field names used in the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetAllCustomFieldNames(ctx, sc.GID)
			},
		},
		{
			Name:        "items_custom_field_values",
			Description: "List distinct values for a custom field name.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"name": propStr("Custom field name"),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				name, _ := getString(args, "name")
				if name == "" {
					return nil, fmt.Errorf("name is required")
				}
				return env.Repos.Entities.GetAllCustomFieldValues(ctx, sc.GID, name)
			},
		},
		{
			Name:        "items_maintenance_list",
			Description: "List maintenance entries for a specific item.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Repos.MaintEntry.GetMaintenanceByItemID(ctx, sc.GID, id, repo.MaintenanceFilters{})
			},
		},
		{
			Name:        "items_maintenance_create",
			Description: "Add a maintenance entry to an item.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":            propSafeID("Entity UUID"),
				"name":          propStr(""),
				keyDescription:  propStr(""),
				"cost":          propNum(""),
				"scheduledDate": propStr("YYYY-MM-DD"),
				"completedDate": propStr("YYYY-MM-DD"),
			}, "id", "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				// MaintenanceEntryCreate expects cost as a string (the REST
				// contract), while the tool takes a number.
				rest := maps.Clone(args)
				delete(rest, "cost")
				var in repo.MaintenanceEntryCreate
				if err := decodeValid(rest, &in); err != nil {
					return nil, err
				}
				in.Cost, _ = getFloat(args, "cost")
				if err := in.Validate(); err != nil {
					return nil, err
				}
				return env.Repos.MaintEntry.Create(ctx, sc.GID, id, in)
			},
		},
		{
			Name:        "items_maintenance_delete",
			Description: "Delete a maintenance entry by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Maintenance entry UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if err := env.Repos.MaintEntry.Delete(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "items_children_list",
			Description: "List related child items/accessories/components/packaging nested under a parent item or location.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Parent item or location UUID"),
				keyIncludeArchived: propBool("Include archived children (default false)"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				parentID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				includeArchived, _ := getBool(args, keyIncludeArchived)
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				if _, ok := byID[parentID]; !ok {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("entity %s not found", parentID))
				}
				children := make([]map[string]any, 0)
				for _, e := range entities {
					if e.Parent == nil || e.Parent.ID != parentID {
						continue
					}
					if !includeArchived && e.Archived {
						continue
					}
					children = append(children, formatEntityView(e, byID, "summary", nil))
				}
				return map[string]any{
					"parentId": parentID.String(),
					keyCount:   len(children),
					"children": children,
				}, nil
			},
		},
		{
			Name:        "items_split",
			Description: "Safely split a multi-quantity item into two records: decrements the original's quantity and creates a new record with splitQuantity. Whole-record monetary values (purchasePrice, estimatedMarketValue, soldPrice) are allocated proportionally by default so totals are never doubled. Attachment copying is explicit (default false).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Source item UUID"),
				"splitQuantity":    propNum("Positive quantity to split off (must be less than current quantity)"),
				"newName":          propStr("Optional name for the new split item"),
				keyParentID:        propSafeID("Optional parent location/item UUID for the new item"),
				keyLocationID:      propSafeID("Optional explicit location UUID for the new item"),
				keyNotes:           propStr("Optional notes for the new item"),
				"valueAllocation":  propEnum("How to allocate whole-record monetary totals (default proportional)", "proportional", "keep_on_source", "duplicate"),
				"copyAttachments":  propBool("Copy attachments to the split item (default false)"),
				"copyCustomFields": propBool("Copy custom fields to the split item (default true)"),
				"copyMaintenance":  propBool("Copy maintenance entries to the split item (default false)"),
				keyDryRun:          propBool("When true, preview split quantities without writing"),
				keyIfUpdatedAt:     propStr("Optional optimistic concurrency precondition (RFC3339)"),
			}, "id", "splitQuantity"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				splitQty, ok := getFloat(args, "splitQuantity")
				if !ok || splitQty <= 0 {
					return nil, NewStructuredError(errCodeValidation, "splitQuantity must be a positive number")
				}
				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if err := checkIfUpdatedAt(args, existing.UpdatedAt); err != nil {
					return nil, err
				}
				if splitQty >= existing.Quantity {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("splitQuantity (%v) must be less than current quantity (%v)", splitQty, existing.Quantity))
				}

				// Validate destination parent/location BEFORE duplicating so a bad destination never leaves an orphan copy.
				var targetParentID, targetLocID uuid.UUID
				hasParent := false
				hasLoc := false
				if _, hasP := getString(args, keyParentID); hasP {
					pid, err := requireUUID(args, keyParentID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if _, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, pid); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("parentId %s not found in current group", pid))
					}
					targetParentID = pid
					hasParent = true
				}
				if _, hasL := getString(args, keyLocationID); hasL {
					lid, err := requireUUID(args, keyLocationID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if _, err := requireLocation(ctx, env, sc.GID, lid); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("locationId %s is not a valid location in current group", lid))
					}
					targetLocID = lid
					hasLoc = true
				}

				valueAlloc, _ := getString(args, "valueAllocation")
				if valueAlloc == "" {
					valueAlloc = "proportional"
				}
				remQty := existing.Quantity - splitQty
				ratio := splitQty / existing.Quantity

				round2 := func(v float64) float64 {
					return math.Round(v*100) / 100
				}
				allocMoney := func(total float64) (srcVal, splitVal float64) {
					switch valueAlloc {
					case "keep_on_source":
						return total, 0
					case "duplicate":
						return total, total
					default:
						sv := round2(total * ratio)
						return round2(total - sv), sv
					}
				}
				srcPurchase, splitPurchase := allocMoney(existing.PurchasePrice)
				srcSold, splitSold := allocMoney(existing.SoldPrice)
				var srcEMV, splitEMV *float64
				if existing.EstimatedMarketValue != nil {
					a, b := allocMoney(*existing.EstimatedMarketValue)
					srcEMV = &a
					splitEMV = &b
				}

				dryRun, _ := getBool(args, keyDryRun)
				if dryRun {
					return map[string]any{
						keyDryRun:             true,
						"sourceId":            existing.ID.String(),
						"remainingQuantity":   remQty,
						"splitQuantity":       splitQty,
						"valueAllocation":     valueAlloc,
						"sourcePurchasePrice": srcPurchase,
						"splitPurchasePrice":  splitPurchase,
						"sourceMarketValue":   srcEMV,
						"splitMarketValue":    splitEMV,
						"sourceSoldPrice":     srcSold,
						"splitSoldPrice":      splitSold,
					}, nil
				}
				copyAtt, _ := getBool(args, "copyAttachments")
				copyFields := true
				if b, ok := getBool(args, "copyCustomFields"); ok {
					copyFields = b
				}
				copyMaint, _ := getBool(args, "copyMaintenance")

				// Pre-validate update payloads before creating the duplicate.
				srcUpd, err := entityUpdateFrom(existing)
				if err != nil {
					return nil, err
				}
				srcUpd.Quantity = remQty
				srcUpd.PurchasePrice = srcPurchase
				srcUpd.EstimatedMarketValue = srcEMV
				srcUpd.SoldPrice = srcSold
				if err := validate.Check(srcUpd); err != nil {
					return nil, err
				}

				created, err := env.Services.Entities.Duplicate(sc, sc.GID, id, repo.DuplicateOptions{
					CopyAttachments:  copyAtt,
					CopyCustomFields: copyFields,
					CopyMaintenance:  copyMaint,
				})
				if err != nil {
					return nil, err
				}
				newUpd, err := entityUpdateFrom(created)
				if err != nil {
					_ = env.Repos.Entities.DeleteByGroup(ctx, sc.GID, created.ID)
					return nil, err
				}
				newUpd.Quantity = splitQty
				newUpd.PurchasePrice = splitPurchase
				newUpd.EstimatedMarketValue = splitEMV
				newUpd.SoldPrice = splitSold
				if nn, ok := getString(args, "newName"); ok && strings.TrimSpace(nn) != "" {
					newUpd.Name = strings.TrimSpace(nn)
				} else {
					newUpd.Name = existing.Name
				}
				if hasParent || hasLoc {
					moveArgs := map[string]any{}
					if hasParent {
						moveArgs[keyParentID] = targetParentID.String()
					}
					if hasLoc {
						moveArgs[keyLocationID] = targetLocID.String()
					}
					if err := applyItemUpdate(moveArgs, created, &newUpd); err != nil {
						_ = env.Repos.Entities.DeleteByGroup(ctx, sc.GID, created.ID)
						return nil, err
					}
				}
				if n, ok := getString(args, keyNotes); ok {
					newUpd.Notes = n
				}
				if err := validate.Check(newUpd); err != nil {
					_ = env.Repos.Entities.DeleteByGroup(ctx, sc.GID, created.ID)
					return nil, err
				}
				created, err = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, newUpd)
				if err != nil {
					_ = env.Repos.Entities.DeleteByGroup(ctx, sc.GID, created.ID)
					return nil, err
				}

				updatedSrc, err := env.Repos.Entities.UpdateByGroup(ctx, sc.GID, srcUpd)
				if err != nil {
					_ = env.Repos.Entities.DeleteByGroup(ctx, sc.GID, created.ID)
					return nil, err
				}
				return map[string]any{
					keyDryRun:         false,
					"valueAllocation": valueAlloc,
					"source":          updatedSrc,
					"splitRecord":     created,
				}, nil
			},
		},
		{
			Name:        "items_merge",
			Description: "Safely merge a source item into a target item with explicit quantity, tag, custom field, attachment, child, and source-disposition controls. Deleting the source requires sourceDisposition='delete' AND confirmDeleteSource=true.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"sourceId":            propSafeID("Source item UUID to merge from"),
				"targetId":            propSafeID("Target item UUID to merge into"),
				"combineQuantity":     propBool("Add source quantity to target quantity (default true)"),
				"combineValues":       propBool("Add whole-record monetary totals (purchasePrice, estimatedMarketValue, soldPrice) when merging. Defaults to true when combineQuantity is true and sourceDisposition is archive or delete."),
				"attachmentMode":      propEnum("How to handle source attachments (default skip)", "skip", "copy", "move"),
				"mergeCustomFields":   propEnum("How to merge custom fields (default keep_target)", "keep_target", "prefer_source", "skip"),
				"moveChildren":        propBool("Reparent source's child items under target (default true)"),
				"sourceDisposition":   propEnum("What to do with source after merge (default archive)", "keep", "archive", "delete"),
				"confirmDeleteSource": propBool("Required true when sourceDisposition is 'delete'"),
				keyDryRun:             propBool("When true, preview merge plan without modifying records"),
			}, "sourceId", "targetId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				sourceID, err := requireUUID(args, "sourceId")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				targetID, err := requireUUID(args, "targetId")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if sourceID == targetID {
					return nil, NewStructuredError(errCodeValidation, "sourceId and targetId must be different")
				}
				disposition, _ := getString(args, "sourceDisposition")
				if disposition == "" {
					disposition = "archive"
				}
				confirmDel, _ := getBool(args, "confirmDeleteSource")
				if disposition == "delete" && !confirmDel {
					return nil, NewStructuredError(errCodeValidation, "sourceDisposition='delete' requires confirmDeleteSource=true")
				}
				dryRun, _ := getBool(args, keyDryRun)
				combineQty := true
				if b, ok := getBool(args, "combineQuantity"); ok {
					combineQty = b
				}
				attMode, _ := getString(args, "attachmentMode")
				if attMode == "" {
					attMode = "skip"
				}
				fieldMode, _ := getString(args, "mergeCustomFields")
				if fieldMode == "" {
					fieldMode = "keep_target"
				}
				moveChildren := true
				if b, ok := getBool(args, "moveChildren"); ok {
					moveChildren = b
				}

				src, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, sourceID)
				if err != nil {
					return nil, err
				}
				tgt, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, targetID)
				if err != nil {
					return nil, err
				}
				if moveChildren || disposition == "delete" {
					allEnts, aErr := env.Repos.Entities.GetAll(ctx, sc.GID)
					if aErr != nil {
						return nil, aErr
					}
					byID := indexEntities(allEnts)
					if isUnder(byID, tgt, sourceID) {
						return nil, NewStructuredError(errCodeValidation, "cannot merge source into one of its own descendant items")
					}
				}
				nextQty := tgt.Quantity
				if combineQty {
					nextQty += src.Quantity
				}
				combineValues := combineQty && disposition != "keep"
				if b, ok := getBool(args, "combineValues"); ok {
					combineValues = b
				}
				round2 := func(v float64) float64 {
					return math.Round(v*100) / 100
				}
				nextPurchase := tgt.PurchasePrice
				nextSold := tgt.SoldPrice
				nextEMV := tgt.EstimatedMarketValue
				if combineValues {
					nextPurchase = round2(tgt.PurchasePrice + src.PurchasePrice)
					nextSold = round2(tgt.SoldPrice + src.SoldPrice)
					if tgt.EstimatedMarketValue != nil || src.EstimatedMarketValue != nil {
						var sum float64
						if tgt.EstimatedMarketValue != nil {
							sum += *tgt.EstimatedMarketValue
						}
						if src.EstimatedMarketValue != nil {
							sum += *src.EstimatedMarketValue
						}
						sum = round2(sum)
						nextEMV = &sum
					}
				}
				if dryRun {
					return map[string]any{
						keyDryRun:              true,
						"sourceId":             sourceID.String(),
						"targetId":             targetID.String(),
						"newTargetQuantity":    nextQty,
						"combineValues":        combineValues,
						"newTargetPurchase":    nextPurchase,
						"newTargetMarketValue": nextEMV,
						"newTargetSoldPrice":   nextSold,
						"attachmentMode":       attMode,
						"mergeCustomFields":    fieldMode,
						"moveChildren":         moveChildren,
						"sourceDisposition":    disposition,
						"sourceAttachments":    len(src.Attachments),
						"sourceFields":         len(src.Fields),
					}, nil
				}

				// Handle attachment copies FIRST so a missing/oversized blob
				// fails before target quantity or monetary totals are modified.
				// Track source attachments to delete for attachmentMode="move"
				// and delete them only after target update succeeds.
				copiedAtts := 0
				var movedSrcAttIDs []uuid.UUID
				if attMode == "copy" || attMode == "move" {
					for _, a := range src.Attachments {
						if a.Type == attachment.TypeThumbnail.String() {
							continue
						}
						attType, err := parseAttachmentType(a.Type)
						if err != nil {
							return nil, fmt.Errorf("merge attachment %s: %w", a.ID, err)
						}
						if isExternalAttachmentMIME(a.MimeType) {
							existingLink, lErr := env.Repos.Attachments.FindByEntityAndPath(ctx, sc.GID, targetID, a.Path)
							if lErr != nil {
								return nil, fmt.Errorf("check existing external link %s: %w", a.ID, lErr)
							}
							if existingLink == nil {
								if _, cErr := env.Repos.Attachments.CreateExternalLink(ctx, targetID, a.Path, a.Title, a.MimeType, attType); cErr != nil {
									return nil, fmt.Errorf("copy external link %s to target: %w", a.ID, cErr)
								}
								copiedAtts++
							}
							if attMode == "move" {
								movedSrcAttIDs = append(movedSrcAttIDs, a.ID)
							}
							continue
						}
						data, rErr := readAttachmentBlob(ctx, env, a.Path, env.maxUploadBytes())
						if rErr != nil {
							return nil, fmt.Errorf("read attachment %s for merge: %w", a.ID, rErr)
						}
						relPath, _ := env.Repos.Attachments.ComputeContentPath(sc.GID, data)
						existingAtt, fErr := env.Repos.Attachments.FindByEntityAndPath(ctx, sc.GID, targetID, relPath)
						if fErr != nil {
							return nil, fmt.Errorf("check existing attachment %s on target: %w", a.ID, fErr)
						}
						if existingAtt == nil {
							if _, cErr := env.Repos.Attachments.Create(ctx, targetID, repo.ItemCreateAttachment{
								Title:   a.Title,
								Content: bytes.NewReader(data),
							}, attType, false); cErr != nil {
								return nil, fmt.Errorf("copy attachment %s to target: %w", a.ID, cErr)
							}
							copiedAtts++
						}
						if attMode == "move" {
							movedSrcAttIDs = append(movedSrcAttIDs, a.ID)
						}
					}
				}

				// Merge tags (union), quantities, values, and custom fields onto target.
				origTgtUpd, err := entityUpdateFrom(tgt)
				if err != nil {
					return nil, err
				}
				tgtUpd, err := entityUpdateFrom(tgt)
				if err != nil {
					return nil, err
				}
				tgtUpd.Quantity = nextQty
				tgtUpd.PurchasePrice = nextPurchase
				tgtUpd.SoldPrice = nextSold
				tgtUpd.EstimatedMarketValue = nextEMV
				tagIDs := make([]uuid.UUID, 0, len(src.Tags))
				for _, t := range src.Tags {
					tagIDs = append(tagIDs, t.ID)
				}
				tgtUpd.TagIDs = applyTagDelta(tgt.Tags, tagIDs, nil)

				if fieldMode != "skip" && len(src.Fields) > 0 {
					byName := map[string]int{}
					for i, f := range tgtUpd.Fields {
						byName[strings.ToLower(f.Name)] = i
					}
					for _, sf := range src.Fields {
						k := strings.ToLower(sf.Name)
						if idx, exists := byName[k]; exists {
							if fieldMode == "prefer_source" {
								cp := sf
								cp.ID = tgtUpd.Fields[idx].ID
								tgtUpd.Fields[idx] = cp
							}
						} else {
							cp := sf
							cp.ID = uuid.Nil
							tgtUpd.Fields = append(tgtUpd.Fields, cp)
						}
					}
				}
				updatedTgt, err := env.Repos.Entities.UpdateByGroup(ctx, sc.GID, tgtUpd)
				if err != nil {
					return nil, err
				}

				// Delete moved source attachments only after target update succeeded.
				for _, srcAttID := range movedSrcAttIDs {
					if dErr := env.Services.Entities.AttachmentDelete(ctx, sc.GID, srcAttID); dErr != nil {
						_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, origTgtUpd)
						return nil, fmt.Errorf("delete moved attachment %s from source: %w", srcAttID, dErr)
					}
				}
				if len(movedSrcAttIDs) > 0 && disposition == "keep" {
					_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, sourceID)
				}

				// Reparent direct children if requested.
				movedChildren := 0
				if moveChildren {
					all, aErr := env.Repos.Entities.GetAll(ctx, sc.GID)
					if aErr != nil {
						_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, origTgtUpd)
						return nil, fmt.Errorf("load children for merge: %w", aErr)
					}
					for _, ch := range all {
						if ch.Parent != nil && ch.Parent.ID == sourceID {
							chUpd, uErr := entityUpdateFrom(ch)
							if uErr != nil {
								_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, origTgtUpd)
								return nil, fmt.Errorf("prepare child %s move: %w", ch.ID, uErr)
							}
							chUpd.ParentID = targetID
							if _, sErr := env.Repos.Entities.UpdateByGroup(ctx, sc.GID, chUpd); sErr != nil {
								_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, origTgtUpd)
								return nil, fmt.Errorf("move child %s to target: %w", ch.ID, sErr)
							}
							movedChildren++
						}
					}
				}

				switch disposition {
				case "archive":
					srcUpd, uErr := entityUpdateFrom(src)
					if uErr == nil {
						srcUpd.Archived = true
						_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, srcUpd)
					}
				case "delete":
					if err := env.Repos.Entities.DeleteByGroup(ctx, sc.GID, sourceID); err != nil {
						_, _ = env.Repos.Entities.UpdateByGroup(ctx, sc.GID, origTgtUpd)
						return nil, err
					}
				}

				return map[string]any{
					keyDryRun:           false,
					"target":            updatedTgt,
					"sourceId":          sourceID.String(),
					"sourceDisposition": disposition,
					"copiedAttachments": copiedAtts,
					"movedChildren":     movedChildren,
				}, nil
			},
		},
	}
}

// validateCreateItemWithFullArgs validates both EntityCreate fields and any
// extended fields (serial, purchase, warranty, valuation, sold, etc.) before
// inserting into the database. Reused by items_batch_create dry runs.
func validateCreateItemWithFullArgs(args map[string]any) (repo.EntityCreate, bool, error) {
	var in repo.EntityCreate
	in.Quantity = 1
	if err := decodeValid(args, &in); err != nil {
		return repo.EntityCreate{}, false, err
	}
	if ref, ok := getString(args, "importRef"); ok && strings.TrimSpace(ref) != "" {
		in.ImportRef = strings.TrimSpace(ref)
	}
	extendedKeys := []string{
		keySerialNumber, keyPurchasePrice, keyPurchaseFrom, keyPurchaseDate,
		keyEstimatedMarketValue, keyEstimatedMarketValueDate, keyEstimatedMarketValueJustification,
		keyNotes, keyInsured, keyArchived, keyLifetimeWarranty, keyWarrantyDetails, keyWarrantyExpires,
		"notifyWarrantyExpiration", "soldDate", "soldTo", "soldPrice", "soldNotes",
	}
	needsUpdate := false
	for _, k := range extendedKeys {
		if _, has := args[k]; has {
			needsUpdate = true
			break
		}
	}
	if needsUpdate {
		dummy := repo.EntityOut{EntitySummary: repo.EntitySummary{Name: in.Name, Quantity: in.Quantity}}
		preUpd := repo.EntityUpdate{Name: in.Name, Quantity: in.Quantity}
		if err := applyItemUpdate(args, dummy, &preUpd); err != nil {
			return repo.EntityCreate{}, false, err
		}
	}
	return in, needsUpdate, nil
}

// createItemWithFullArgs creates an item via EntityService.Create and then
// applies any extended fields (serial, purchase, warranty, valuation, sold, etc.)
// that EntityCreate does not carry directly. Extended arguments are validated
// BEFORE insertion so invalid values never leave behind partial records.
func createItemWithFullArgs(sc services.Context, env *Env, args map[string]any) (repo.EntityOut, error) {
	in, needsUpdate, err := validateCreateItemWithFullArgs(args)
	if err != nil {
		return repo.EntityOut{}, err
	}
	if in.ImportRef != "" {
		if exists, _ := env.Repos.Entities.CheckRef(sc.Context, sc.GID, in.ImportRef); exists {
			if existing, gErr := env.Repos.Entities.GetByRef(sc.Context, sc.GID, in.ImportRef); gErr == nil {
				return existing, nil
			}
		}
	}
	created, err := env.Services.Entities.Create(sc, in)
	if err != nil {
		return repo.EntityOut{}, err
	}
	if !needsUpdate {
		return created, nil
	}
	upd, err := entityUpdateFrom(created)
	if err != nil {
		_ = env.Repos.Entities.DeleteByGroup(sc.Context, sc.GID, created.ID)
		return repo.EntityOut{}, err
	}
	if err := applyItemUpdate(args, created, &upd); err != nil {
		_ = env.Repos.Entities.DeleteByGroup(sc.Context, sc.GID, created.ID)
		return repo.EntityOut{}, err
	}
	updated, err := env.Repos.Entities.UpdateByGroup(sc.Context, sc.GID, upd)
	if err != nil {
		_ = env.Repos.Entities.DeleteByGroup(sc.Context, sc.GID, created.ID)
		return repo.EntityOut{}, err
	}
	return updated, nil
}

// entityUpdateFrom round-trips an entity into an update that changes nothing, so
// that omitted tool arguments keep their current values.
func entityUpdateFrom(existing repo.EntityOut) (repo.EntityUpdate, error) {
	var upd repo.EntityUpdate
	raw, err := json.Marshal(existing)
	if err != nil {
		return upd, fmt.Errorf("encode current entity: %w", err)
	}
	// LocationID round-trips here as the explicit override only. The resolved
	// Location must not be copied in: that would pin an inherited location.
	if err := json.Unmarshal(raw, &upd); err != nil {
		return upd, fmt.Errorf("decode current entity: %w", err)
	}
	if existing.Parent != nil {
		upd.ParentID = existing.Parent.ID
	}
	if existing.EntityType != nil {
		upd.EntityTypeID = existing.EntityType.ID
	}
	upd.TagIDs = make([]uuid.UUID, 0, len(existing.Tags))
	for _, t := range existing.Tags {
		upd.TagIDs = append(upd.TagIDs, t.ID)
	}
	return upd, nil
}

// applyItemUpdate overlays the supplied arguments on upd.
func applyItemUpdate(args map[string]any, existing repo.EntityOut, upd *repo.EntityUpdate) error {
	args = maps.Clone(args)
	if alias, ok := args["purchaseTime"]; ok {
		if _, set := args[keyPurchaseDate]; !set {
			args[keyPurchaseDate] = alias
		}
	}
	// Decoding into a populated slice would merge old elements into new ones.
	if _, ok := args["fields"]; ok {
		upd.Fields = nil
	}

	oldParent := upd.ParentID
	if err := decodeInto(args, upd); err != nil {
		return err
	}
	upd.ID = existing.ID

	_, hasParent := args[keyParentID]
	_, hasLocation := args[keyLocationID]
	switch {
	case hasParent && !hasLocation && upd.ParentID != oldParent:
		// A move takes the item with it; an old override would keep it behind.
		upd.LocationID = uuid.Nil
	case hasLocation && !hasParent:
		// An item sitting directly in a location moves to the new one. Inside
		// another item, the location stays an override.
		if p := existing.Parent; p != nil && p.EntityType != nil && p.EntityType.IsLocation {
			upd.ParentID = uuid.Nil
		}
	}

	return validate.Check(upd)
}
