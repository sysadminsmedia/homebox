package tools

import (
	"context"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func locationTools(env *Env) []ToolDef {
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
			Description: "Get the hierarchical location tree (optionally including items).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"withItems": propBool("Include items inside locations"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				wi, _ := getBool(args, "withItems")
				return env.Repos.Entities.Tree(ctx, sc.GID, repo.TreeQuery{WithItems: wi})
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
				if err := decodeInto(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.Entities.CreateContainer(ctx, sc.GID, in)
			},
		},
		{
			Name:        "locations_update",
			Description: "Update an existing location/container by UUID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID("Location UUID"),
				"name":         propStr(""),
				keyDescription: propStr(""),
				keyParentID:    propSafeID(""),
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
				var upd repo.EntityUpdate
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				upd.ID = id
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
				if err := env.Repos.Entities.DeleteContainerByGroup(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
	}
}
