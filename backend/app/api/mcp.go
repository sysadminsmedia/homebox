package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

type homeboxOAuthAuthenticator struct {
	app *app
}

func (h homeboxOAuthAuthenticator) Login(ctx context.Context, email, password string) (string, error) {
	detail, err := h.app.services.User.Login(ctx, email, password, true)
	if err != nil {
		return "", err
	}
	// The session just created is the grant's own. Drop the unused attachment
	// token and let the session outlive the refresh token.
	if err := h.app.repos.AuthTokens.DeleteToken(ctx, hasher.HashToken(detail.AttachmentToken)); err != nil {
		log.Warn().Err(err).Msg("failed to delete unused MCP attachment token")
	}
	if _, err := h.RenewSession(ctx, detail.Raw); err != nil {
		return "", err
	}
	return detail.Raw, nil
}

func (h homeboxOAuthAuthenticator) NewGrantSession(ctx context.Context, cookieToken string) (string, error) {
	usr, err := h.app.services.User.GetSelf(ctx, cookieToken)
	if err != nil {
		return "", err
	}
	token := hasher.GenerateToken()
	_, err = h.app.repos.AuthTokens.CreateToken(ctx, repo.UserAuthTokenCreate{
		UserID:    usr.ID,
		TokenHash: token.Hash,
		ExpiresAt: time.Now().Add(oauth.GrantSessionTTL),
	}, authroles.RoleUser)
	if err != nil {
		return "", err
	}
	return token.Raw, nil
}

func (h homeboxOAuthAuthenticator) RenewSession(ctx context.Context, token string) (bool, error) {
	_, ok, err := h.app.userSession(ctx, token)
	if err != nil || !ok {
		return false, err
	}
	return h.app.repos.AuthTokens.ExtendToken(ctx, hasher.HashToken(token), time.Now().Add(oauth.GrantSessionTTL))
}

func (h homeboxOAuthAuthenticator) SessionFromRequest(ctx context.Context, cookieToken string) (*oauth.SessionUser, bool) {
	if cookieToken == "" {
		return nil, false
	}
	usr, ok, err := h.app.userSession(ctx, cookieToken)
	if err != nil || !ok {
		return nil, false
	}
	return &oauth.SessionUser{
		Email: usr.Email,
		Token: cookieToken,
	}, true
}

// userSession resolves a full session token. It reports false for unknown or
// expired tokens and for attachment-scoped ones, which travel in URLs and a
// script-readable cookie and must grant nothing beyond reading attachments.
func (a *app) userSession(ctx context.Context, rawToken string) (repo.UserOut, bool, error) {
	usr, err := a.services.User.GetSelf(ctx, rawToken)
	if err != nil {
		if ent.IsNotFound(err) {
			err = nil
		}
		return repo.UserOut{}, false, err
	}
	roles, err := a.repos.AuthTokens.GetRoles(ctx, rawToken)
	if err != nil {
		return repo.UserOut{}, false, err
	}
	if !roles.Contains(authroles.RoleUser.String()) {
		return repo.UserOut{}, false, nil
	}
	return usr, true, nil
}

func (a *app) verifyMCPToken(ctx context.Context, rawToken string) (*mcp.AuthResult, error) {
	// 1. Session token
	usr, ok, err := a.userSession(ctx, rawToken)
	if err != nil {
		return nil, err
	}
	if ok {
		return &mcp.AuthResult{User: &usr}, nil
	}

	// 2. Workload identity federation token
	if strings.HasPrefix(rawToken, hasher.FederatedTokenPrefix) {
		fedUsr, credID, fedErr := a.repos.FederatedCreds.GetUserFromToken(ctx, hasher.HashAPIKey(rawToken))
		if fedErr != nil {
			if ent.IsNotFound(fedErr) {
				return nil, nil
			}
			return nil, fedErr
		}
		return &mcp.AuthResult{
			User:            &fedUsr,
			IsAPIKey:        true,
			FederatedCredID: credID,
		}, nil
	}

	// 3. Static API key
	keyUsr, keyID, keyErr := a.repos.APIKeys.GetUserFromToken(ctx, hasher.HashAPIKey(rawToken))
	if keyErr != nil {
		if ent.IsNotFound(keyErr) {
			return nil, nil
		}
		return nil, keyErr
	}
	if touchErr := a.repos.APIKeys.TouchLastUsed(ctx, keyID, time.Now()); touchErr != nil {
		log.Warn().Err(touchErr).Str("api_key.id", keyID.String()).Msg("failed to update api key last_used_at")
	}
	return &mcp.AuthResult{
		User:     &keyUsr,
		IsAPIKey: true,
	}, nil
}

func (a *app) mcpBaseURL(r *http.Request) string {
	if raw := strings.TrimSpace(a.conf.MCP.PublicURL); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return strings.TrimRight(v1.SecureBaseURL(r, &a.conf.Options), "/")
}

func (a *app) mcpIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if a.conf.Options.TrustProxy {
		return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	}
	return false
}

