package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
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
	return detail.Raw, nil
}

func (h homeboxOAuthAuthenticator) SessionFromRequest(ctx context.Context, cookieToken string) (*oauth.SessionUser, bool) {
	if cookieToken == "" {
		return nil, false
	}
	usr, err := h.app.services.User.GetSelf(ctx, cookieToken)
	if err != nil {
		return nil, false
	}
	return &oauth.SessionUser{
		Email: usr.Email,
		Token: cookieToken,
	}, true
}

func (a *app) verifyMCPToken(ctx context.Context, rawToken string) (*mcp.AuthResult, error) {
	// 1. Session token
	usr, err := a.services.User.GetSelf(ctx, rawToken)
	if err == nil {
		return &mcp.AuthResult{User: &usr}, nil
	}
	if !ent.IsNotFound(err) {
		return nil, err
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
		Auth:     homeboxOAuthAuthenticator{app: a},
		Provider: provider,
	})

	env := &tools.Env{
		Services: a.services,
		Repos:    a.repos,
		Config: tools.Config{
			Readonly:           a.conf.MCP.Readonly,
			AppsEnabled:        a.conf.MCP.AppsEnabled,
			WebURL:             webURL,
			AppBase:            base,
			LabelBrandingText:  a.conf.MCP.LabelBrandingText,
			MaxBulkActionItems: a.conf.MCP.MaxBulkActionItems,
			AllowRegistration:  a.conf.Options.AllowRegistration,
			NotifierConfig:     &a.conf.Notifier,
		},
	}

	handler := mcp.BuildHTTPHandler(mcp.ServerOptions{
		Env:            env,
		OAuthProvider:  provider,
		TokenVerifier:  a.verifyMCPToken,
		AppBase:        base,
		BodyLimitBytes: a.conf.MCP.BodyLimitBytes,
		BaseURL:        a.mcpBaseURL,
	})

	r.Handle(oauth.ResourcePath(base), handler)
}
