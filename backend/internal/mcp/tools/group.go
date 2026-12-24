package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func groupTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "group_get",
			Description: "Get details of the current group/collection.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.GroupByID(ctx, sc.GID)
			},
		},
		{
			Name:        "group_list_all",
			Description: "List all groups/collections accessible to the current user.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.GetAllGroups(ctx, sc.UID)
			},
		},
		{
			Name:        "group_create",
			Description: "Create a new group/collection owned by the current user.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name": propStr(""),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				name, _ := getString(args, "name")
				return env.Services.Group.CreateGroup(sc, name)
			},
		},
		{
			Name:        "group_update",
			Description: "Update the current group's name or currency (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"currency": propStr(""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				existing, err := env.Repos.Groups.GroupByID(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				upd := repo.GroupUpdate{
					Name:     existing.Name,
					Currency: existing.Currency,
				}
				if n, ok := getString(args, "name"); ok {
					upd.Name = n
				}
				if c, ok := getString(args, "currency"); ok {
					if !env.Services.Currencies.IsSupported(c) {
						return nil, fmt.Errorf("currency %q is not supported", c)
					}
					upd.Currency = c
				}
				return env.Services.Group.UpdateGroup(sc, upd)
			},
		},
		{
			Name:        "group_delete",
			Description: "PERMANENTLY delete the current group/collection (owner only).",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.EnsureCanDeleteGroup(sc); err != nil {
					return nil, err
				}
				if err := env.Services.Group.DeleteGroup(sc); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": sc.GID.String()}, nil
			},
		},
		{
			Name:        "group_statistics",
			Description: "Get summary statistics for the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsGroup(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_locations",
			Description: "Get total item value grouped by location (uses estimatedMarketValue when present, otherwise purchasePrice).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsLocationsByPurchasePrice(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_tags",
			Description: "Get total item value grouped by tag (uses estimatedMarketValue when present, otherwise purchasePrice).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsTagsByPurchasePrice(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_purchase_price",
			Description: "Get item value over time statistics (uses estimatedMarketValue when present, otherwise purchasePrice).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"start": propStr("Optional RFC3339 or YYYY-MM-DD start date"),
				"end":   propStr("Optional RFC3339 or YYYY-MM-DD end date"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				// Same defaults as GET /groups/statistics/purchase-price.
				start, err := timeArg(args, "start", time.Now().AddDate(0, -1, 0))
				if err != nil {
					return nil, err
				}
				end, err := timeArg(args, "end", time.Now())
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsPurchasePrice(ctx, sc.GID, start, end)
			},
		},
		{
			Name:        "group_member_remove",
			Description: "Remove a member from the current group (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"userId": propSafeID(""),
			}, "userId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				uid, err := requireUUID(args, "userId")
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.RemoveMember(sc, uid); err != nil {
					return nil, err
				}
				return map[string]any{"removed": true, "userId": uid.String()}, nil
			},
		},
		{
			Name:        "group_invitations_list",
			Description: "List invitations for the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.InvitationGetAll(ctx, sc.GID)
			},
		},
		{
			Name:        "group_invitations_create",
			Description: "Create a group invitation token (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"uses":      propInt("Number of allowed uses", intPtr(1), intPtr(100)),
				"expiresAt": propStr("Optional RFC3339 expiration timestamp (defaults to 24 hours)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				uses := 1
				if u, ok := getInt(args, "uses"); ok && u > 0 {
					uses = min(u, 100)
				}
				expiresAt, err := timeArg(args, "expiresAt", time.Now().Add(24*time.Hour))
				if err != nil {
					return nil, err
				}
				inv, rawToken, err := env.Services.Group.NewInvitation(sc, uses, expiresAt)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"invitation": inv,
					"token":      rawToken,
				}, nil
			},
		},
		{
			Name:        "group_invitations_delete",
			Description: "Delete a group invitation by ID (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.DeleteInvitation(sc, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "group_invitations_accept",
			Description: "Accept a group invitation token as the current user.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"token": propStr(""),
			}, "token"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				token, _ := getString(args, "token")
				return env.Services.Group.AcceptInvitation(sc, token)
			},
		},
	}
}
