package tools

import (
	"context"
	"fmt"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func notifierTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "notifiers_list",
			Description: "List all notifiers for the current user in the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Notifiers.GetByUser(ctx, sc.UID, sc.GID)
			},
		},
		{
			Name:        "notifiers_create",
			Description: "Create a new notifier using a Shoutrrr URL.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"url":      propStr("Shoutrrr notification URL"),
				"isActive": propBool(""),
			}, "name", "url"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.NotifierCreate
				in.IsActive = true
				if err := decodeInto(args, &in); err != nil {
					return nil, err
				}
				return env.Repos.Notifiers.Create(ctx, sc.GID, sc.UID, in)
			},
		},
		{
			Name:        "notifiers_update",
			Description: "Update an existing notifier by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID(""),
				"name":     propStr(""),
				"url":      propStr("Optional new Shoutrrr URL"),
				"isActive": propBool(""),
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
				var upd repo.NotifierUpdate
				if err := decodeInto(args, &upd); err != nil {
					return nil, err
				}
				return env.Repos.Notifiers.Update(ctx, sc.UID, id, upd)
			},
		},
		{
			Name:        "notifiers_delete",
			Description: "Delete a notifier by ID.",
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
				if err := env.Repos.Notifiers.Delete(ctx, sc.UID, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "notifiers_test",
			Description: "Send a test notification to a Shoutrrr URL.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"url": propStr("Shoutrrr notification URL"),
			}, "url"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := authContext(ctx); err != nil {
					return nil, err
				}
				rawURL, _ := getString(args, "url")
				if rawURL == "" {
					return nil, fmt.Errorf("url is required")
				}
				if err := validate.SendNotifierMessage(rawURL, "Homebox MCP test notification", env.Config.NotifierConfig); err != nil {
					return nil, err
				}
				return map[string]any{"sent": true}, nil
			},
		},
	}
}
