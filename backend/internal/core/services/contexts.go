package services

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type contextKeys struct {
	name string
}

var (
	ContextUser      = &contextKeys{name: "User"}
	ContextUserToken = &contextKeys{name: "UserToken"}
	ContextTenant    = &contextKeys{name: "Tenant"}
	ContextAPIKey    = &contextKeys{name: "APIKey"}
)

type Context struct {
	context.Context

	// UID is a unique identifier for the acting user.
	UID uuid.UUID

	// GID is a unique identifier for the acting users group.
	GID uuid.UUID

	// User is the acting user.
	User *repo.UserOut
}

// NewContext is a helper function that returns the service context from the context.
// This extracts the users from the context and embeds it into the ServiceContext struct
func NewContext(ctx context.Context) Context {
	user := UseUserCtx(ctx)
	gid := UseTenantCtx(ctx)

	var uid uuid.UUID
	if user != nil {
		uid = user.ID
		if gid == uuid.Nil {
			gid = user.DefaultGroupID
		}
	}

	return Context{
		Context: ctx,
		UID:     uid,
		GID:     gid,
		User:    user,
	}
}

// SetUserCtx is a helper function that sets the ContextUser and ContextUserToken
// values within the context of a web request (or any context).
func SetUserCtx(ctx context.Context, user *repo.UserOut, token string) context.Context {
	ctx = context.WithValue(ctx, ContextUser, user)
	ctx = context.WithValue(ctx, ContextUserToken, token)
	return ctx
}

// UseUserCtx is a helper function that returns the user from the context.
func UseUserCtx(ctx context.Context) *repo.UserOut {
	if val := ctx.Value(ContextUser); val != nil {
		return val.(*repo.UserOut)
	}
	return nil
}

// UseTokenCtx is a helper function that returns the user token from the context.
func UseTokenCtx(ctx context.Context) string {
	if val := ctx.Value(ContextUserToken); val != nil {
		return val.(string)
	}
	return ""
}

// UseTenantCtx is a helper function that returns the tenant group ID from the context.
// Returns uuid.Nil if not set.
func UseTenantCtx(ctx context.Context) uuid.UUID {
	if val := ctx.Value(ContextTenant); val != nil {
		return val.(uuid.UUID)
	}
	return uuid.Nil
}

// SetTenantCtx is a helper function that sets the ContextTenant in the context.
func SetTenantCtx(ctx context.Context, tenantID uuid.UUID) context.Context {
	return context.WithValue(ctx, ContextTenant, tenantID)
}

// SetAPIKeyAuth marks the request context as authenticated via a static API
// key rather than a session token. Handlers that are session-specific (logout,
// refresh) consult this flag via IsAPIKeyAuth.
func SetAPIKeyAuth(ctx context.Context) context.Context {
	return context.WithValue(ctx, ContextAPIKey, true)
}

// IsAPIKeyAuth reports whether the current request was authenticated via a
// static API key.
func IsAPIKeyAuth(ctx context.Context) bool {
	v, _ := ctx.Value(ContextAPIKey).(bool)
	return v
}

// ContextWorkloadIdentity marks a request authenticated with a token issued
// by workload identity federation. Such requests also carry the API-key
// marker, so they get the same access as an API key, and are further refused
// on routes that manage credentials, sessions, the account, or collection
// membership.
var ContextWorkloadIdentity = &contextKeys{name: "WorkloadIdentity"}

// SetWorkloadIdentityAuth marks the request as authenticated through a
// federated credential. The ID of the credential is recorded for auditing.
func SetWorkloadIdentityAuth(ctx context.Context, credentialID uuid.UUID) context.Context {
	return context.WithValue(ctx, ContextWorkloadIdentity, credentialID)
}

// IsWorkloadIdentityAuth reports whether the request was authenticated with a
// token issued by workload identity federation.
func IsWorkloadIdentityAuth(ctx context.Context) bool {
	_, ok := ctx.Value(ContextWorkloadIdentity).(uuid.UUID)
	return ok
}
