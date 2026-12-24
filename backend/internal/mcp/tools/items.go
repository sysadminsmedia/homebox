package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func itemTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "items_list",
			Description: "List or search items (and optionally locations) in the current group.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"q":                propStr("Search query text"),
				"isLocation":       propBool("Filter by location (true) or item (false). Omit for all."),
				"parentIds":        propStrArray("Filter by parent location UUIDs", 0),
				"tagIds":           propStrArray("Filter by tag UUIDs", 0),
				"entityTypeIds":    propStrArray("Filter by entity type UUIDs", 0),
				"matchAllTags":     propBool("Require all specified tags (AND)"),
				"negateTags":       propBool("Exclude specified tags"),
				"onlyWithoutPhoto": propBool("Only entities without a photo"),
				"onlyWithPhoto":    propBool("Only entities with a photo"),
				"includeArchived":  propBool("Include archived entities"),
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
					IsLocation: getBoolPtr(args, "isLocation"),
					Page:       1,
					PageSize:   50,
				}
				if s, ok := getString(args, "q"); ok {
					q.Search = s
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
				if b, ok := getBool(args, "includeArchived"); ok {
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
				if ids, err := parseUUIDSlice(args, "tagIds"); err != nil {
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
			Description: "Get the full location/parent path for an item or location.",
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
				return env.Repos.Entities.PathForEntity(ctx, sc.GID, id)
			},
		},
		{
			Name:        "items_create",
			Description: "Create a new item (or entity) in the current group.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":         propStr(""),
				"description":  propStr(""),
				"quantity":     propNum(""),
				"parentId":     propSafeID("Parent location or item UUID"),
				"locationId":   propSafeID("Optional explicit location UUID when parentId is another item"),
				"entityTypeId": propSafeID("Optional entity type UUID"),
				"modelNumber":  propStr(""),
				"manufacturer": propStr(""),
				"tagIds":       propStrArray("Tag UUIDs", 0),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.EntityCreate
				in.Quantity = 1
				if err := decodeInto(args, &in); err != nil {
					return nil, err
				}
				return env.Services.Entities.Create(sc, in)
			},
		},
		{
			Name:        "items_update",
			Description: "Update an existing item or entity by UUID. Only provided fields are changed.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                                propSafeID("Entity UUID"),
				"name":                              propStr(""),
				"description":                       propStr(""),
				"quantity":                          propNum(""),
				"insured":                           propBool(""),
				"archived":                          propBool(""),
				"serialNumber":                      propStr(""),
				"modelNumber":                       propStr(""),
				"manufacturer":                      propStr(""),
				"purchasePrice":                     propNum(""),
				"purchaseFrom":                      propStr(""),
				"purchaseTime":                      propStr(""),
				"estimatedMarketValue":              propNum("Estimated used-market value (null to clear)"),
				"estimatedMarketValueDate":          propStr("YYYY-MM-DD date the used-market value was determined"),
				"estimatedMarketValueJustification": propStr("Justification for the estimated used-market value (max 1000 chars)"),
				"notes":                             propStr(""),
				"lifetimeWarranty":                  propBool(""),
				"warrantyDetails":                   propStr(""),
				"warrantyExpires":                   propStr(""),
				"parentId":                          propSafeID(""),
				"locationId":                        propSafeID(""),
				"entityTypeId":                      propSafeID(""),
				"tagIds":                            propStrArray("Tag UUIDs", 0),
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
				// Round-trip existing entity into EntityUpdate so omitted fields are preserved.
				var upd repo.EntityUpdate
				if raw, err := json.Marshal(existing); err == nil {
					_ = json.Unmarshal(raw, &upd)
				}
				upd.ID = id
				if existing.Parent != nil {
					upd.ParentID = existing.Parent.ID
				}
				if existing.Location != nil {
					upd.LocationID = existing.Location.ID
				}
				if existing.EntityType != nil {
					upd.EntityTypeID = existing.EntityType.ID
				}
				if len(existing.Tags) > 0 {
					tagIDs := make([]uuid.UUID, 0, len(existing.Tags))
					for _, t := range existing.Tags {
						tagIDs = append(tagIDs, t.ID)
					}
					upd.TagIDs = tagIDs
				}
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				upd.ID = id
				return env.Repos.Entities.UpdateByGroup(ctx, sc.GID, upd)
			},
		},
		{
			Name:        "items_patch",
			Description: "Partially update an item's quantity, parent, location, entity type, or tags.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID("Entity UUID"),
				"quantity":     propNum(""),
				"parentId":     propSafeID(""),
				"locationId":   propSafeID(""),
				"entityTypeId": propSafeID(""),
				"tagIds":       propStrArray("Tag UUIDs", 0),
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
				if err := decodeInto(args, &patch); err != nil {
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
				return map[string]any{"deleted": true, "id": id.String()}, nil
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
				"description":   propStr(""),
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
				var in repo.MaintenanceEntryCreate
				if err := decodeInto(args, &in); err != nil {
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
				return map[string]any{"deleted": true, "id": id.String()}, nil
			},
		},
	}
}
