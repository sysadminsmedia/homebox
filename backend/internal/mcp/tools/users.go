package tools

import (
	"context"
	"errors"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func userTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "users_self_get",
			Description: "Get the profile of the currently authenticated Homebox user.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				return sc.User, nil
			},
		},
		{
			Name:        "users_self_update",
			Description: "Update the currently authenticated user's name or email.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":  propStr(""),
				"email": propStr(""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				upd := repo.UserUpdate{
					Name:  sc.User.Name,
					Email: sc.User.Email,
				}
				if n, ok := getString(args, "name"); ok {
					upd.Name = n
				}
				if e, ok := getString(args, "email"); ok {
					upd.Email = e
				}
				return env.Services.User.UpdateSelf(ctx, sc.UID, upd)
			},
		},
		{
			Name:        "users_self_delete",
			Description: "PERMANENTLY delete the currently authenticated user's account and all their data. Irreversible — only use when explicitly confirmed.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if env.Config.Demo {
					return nil, errors.New("deleting accounts is disabled in demo mode")
				}
				if err := env.Services.User.DeleteSelf(ctx, sc.UID); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": sc.UID.String()}, nil
			},
		},
		{
			Name:        "users_change_password",
			Description: "Change the currently authenticated user's password.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"current": propStr(""),
				"new":     propStr(""),
			}, "current", "new"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if env.Config.Demo {
					return nil, errors.New("changing passwords is disabled in demo mode")
				}
				current, _ := getString(args, "current")
				next, _ := getString(args, "new")
				if current == "" || next == "" {
					return nil, errors.New("current and new passwords are required")
				}
				if !env.Services.User.ChangePassword(sc, current, next) {
					return nil, errors.New("failed to change password: verify current password and password requirements")
				}
				return map[string]any{resUpdated: true}, nil
			},
		},
		{
			Name:        "users_register",
			Description: "Register a new Homebox user account using a group invitation token (see group_invitations_create).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"email":    propStr(""),
				"password": propStr(""),
				"token":    propStr("Group invitation token"),
			}, "name", "email", "password", "token"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := denyWorkloadIdentity(ctx); err != nil {
					return nil, err
				}
				if !env.Config.AllowLocalLogin {
					return nil, errors.New("local login is not enabled")
				}
				if attempt := env.Config.RegisterAttempt; attempt != nil {
					if err := attempt(ctx); err != nil {
						return nil, err
					}
				}
				var reg services.UserRegistration
				if err := decodeInto(args, &reg); err != nil {
					return nil, err
				}
				// An invitation is enough to join even when open registration is off.
				if !env.Config.AllowRegistration && reg.GroupToken == "" {
					return nil, errors.New("user registration is disabled on this instance")
				}
				return env.Services.User.RegisterUser(ctx, reg)
			},
		},
	}
}
