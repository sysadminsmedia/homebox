package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// ErrForbidden is returned (wrapped in a 403 request error) when the acting
// user lacks a permission.
var ErrForbidden = errors.New("you do not have permission to perform this action")

var (
	contextCollectionPerms = &contextKeys{name: "CollectionPermissions"}
	contextGlobalPerms     = &contextKeys{name: "GlobalPermissions"}
)

// SetCollectionPermsCtx stores the resolved permissions of the acting user in
// the tenant collection. mwTenant sets it once per request.
func SetCollectionPermsCtx(ctx context.Context, s permissions.Set) context.Context {
	return context.WithValue(ctx, contextCollectionPerms, s)
}

// UseCollectionPermsCtx returns the permissions stored by SetCollectionPermsCtx.
func UseCollectionPermsCtx(ctx context.Context) (permissions.Set, bool) {
	s, ok := ctx.Value(contextCollectionPerms).(permissions.Set)
	return s, ok
}

// SetGlobalPermsCtx caches the acting user's global permissions.
func SetGlobalPermsCtx(ctx context.Context, s permissions.Set) context.Context {
	return context.WithValue(ctx, contextGlobalPerms, s)
}

// UseGlobalPermsCtx returns the permissions stored by SetGlobalPermsCtx.
func UseGlobalPermsCtx(ctx context.Context) (permissions.Set, bool) {
	s, ok := ctx.Value(contextGlobalPerms).(permissions.Set)
	return s, ok
}

// Forbidden builds the 403 error for missing permissions.
func Forbidden(missing ...permissions.Permission) error {
	if len(missing) == 0 {
		return validate.NewRequestError(ErrForbidden, http.StatusForbidden)
	}
	keys := make([]string, len(missing))
	for i, p := range missing {
		keys[i] = string(p)
	}
	return validate.NewRequestError(fmt.Errorf("%w (requires %s)", ErrForbidden, strings.Join(keys, ", ")), http.StatusForbidden)
}

// AuthzService resolves and checks permissions.
type AuthzService struct {
	repos *repo.AllRepos
}

// GlobalPermissions returns the user's global permissions (cached per request).
func (svc *AuthzService) GlobalPermissions(ctx context.Context, uid uuid.UUID) (permissions.Set, error) {
	if s, ok := UseGlobalPermsCtx(ctx); ok {
		return s, nil
	}
	return svc.repos.Roles.GlobalPermissions(ctx, uid)
}

// CollectionPermissions returns the user's permissions in gid. When gid is
// the tenant of the request the value cached by the middleware is used.
func (svc *AuthzService) CollectionPermissions(ctx context.Context, uid, gid uuid.UUID) (permissions.Set, error) {
	if gid == uuid.Nil {
		return permissions.Set{}, nil
	}
	if UseTenantCtx(ctx) == gid {
		if s, ok := UseCollectionPermsCtx(ctx); ok {
			return s, nil
		}
	}
	return svc.repos.Roles.CollectionPermissions(ctx, uid, gid)
}

// RequireGlobal fails with 403 unless the acting user holds every p globally.
func (svc *AuthzService) RequireGlobal(ctx Context, ps ...permissions.Permission) error {
	if ctx.UID == uuid.Nil {
		return Forbidden(ps...)
	}
	s, err := svc.GlobalPermissions(ctx.Context, ctx.UID)
	if err != nil {
		return err
	}
	if !s.Has(ps...) {
		return Forbidden(missingOf(s, ps)...)
	}
	return nil
}

// RequireCollection fails with 403 unless the acting user holds every p in
// the tenant collection.
func (svc *AuthzService) RequireCollection(ctx Context, ps ...permissions.Permission) error {
	if ctx.UID == uuid.Nil || ctx.GID == uuid.Nil {
		return Forbidden(ps...)
	}
	s, err := svc.CollectionPermissions(ctx.Context, ctx.UID, ctx.GID)
	if err != nil {
		return err
	}
	if !s.Has(ps...) {
		return Forbidden(missingOf(s, ps)...)
	}
	return nil
}

// AccessibleCollections returns the collections the user may open, with the
// permissions they hold there.
func (svc *AuthzService) AccessibleCollections(ctx context.Context, uid uuid.UUID) (map[uuid.UUID]permissions.Set, error) {
	all, err := svc.repos.Roles.CollectionPermissionsAll(ctx, uid)
	if err != nil {
		return nil, err
	}
	for gid, s := range all {
		if !s.Has(permissions.CollectionView) {
			delete(all, gid)
		}
	}
	return all, nil
}

// requireCanGrantRole checks that holder may hand out role: every permission
// of the role in scope must already be in holder.
func requireCanGrantRole(holder permissions.Set, role repo.RoleOut, scope permissions.Scope) error {
	want := permissions.FromStrings(role.Permissions)
	if scope != "" {
		want = want.Filter(scope)
	}
	if missing := holder.Missing(want); len(missing) > 0 {
		return validate.NewRequestError(
			fmt.Errorf("%w: you cannot grant permissions you do not hold yourself (%s)", ErrForbidden, strings.Join(missing, ", ")),
			http.StatusForbidden,
		)
	}
	return nil
}

func missingOf(s permissions.Set, ps []permissions.Permission) []permissions.Permission {
	var out []permissions.Permission
	for _, p := range ps {
		if !s.Has(p) {
			out = append(out, p)
		}
	}
	return out
}
