package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rs/zerolog/log"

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
				sc, err := denyWorkloadIdentity(ctx)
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
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				var in repo.NotifierCreate
				in.IsActive = true
				if err := decodeValid(args, &in); err != nil {
					return nil, err
				}
				if err := validate.ValidateNotifierURL(in.URL, env.Config.NotifierConfig); err != nil {
					return nil, err
				}
				return env.Repos.Notifiers.Create(ctx, sc.GID, sc.UID, in)
			},
		},
		{
			Name:        "notifiers_update",
			Description: "Update an existing notifier by ID. Only provided fields are changed.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID(""),
				"name":     propStr(""),
				"url":      propStr("Optional new Shoutrrr URL"),
				"isActive": propBool(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				notifiers, err := env.Repos.Notifiers.GetByUser(ctx, sc.UID, sc.GID)
				if err != nil {
					return nil, err
				}
				i := slices.IndexFunc(notifiers, func(n repo.NotifierOut) bool { return n.ID == id })
				if i < 0 {
					return nil, fmt.Errorf("notifier %s not found", id)
				}
				// A nil URL leaves the stored one unchanged.
				upd := repo.NotifierUpdate{Name: notifiers[i].Name, IsActive: notifiers[i].IsActive}
				if err := decodeValid(args, &upd); err != nil {
					return nil, err
				}
				if upd.URL != nil {
					if err := validate.ValidateNotifierURL(*upd.URL, env.Config.NotifierConfig); err != nil {
						return nil, err
					}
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
				sc, err := denyWorkloadIdentity(ctx)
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
				if _, err := denyWorkloadIdentity(ctx); err != nil {
					return nil, err
				}
				rawURL, _ := getString(args, "url")
				if rawURL == "" {
					return nil, fmt.Errorf("url is required")
				}
				if attempt := env.Config.NotifierTestAttempt; attempt != nil {
					if err := attempt(ctx); err != nil {
						return nil, err
					}
				}
				if err := validate.ValidateNotifierURL(rawURL, env.Config.NotifierConfig); err != nil {
					return nil, err
				}
				if err := validate.SendNotifierMessage(rawURL, "Homebox MCP test notification", env.Config.NotifierConfig); err != nil {
					// The delivery error can quote the URL and its credentials.
					log.Debug().Msg("MCP notifier test failed")
					return nil, errors.New("failed to send test notification")
				}
				return map[string]any{"sent": true}, nil
			},
		},
	}
}
