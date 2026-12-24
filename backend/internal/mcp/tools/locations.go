package tools

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func locationTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "locations_list",
			Description: "List all locations/containers in the current group with item counts.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"filterChildren": propBool("Exclude child locations from the top-level list"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				fc, _ := getBool(args, "filterChildren")
				return env.Repos.Entities.GetAllContainers(ctx, sc.GID, repo.ContainerQuery{FilterChildren: fc})
			},
		},
		{
			Name:        "locations_tree",
			Description: "Get the hierarchical location tree (optionally including items or enriched metadata: parentId, assetId, canonical path, direct and subtree counts).",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"withItems":        propBool("Include items inside locations"),
				"includeMetadata":  propBool("When true, enrich each node with parentId, assetId, canonical path, directCount, and subtreeCount"),
				keyIncludeArchived: propBool("When includeMetadata is true, include archived items in counts (default false)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				wi, _ := getBool(args, "withItems")
				tree, err := env.Repos.Entities.Tree(ctx, sc.GID, repo.TreeQuery{WithItems: wi})
				if err != nil {
					return nil, err
				}
				includeMeta, _ := getBool(args, "includeMetadata")
				if !includeMeta {
					return tree, nil
				}
				includeArchived, _ := getBool(args, keyIncludeArchived)
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				directCounts := map[uuid.UUID]int{}
				for _, e := range entities {
					if isLocationEntity(e) || (!includeArchived && e.Archived) {
						continue
					}
					if loc := effectiveLocation(byID, e); loc != nil {
						directCounts[loc.ID]++
					}
				}
				type enrichedNode struct {
					ID           string          `json:"id"`
					ParentID     string          `json:"parentId,omitempty"`
					AssetID      string          `json:"assetId,omitempty"`
					Name         string          `json:"name"`
					Type         string          `json:"type"`
					Path         string          `json:"path"`
					DirectCount  int             `json:"directCount"`
					SubtreeCount int             `json:"subtreeCount"`
					Children     []*enrichedNode `json:"children"`
				}
				var enrich func(n *repo.TreeItem, prefix string) *enrichedNode
				enrich = func(n *repo.TreeItem, prefix string) *enrichedNode {
					p := n.Name
					if prefix != "" {
						p = prefix + " / " + n.Name
					}
					out := &enrichedNode{
						ID:          n.ID.String(),
						Name:        n.Name,
						Type:        n.Type,
						Path:        p,
						DirectCount: directCounts[n.ID],
						Children:    make([]*enrichedNode, 0, len(n.Children)),
					}
					if e, ok := byID[n.ID]; ok {
						if e.Parent != nil {
							out.ParentID = e.Parent.ID.String()
						}
						out.AssetID = e.AssetID.String()
					}
					subtree := out.DirectCount
					for _, ch := range n.Children {
						cn := enrich(ch, p)
						out.Children = append(out.Children, cn)
						subtree += cn.SubtreeCount
					}
					out.SubtreeCount = subtree
					return out
				}
				out := make([]*enrichedNode, 0, len(tree))
				for i := range tree {
					out = append(out, enrich(&tree[i], ""))
				}
				return out, nil
			},
		},
		{
			Name:        "locations_get",
			Description: "Get a single location/container by UUID.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Location UUID"),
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
				return env.Repos.Entities.GetContainerByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "locations_create",
			Description: "Create a new location/container.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":         propStr(""),
				keyDescription: propStr(""),
				keyParentID:    propSafeID("Optional parent location UUID"),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.EntityCreate
				if err := decodeValid(args, &in); err != nil {
					return nil, err
				}
				return env.Services.Entities.CreateContainer(sc, in)
			},
		},
		{
			Name:        "locations_update",
			Description: "Update an existing location/container by UUID. Only provided fields are changed.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID("Location UUID"),
				"name":         propStr(""),
				keyDescription: propStr(""),
				keyParentID:    propNullableID("Parent location UUID; null moves to the top level"),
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
				existing, err := requireLocation(ctx, env, sc.GID, id)
				if err != nil {
					return nil, err
				}
				upd := repo.EntityUpdate{Name: existing.Name, Description: existing.Description}
				if existing.Parent != nil {
					upd.ParentID = existing.Parent.ID
				}
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				upd.ID = id
				if isNull(args, keyParentID) {
					upd.ParentID = uuid.Nil
				}
				if err := validate.Check(upd); err != nil {
					return nil, err
				}
				return env.Repos.Entities.UpdateContainer(ctx, sc.GID, id, upd)
			},
		},
		{
			Name:        "locations_delete",
			Description: "Delete a location/container by UUID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Location UUID"),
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
				if _, err := requireLocation(ctx, env, sc.GID, id); err != nil {
					return nil, err
				}
				// DeleteByGroup also removes the attachments' files.
				if err := env.Repos.Entities.DeleteByGroup(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
	}
}

// requireLocation loads an entity of the group and refuses anything that is not
// a location, so location tools cannot alter or delete items.
func requireLocation(ctx context.Context, env *Env, gid, id uuid.UUID) (repo.EntityOut, error) {
	out, err := env.Repos.Entities.GetOneByGroup(ctx, gid, id)
	if err != nil {
		return repo.EntityOut{}, err
	}
	if out.EntityType == nil || !out.EntityType.IsLocation {
		return repo.EntityOut{}, fmt.Errorf("%s is not a location", id)
	}
	return out, nil
}