func (a *app) mountMCPRoutes(r *chi.Mux) {
	if !a.conf.MCP.Enabled {
		return
	}

	base := a.conf.Web.AppBase
	webURL := strings.TrimRight(a.conf.MCP.PublicURL, "/")
	if webURL == "" {
		webURL = strings.TrimRight(a.conf.Options.Hostname, "/")
	}
	if webURL != "" && !strings.Contains(webURL, "://") {
		webURL = "https://" + webURL
	}

	provider := oauth.NewProvider(a.conf.Auth.APIKeyPepper)

	oauth.MountRoutes(r, oauth.RouterOptions{
		AppBase:          base,
		ResourceName:     "Homebox",
		AllowLocalLogin:  a.conf.Options.AllowLocalLogin,
		OIDCEnabled:      a.conf.OIDC.Enabled,
		OIDCAutoRedirect: a.conf.OIDC.AutoRedirect,
		OIDCButtonText:   a.conf.OIDC.ButtonText,
		BaseURL:          a.mcpBaseURL,
		IsSecure:         a.mcpIsSecure,
		ReadSessionCookie: func(req *http.Request) string {
			cookies, err := v1.GetCookies(req)
			if err != nil || cookies == nil {
				return ""
			}
			return cookies.Token
		},
		ClientIP:     a.mcpClientIP,
		ReserveLogin: a.mcpReserveLogin,
		Auth:         homeboxOAuthAuthenticator{app: a},
		Provider:     provider,
	})

	env := &tools.Env{
		Services: a.services,
		Repos:    a.repos,
		Config: tools.Config{
			Readonly:               a.conf.MCP.Readonly,
			AppsEnabled:            a.conf.MCP.AppsEnabled,
			WebURL:                 webURL,
			AppBase:                base,
			LabelBrandingText:      a.conf.MCP.LabelBrandingText,
			MaxBulkActionItems:     a.conf.MCP.MaxBulkActionItems,
			CodemodeTimeoutSeconds: a.conf.MCP.CodemodeTimeoutSeconds,
			CodemodeMaxCalls:       a.conf.MCP.CodemodeMaxCalls,
			CodemodeMaxLogBytes:    a.conf.MCP.CodemodeMaxLogBytes,
			CodemodeMaxResultBytes: a.conf.MCP.CodemodeMaxResultBytes,
			AllowRegistration:      a.conf.Options.AllowRegistration,
			AllowLocalLogin:        a.conf.Options.AllowLocalLogin,
			Demo:                   a.conf.Demo,
			NotifierConfig:         &a.conf.Notifier,

			RegisterAttempt:     a.mcpRegisterAttempt,
			NotifierTestAttempt: a.mcpNotifierTestAttempt,
		},
	}

	handler := mcp.BuildHTTPHandler(mcp.ServerOptions{
		Env:            env,
		OAuthProvider:  provider,
		TokenVerifier:  a.verifyMCPToken,
		AppBase:        base,
		BodyLimitBytes: a.conf.MCP.BodyLimitBytes,
		BaseURL:        a.mcpBaseURL,
		IsSecure:       a.mcpIsSecure,
	})

	r.Handle(oauth.ResourcePath(base), http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := context.WithValue(req.Context(), mcpClientIPKey{}, a.mcpClientIP(req))
		handler.ServeHTTP(w, req.WithContext(ctx))
	}))
}

type mcpClientIPKey struct{}

func (a *app) mcpClientIP(r *http.Request) string {
	return extractClientIP(r, a.conf.Options.TrustProxy)
}

// mcpReserveLogin counts an MCP sign-in against the same budget as the REST
// login route. The attempt is recorded as a failure up front, so concurrent
// guesses cannot all pass, and cleared again on success.
func (a *app) mcpReserveLogin(r *http.Request) (func(bool), time.Duration, bool) {
	limiter := a.authLimiter
	if limiter == nil || !limiter.cfg.Enabled {
		return func(bool) {}, 0, true
	}
	key := a.mcpClientIP(r) + "|" + strings.TrimRight(a.conf.Web.AppBase, "/") + prefix + "/v1/users/login"
	now := limiter.nowFn()
	if retryAfter, allowed := limiter.reserve(key, now); !allowed {
		return nil, retryAfter, false
	}
	return func(success bool) {
		if success {
			limiter.record(key, now, true)
		}
	}, 0, true
}

func (a *app) mcpRegisterAttempt(ctx context.Context) error {
	if a.registerLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return nil
	}
	ip, _ := ctx.Value(mcpClientIPKey{}).(string)
	if !a.registerLimiter.allow(ip) {
		return errors.New("rate limit exceeded")
	}
	return nil
}

func (a *app) mcpNotifierTestAttempt(ctx context.Context) error {
	if a.notifierTestLimiter == nil {
		return nil
	}
	ip, _ := ctx.Value(mcpClientIPKey{}).(string)
	if !a.notifierTestLimiter.allow(ip) {
		return errors.New("rate limit exceeded")
	}
	return nil
}
