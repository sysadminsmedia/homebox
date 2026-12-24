package tools

import (
	"context"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func entityTypeTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "entity_types_list",
			Description: "List all entity types in the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.EntityTypes.GetAll(ctx, sc.GID)
			},
		},
		{
			Name:        "entity_types_create",
			Description: "Create a new entity type.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":              propStr(""),
				"isLocation":        propBool(""),
				"icon":              propStr(""),
				"defaultTemplateId": propSafeID(""),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.EntityTypeCreate
				if err := decodeInto(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.EntityTypes.Create(ctx, sc.GID, in)
			},
		},
		{
			Name:        "entity_types_update",
			Description: "Update an existing entity type by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                propSafeID(""),
				"name":              propStr(""),
				"isLocation":        propBool(""),
				"icon":              propStr(""),
				"defaultTemplateId": propSafeID(""),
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
				var upd repo.EntityTypeUpdate
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				upd.ID = id
				return env.Repos.EntityTypes.Update(ctx, sc.GID, upd)
			},
		},
		{
			Name:        "entity_types_delete",
			Description: "Delete an entity type by ID.",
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
				if err := env.Repos.EntityTypes.Delete(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
	}
}
