package tools

import (
	"context"
	"errors"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
)

var (
	errUnauthenticated  = errors.New("authentication required")
	errWorkloadDenied   = errors.New("this action is not available to workload identity tokens")
)

func authContext(ctx context.Context) (services.Context, error) {
	sc := services.NewContext(ctx)
	if sc.User == nil {
		return services.Context{}, errUnauthenticated
	}
	return sc, nil
}

// denyWorkloadIdentity matches mwDenyWorkloadIdentity on REST account routes.
func denyWorkloadIdentity(ctx context.Context) (services.Context, error) {
	sc, err := authContext(ctx)
	if err != nil {
		return services.Context{}, err
	}
	if services.IsWorkloadIdentityAuth(ctx) {
		return services.Context{}, errWorkloadDenied
	}
	return sc, nil
}

// requireGroupOwner matches mwGroupOwner on REST collection-admin routes and
// also denies workload identity tokens (matching accountOwnerMW).
func requireGroupOwner(ctx context.Context, env *Env) (services.Context, error) {
	sc, err := denyWorkloadIdentity(ctx)
	if err != nil {
		return services.Context{}, err
	}
	isOwner, err := env.Repos.Groups.IsOwnerOf(ctx, sc.UID, sc.GID)
	if err != nil {
		return services.Context{}, err
	}
	if !isOwner {
		return services.Context{}, services.ErrNotGroupOwner
	}
	return sc, nil
}
