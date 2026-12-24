package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func actionTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "actions_ensure_asset_ids",
			Description: "Assign missing asset IDs to entities in the current group.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				count, err := env.Services.Entities.EnsureAssetID(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				return map[string]any{resUpdated: count}, nil
			},
		},
		{
			Name:        "actions_ensure_import_refs",
			Description: "Assign missing import references to entities in the current group.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				count, err := env.Services.Entities.EnsureImportRef(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				return map[string]any{resUpdated: count}, nil
			},
		},
		{
			Name:        "actions_set_primary_photos",
			Description: "Set primary photos for entities that have photo attachments but no primary photo selected.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				count, err := env.Repos.Entities.SetPrimaryPhotos(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				return map[string]any{resUpdated: count}, nil
			},
		},
		{
			Name:        "actions_zero_item_time_fields",
			Description: "Zero out time components on item date fields in the current group.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				count, err := env.Repos.Entities.ZeroOutTimeFields(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				return map[string]any{resUpdated: count}, nil
			},
		},
		{
			Name:        "actions_tag_subtree",
			Description: "Apply a tag to every item under a root location, including descendant locations and items nested inside items. At most a fixed number of items are tagged per call; if truncated is true, call again.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				keyLocationID: propSafeID("Root location UUID"),
				"tagId":       propSafeID("Tag UUID to add"),
				keyDryRun:     propBool("When true, report items that would be tagged without modifying them"),
			}, keyLocationID, "tagId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				rootID, err := requireUUID(args, keyLocationID)
				if err != nil {
					return nil, err
				}
				tagID, err := requireUUID(args, "tagId")
				if err != nil {
					return nil, err
				}
				dryRun, _ := getBool(args, keyDryRun)
				maxItems := env.Config.MaxBulkActionItems
				if maxItems <= 0 {
					maxItems = 500
				}

				// Verify tag belongs to group.
				if _, err := env.Repos.Tags.GetOneByGroup(ctx, sc.GID, tagID); err != nil {
					return nil, err
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				if root, ok := byID[rootID]; !ok || !isLocationEntity(root) {
					return nil, fmt.Errorf("locationId %s is not a location in this group", rootID)
				}

				var matched []repo.EntityOut
				for _, e := range entities {
					if !isLocationEntity(e) && !e.Archived && isUnder(byID, e, rootID) {
						matched = append(matched, e)
					}
				}
				tagged := func(e repo.EntityOut) bool {
					return slices.ContainsFunc(e.Tags, func(t repo.TagSummary) bool { return t.ID == tagID })
				}
				// Untagged items go first so repeated calls work through a
				// subtree larger than the limit.
				slices.SortFunc(matched, func(a, b repo.EntityOut) int {
					if at, bt := tagged(a), tagged(b); at != bt {
						if at {
							return 1
						}
						return -1
					}
					return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID.String(), b.ID.String()))
				})
				totalMatched := len(matched)
				if len(matched) > maxItems {
					matched = matched[:maxItems]
				}

				type bulkResult struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Status string `json:"status"`
					Error  string `json:"error,omitempty"`
				}
				results := make([]bulkResult, 0, len(matched))
				for _, item := range matched {
					existingTagIDs := make([]uuid.UUID, 0, len(item.Tags))
					for _, t := range item.Tags {
						existingTagIDs = append(existingTagIDs, t.ID)
					}
					if tagged(item) {
						results = append(results, bulkResult{ID: item.ID.String(), Name: item.Name, Status: "already-tagged"})
						continue
					}
					if dryRun {
						results = append(results, bulkResult{ID: item.ID.String(), Name: item.Name, Status: "would-tag"})
						continue
					}
					newTags := append(slices.Clone(existingTagIDs), tagID)
					if err := env.Repos.Entities.Patch(ctx, sc.GID, item.ID, repo.EntityPatch{
						ID:     item.ID,
						TagIDs: newTags,
					}); err != nil {
						results = append(results, bulkResult{ID: item.ID.String(), Name: item.Name, Status: "failed", Error: err.Error()})
						continue
					}
					results = append(results, bulkResult{ID: item.ID.String(), Name: item.Name, Status: "tagged"})
				}
				return map[string]any{
					keyDryRun:      dryRun,
					keyTotal:       len(results),
					"totalMatched": totalMatched,
					"truncated":    totalMatched > len(results),
					"results":      results,
				}, nil
			},
		},
	}
}
