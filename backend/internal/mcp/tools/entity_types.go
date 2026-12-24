package tools

import (
	"context"
	"fmt"
	"slices"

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
				keyIsLocation:       propBool(""),
				"icon":              propStr(""),
				"defaultTemplateId": propSafeID(""),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.EntityTypeCreate
				if err := decodeValid(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.EntityTypes.Create(ctx, sc.GID, in)
			},
		},
		{
			Name:        "entity_types_update",
			Description: "Update an existing entity type by ID. Only provided fields are changed.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                propSafeID(""),
				"name":              propStr(""),
				keyIsLocation:       propBool(""),
				"icon":              propStr(""),
				"defaultTemplateId": propNullableID("Template UUID; null removes the default template"),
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
				types, err := env.Repos.EntityTypes.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				i := slices.IndexFunc(types, func(t repo.EntityTypeSummary) bool { return t.ID == id })
				if i < 0 {
					return nil, fmt.Errorf("entity type %s not found", id)
				}
				upd := repo.EntityTypeUpdate{
					Name:              types[i].Name,
					IsLocation:        types[i].IsLocation,
					Icon:              types[i].Icon,
					DefaultTemplateID: types[i].DefaultTemplateID,
				}
				if err := decodeValid(args, &upd); err != nil {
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
