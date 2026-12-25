package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

type stubAuth struct {
	sessionEmail string
	sessionToken string
}

func (s stubAuth) Login(_ context.Context, email, password string) (string, error) {
	if email == s.sessionEmail && password == "correct" {
		return s.sessionToken, nil
	}
	return "", errors.New("invalid login")
}

func (s stubAuth) SessionFromRequest(_ context.Context, cookieToken string) (*SessionUser, bool) {
	if cookieToken != "" && cookieToken == s.sessionToken {
		return &SessionUser{Email: s.sessionEmail, Token: s.sessionToken}, true
	}
	return nil, false
}

func (s stubAuth) NewGrantSession(_ context.Context, _ string) (string, error) {
	return "grant-" + s.sessionToken, nil
}

func (s stubAuth) RenewSession(_ context.Context, token string) (bool, error) {
	switch token {
	case "dead":
		return false, nil
	case "broken":
		return false, errors.New("database is down")
	}
	return true, nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestSealOpenRoundTrip(t *testing.T) {
	key := DeriveKey("test-pepper-at-least-32-bytes-long-123456")
	ttl := int64(60)
	sealed := Seal(TokenAccess, map[string]any{"hb": "secret-session-token", "resource": "https://hb.example/mcp"}, key, &ttl)

	// Must not leak the plaintext session token.
	require.NotContains(t, sealed, "secret-session-token")

	// Valid decrypt.
	got, ok := Open(TokenAccess, sealed, key)
	require.True(t, ok)
	require.Equal(t, "secret-session-token", got["hb"])

	// Wrong token type rejected.
	_, ok = Open(TokenRefresh, sealed, key)
	require.False(t, ok)

	// Wrong key rejected.
	_, ok = Open(TokenAccess, sealed, DeriveKey("other-pepper-00000000000000000000000"))
	require.False(t, ok)

	// Expired token rejected.
	negTTL := int64(-10)
	expired := Seal(TokenAccess, map[string]any{"hb": "tok"}, key, &negTTL)
	_, ok = Open(TokenAccess, expired, key)
	require.False(t, ok)
}

func TestProviderCodeExchangeAndRefresh(t *testing.T) {
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	client, err := p.RegisterClient(ClientMetadata{
		RedirectURIs: []string{"http://127.0.0.1:9999/callback"},
		ClientName:   "Test MCP Client",
	})
	require.NoError(t, err)

	verifier := "super-secret-pkce-verifier-string"
	pending := PendingRequest{
		ClientID:      client.ClientID,
		RedirectURI:   "http://127.0.0.1:9999/callback",
		CodeChallenge: pkceChallenge(verifier),
		Resource:      "http://localhost:7745/mcp",
		Scopes:        []string{ScopeInventoryWrite, ScopeAccountRead},
		State:         "xyz",
	}

	code := p.IssueCode(pending, "real-hb-session-token")

	// Bad verifier rejected without consuming code? (We verify rejected first.)
	_, err = p.ExchangeAuthorizationCode(client, code, "wrong-verifier", pending.RedirectURI, pending.Resource)
	require.Error(t, err)

	// Valid exchange returns sealed access + refresh tokens bound to hb session token.
	tok, err := p.ExchangeAuthorizationCode(client, code, verifier, pending.RedirectURI, pending.Resource)
	require.NoError(t, err)
	require.Equal(t, "Bearer", tok.TokenType)
	require.Equal(t, ScopeInventoryWrite+" "+ScopeAccountRead, tok.Scope)
	require.NotContains(t, tok.AccessToken, "real-hb-session-token")

	// Single-use code cannot be reused.
	_, err = p.ExchangeAuthorizationCode(client, code, verifier, pending.RedirectURI, pending.Resource)
	require.Error(t, err)

	// VerifyAccessToken unseals the Homebox token and enforces resource match.
	info, err := p.VerifyAccessToken(tok.AccessToken, pending.Resource)
	require.NoError(t, err)
	require.Equal(t, "real-hb-session-token", info.HomeboxToken)
	require.Equal(t, []string{ScopeInventoryWrite, ScopeAccountRead}, info.Scopes)

	_, err = p.VerifyAccessToken(tok.AccessToken, "https://other.example/mcp")
	require.Error(t, err)

	// Refresh mints a new access token carrying the same Homebox session token.
	refreshed, err := p.ExchangeRefreshToken(client, tok.RefreshToken, pending.Resource)
	require.NoError(t, err)
	info2, err := p.VerifyAccessToken(refreshed.AccessToken, pending.Resource)
	require.NoError(t, err)
	require.Equal(t, "real-hb-session-token", info2.HomeboxToken)
	require.Equal(t, info.Scopes, info2.Scopes)
}

func TestOAuthScopesRejectUnknownOrMissingClaims(t *testing.T) {
	defaults, err := ParseRequestedScopes("")
	require.NoError(t, err)
	require.Equal(t, []string{ScopeInventoryRead}, defaults)

	_, err = ParseRequestedScopes("inventory:read account:delete")
	require.Error(t, err)

	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	ttl := int64(60)
	legacy := Seal(TokenAccess, map[string]any{
		"client": "client", "resource": "https://hb.example/mcp", "hb": "session",
	}, p.Key, &ttl)
	_, err = p.VerifyAccessToken(legacy, "https://hb.example/mcp")
	require.Error(t, err)
}

func TestRouterDiscoveryAndOIDCIntent(t *testing.T) {
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	r := chi.NewMux()
	MountRoutes(r, RouterOptions{
		AppBase:         "/",
		ResourceName:    "Homebox",
		AllowLocalLogin: true,
		OIDCEnabled:     true,
		OIDCButtonText:  "Sign in with SSO",
		BaseURL:         func(_ *http.Request) string { return "https://hb.example" },
		Provider:        p,
		ReadSessionCookie: func(req *http.Request) string {
			c, err := req.Cookie("hb_session")
			if err != nil {
				return ""
			}
			return c.Value
		},
		Auth: stubAuth{sessionEmail: "alice@example.com", sessionToken: "hb-oidc-tok"},
	})

	// RFC 9728 metadata
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"resource":"https://hb.example/mcp"`)

	// RFC 8414 metadata points to /mcp/oauth/*
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"authorization_endpoint":"https://hb.example/mcp/oauth/authorize"`)
	require.Contains(t, rec.Body.String(), `"token_endpoint":"https://hb.example/mcp/oauth/token"`)
	require.Contains(t, rec.Body.String(), `"registration_endpoint":"https://hb.example/mcp/oauth/register"`)
	require.Contains(t, rec.Body.String(), `"scopes_supported"`)
	require.Contains(t, rec.Body.String(), ScopeAccountWrite)
	require.NotContains(t, rec.Body.String(), "account:delete")

	// Register client
	rec = httptest.NewRecorder()
	regReq := httptest.NewRequest(http.MethodPost, "/mcp/oauth/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:9999/cb"],"client_name":"Demo"}`))
	r.ServeHTTP(rec, regReq)
	require.Equal(t, http.StatusCreated, rec.Code)

	client, err := p.RegisterClient(ClientMetadata{RedirectURIs: []string{"http://127.0.0.1:9999/cb"}, ClientName: "Demo"})
	require.NoError(t, err)
	signed, binding := authorize(t, r, client.ClientID, nil)

	// Start OIDC sets intent cookie and redirects to existing /api/v1/users/login/oidc
	rec = serve(r, http.MethodGet, "/mcp/oauth/oidc?request="+url.QueryEscape(signed), nil, binding)
	require.Equal(t, http.StatusFound, rec.Code)
	require.True(t, strings.HasPrefix(rec.Header().Get("Location"), "/api/v1/users/login/oidc?mcp_intent="))
	intent := findCookie(rec, IntentCookieName)
	require.NotNil(t, intent)

	// Complete OIDC never issues a code: it consumes the intent cookie and asks
	// the signed-in user for consent.
	session := &http.Cookie{Name: "hb_session", Value: "hb-oidc-tok"}
	rec = serve(r, http.MethodGet, "/mcp/oauth/oidc/complete", nil, binding, intent, session)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Header().Get("Location"))
	body := rec.Body.String()
	require.Contains(t, body, "Authorize as alice@example.com")
	require.Contains(t, body, "Demo")
	require.Contains(t, body, "127.0.0.1:9999")
	require.Contains(t, body, ScopeInventoryRead)
	require.Contains(t, body, ScopeDescription(ScopeInventoryRead))
	require.Contains(t, body, "cannot delete your Homebox account")

	// Only the consent submission issues the code.
	rec = serve(r, http.MethodPost, "/mcp/oauth/consent", url.Values{formRequest: {hiddenRequest(t, body)}}, binding, session)
	require.Equal(t, http.StatusFound, rec.Code)
	loc := rec.Header().Get("Location")
	require.True(t, strings.HasPrefix(loc, "http://127.0.0.1:9999/cb?"))
	require.Contains(t, loc, "code=")
	require.Contains(t, loc, "state=st1")
}
