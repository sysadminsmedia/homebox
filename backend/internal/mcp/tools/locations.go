package tools

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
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
				if err := decodeValid(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.Entities.CreateContainer(ctx, sc.GID, in)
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
