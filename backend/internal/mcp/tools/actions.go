package tools

import (
	"context"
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
			Description: "Apply a tag to every item under a root location (and its descendant locations).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"locationId": propSafeID("Root location UUID"),
				"tagId":      propSafeID("Tag UUID to add"),
				"dryRun":     propBool("When true, report items that would be tagged without modifying them"),
			}, "locationId", "tagId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				rootID, err := requireUUID(args, "locationId")
				if err != nil {
					return nil, err
				}
				tagID, err := requireUUID(args, "tagId")
				if err != nil {
					return nil, err
				}
				dryRun, _ := getBool(args, "dryRun")
				maxItems := env.Config.MaxBulkActionItems
				if maxItems <= 0 {
					maxItems = 500
				}

				// Verify tag belongs to group.
				if _, err := env.Repos.Tags.GetOneByGroup(ctx, sc.GID, tagID); err != nil {
					return nil, err
				}

				// Discover descendant locations using the tree API.
				tree, err := env.Repos.Entities.Tree(ctx, sc.GID, repo.TreeQuery{WithItems: false})
				if err != nil {
					return nil, err
				}
				locIDs := collectSubtreeIDsPtr(tree, rootID)
				if len(locIDs) == 0 {
					locIDs = []uuid.UUID{rootID}
				}

				isLoc := false
				res, err := env.Repos.Entities.QueryByGroup(ctx, sc.GID, repo.EntityQuery{
					IsLocation: &isLoc,
					ParentIDs:  locIDs,
					Page:       1,
					PageSize:   maxItems,
				})
				if err != nil {
					return nil, err
				}

				type bulkResult struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Status string `json:"status"`
					Error  string `json:"error,omitempty"`
				}
				results := make([]bulkResult, 0, len(res.Items))
				for _, item := range res.Items {
					existingTagIDs := make([]uuid.UUID, 0, len(item.Tags))
					for _, t := range item.Tags {
						existingTagIDs = append(existingTagIDs, t.ID)
					}
					if slices.Contains(existingTagIDs, tagID) {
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
					"dryRun":  dryRun,
					"total":   len(results),
					"results": results,
				}, nil
			},
		},
	}
}

func collectSubtreeIDsPtr(nodes []repo.TreeItem, target uuid.UUID) []uuid.UUID {
	for i := range nodes {
		if nodes[i].ID == target {
			var out []uuid.UUID
			flattenTree(&nodes[i], &out)
			return out
		}
		if found := collectSubtreeIDsSlice(nodes[i].Children, target); len(found) > 0 {
			return found
		}
	}
	return nil
}

func collectSubtreeIDsSlice(nodes []*repo.TreeItem, target uuid.UUID) []uuid.UUID {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.ID == target {
			var out []uuid.UUID
			flattenTree(n, &out)
			return out
		}
		if found := collectSubtreeIDsSlice(n.Children, target); len(found) > 0 {
			return found
		}
	}
	return nil
}

func flattenTree(node *repo.TreeItem, out *[]uuid.UUID) {
	*out = append(*out, node.ID)
	for _, child := range node.Children {
		if child != nil {
			flattenTree(child, out)
		}
	}
}
