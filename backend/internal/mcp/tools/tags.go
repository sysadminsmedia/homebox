package tools

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func tagTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "tags_list",
			Description: "List all tags in the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Tags.GetAll(ctx, sc.GID)
			},
		},
		{
			Name:        "tags_get",
			Description: "Get a single tag by ID.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID(""),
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
				return env.Repos.Tags.GetOneByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "tags_create",
			Description: "Create a new tag in the current group.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":         propStr(""),
				keyDescription: propStr(""),
				"color":        propStr("Hex color like #ff0000"),
				"icon":         propStr(""),
				keyParentID:    propSafeID("Optional parent tag UUID"),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.TagCreate
				if err := decodeInto(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.Tags.Create(ctx, sc.GID, in)
			},
		},
		{
			Name:        "tags_update",
			Description: "Update an existing tag by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID(""),
				"name":         propStr(""),
				keyDescription: propStr(""),
				"color":        propStr(""),
				"icon":         propStr(""),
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
				existing, err := env.Repos.Tags.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				upd := repo.TagUpdate{
					ID:          id,
					Name:        existing.Name,
					Description: existing.Description,
					Color:       existing.Color,
					Icon:        existing.Icon,
					ParentID:    existing.ParentID,
				}
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				upd.ID = id
				if _, hasParent := args[keyParentID]; hasParent && args[keyParentID] == nil {
					upd.ParentID = uuid.Nil
				}
				return env.Repos.Tags.UpdateByGroup(ctx, sc.GID, upd)
			},
		},
		{
			Name:        "tags_delete",
			Description: "Delete a tag by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID(""),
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
				if err := env.Repos.Tags.DeleteByGroup(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
	}
}
