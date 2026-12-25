package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var (
	stubAliceID = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	stubBobID   = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
)

type stubAuth struct {
	sessionEmail string
	sessionToken string
	sessionUID   uuid.UUID
	altEmail     string
	altToken     string
	altUID       uuid.UUID
}

func (s stubAuth) SessionFromRequest(_ context.Context, cookieToken string) (*SessionUser, bool) {
	if cookieToken != "" && cookieToken == s.sessionToken {
		uid := s.sessionUID
		if uid == uuid.Nil {
			uid = stubAliceID
		}
		return &SessionUser{UserID: uid, Email: s.sessionEmail, Token: s.sessionToken}, true
	}
	if cookieToken != "" && s.altToken != "" && cookieToken == s.altToken {
		uid := s.altUID
		if uid == uuid.Nil {
			uid = stubBobID
		}
		return &SessionUser{UserID: uid, Email: s.altEmail, Token: s.altToken}, true
	}
	return nil, false
}

func (s stubAuth) NewGrantSession(_ context.Context, cookieToken string) (string, error) {
	return "grant-" + cookieToken, nil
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

const (
	testPKCEVerifier  = "super-secret-pkce-verifier-string-at-least-43-bytes"
	testSessionCookie = "hb_session"
	testConsentKey    = "consentNonce"
	testClientIDKey   = "client_id"
	testCallbackURI   = "http://127.0.0.1:9999/cb"
)

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestSealOpenRoundTrip(t *testing.T) {
	key := DeriveKey("test-pepper-at-least-32-bytes-long-123456")
	ttl := int64(60)
	sealed := Seal(TokenAccess, map[string]any{"hb": "secret-session-token", "resource": "https://hb.example/mcp"}, key, &ttl)

	require.NotContains(t, sealed, "secret-session-token")

	got, ok := Open(TokenAccess, sealed, key)
	require.True(t, ok)
	require.Equal(t, "secret-session-token", got["hb"])

	_, ok = Open(TokenRefresh, sealed, key)
	require.False(t, ok)

	_, ok = Open(TokenAccess, sealed, DeriveKey("other-pepper-00000000000000000000000"))
	require.False(t, ok)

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

	verifier := testPKCEVerifier
	pending := PendingRequest{
		ClientID:            client.ClientID,
		RedirectURI:         "http://127.0.0.1:9999/callback",
		RedirectURISupplied: true,
		CodeChallenge:       pkceChallenge(verifier),
		Resource:            "http://localhost:7745/mcp",
		Scopes:              []string{ScopeInventoryWrite, ScopeAccountRead},
		State:               "xyz",
	}

	code := p.IssueCode(pending, "real-hb-session-token")

	// Omitted redirect_uri rejected when supplied at authorize.
	_, err = p.ExchangeAuthorizationCode(client, code, verifier, "", pending.Resource)
	require.Error(t, err)

	// Short verifier (<43 chars) rejected.
	_, err = p.ExchangeAuthorizationCode(client, code, "too-short-verifier", pending.RedirectURI, pending.Resource)
	require.Error(t, err)

	// Wrong verifier rejected.
	_, err = p.ExchangeAuthorizationCode(client, code, "wrong-verifier-that-is-still-long-enough-43-bytes", pending.RedirectURI, pending.Resource)
	require.Error(t, err)

	// Valid exchange succeeds.
	tok, err := p.ExchangeAuthorizationCode(client, code, verifier, pending.RedirectURI, pending.Resource)
	require.NoError(t, err)
	require.Equal(t, "Bearer", tok.TokenType)
	require.Equal(t, ScopeInventoryWrite+" "+ScopeAccountRead, tok.Scope)
	require.NotContains(t, tok.AccessToken, "real-hb-session-token")

	// Single-use code cannot be reused.
	_, err = p.ExchangeAuthorizationCode(client, code, verifier, pending.RedirectURI, pending.Resource)
	require.Error(t, err)

	info, err := p.VerifyAccessToken(tok.AccessToken, pending.Resource)
	require.NoError(t, err)
	require.Equal(t, "real-hb-session-token", info.HomeboxToken)
	require.Equal(t, []string{ScopeInventoryWrite, ScopeAccountRead}, info.Scopes)

	_, err = p.VerifyAccessToken(tok.AccessToken, "https://other.example/mcp")
	require.Error(t, err)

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

	_, err = ParseSelectedScopes(nil)
	require.Error(t, err)
	_, err = ParseSelectedScopes([]string{})
	require.Error(t, err)
	_, err = ParseSelectedScopes([]string{"inventory:read", "account:delete"})
	require.Error(t, err)
	_, err = ParseSelectedScopes([]string{"inventory:read inventory:write"})
	require.Error(t, err)
	_, err = ParseSelectedScopes([]string{""})
	require.Error(t, err)
	selected, err := ParseSelectedScopes([]string{ScopeNotifiersDelete, ScopeInventoryWrite, ScopeNotifiersDelete})
	require.NoError(t, err)
	require.Equal(t, []string{ScopeInventoryWrite, ScopeNotifiersDelete}, selected)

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
			c, err := req.Cookie(testSessionCookie)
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

	client, err := p.RegisterClient(ClientMetadata{RedirectURIs: []string{testCallbackURI}, ClientName: "Demo"})
	require.NoError(t, err)
	handle, binding := authorize(t, r, client.ClientID, nil)

	// Start OIDC sets intent cookie to handle and redirects to existing /api/v1/users/login/oidc
	rec = serve(r, http.MethodGet, "/mcp/oauth/oidc?request="+url.QueryEscape(handle), nil, binding)
	require.Equal(t, http.StatusFound, rec.Code)
	require.True(t, strings.HasPrefix(rec.Header().Get("Location"), "/api/v1/users/login/oidc?mcp_intent="))
	intent := findCookie(rec, IntentCookieName)
	require.NotNil(t, intent)
	require.Equal(t, handle, intent.Value)

	// Complete OIDC verifies binding + session and redirects to SPA with ?oauth_request=<handle>
	session := &http.Cookie{Name: testSessionCookie, Value: "hb-oidc-tok"}
	rec = serve(r, http.MethodGet, "/mcp/oauth/oidc/complete?request="+url.QueryEscape(handle), nil, binding, session)
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/?oauth_request="+url.QueryEscape(handle), rec.Header().Get("Location"))

	// SPA fetches metadata + scopes + account-bound consentNonce.
	rec = serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil, binding, session)
	require.Equal(t, http.StatusOK, rec.Code)
	var meta oauthRequestMeta
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &meta))
	require.Equal(t, "Demo", meta.ClientName)
	require.Equal(t, "127.0.0.1:9999", meta.RedirectHost)
	require.Equal(t, "alice@example.com", meta.SessionEmail)
	require.NotEmpty(t, meta.ConsentNonce)
	require.Equal(t, []oauthScopeItem{{Name: ScopeInventoryRead, Description: ScopeDescription(ScopeInventoryRead)}}, meta.Scopes)
	require.Len(t, meta.AvailableScopes, len(SupportedScopes()))
	for i, scope := range SupportedScopes() {
		require.Equal(t, oauthScopeItem{Name: scope, Description: ScopeDescription(scope)}, meta.AvailableScopes[i])
	}

	// Only explicit JSON consent with matching nonce issues the code.
	rec = serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", binding, session)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out oauthRedirectResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.True(t, strings.HasPrefix(out.RedirectURL, "http://127.0.0.1:9999/cb?"))
	require.Contains(t, out.RedirectURL, "code=")
	require.Contains(t, out.RedirectURL, "state=st1")
}

func TestRouterConsentScopeSelection(t *testing.T) {
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	r := chi.NewMux()
	MountRoutes(r, RouterOptions{
		AppBase:         "/",
		ResourceName:    "Homebox",
		AllowLocalLogin: true,
		BaseURL:         func(_ *http.Request) string { return "https://hb.example" },
		Provider:        p,
		ReadSessionCookie: func(req *http.Request) string {
			c, err := req.Cookie(testSessionCookie)
			if err != nil {
				return ""
			}
			return c.Value
		},
		Auth: stubAuth{sessionEmail: "alice@example.com", sessionToken: "hb-tok"},
	})

	client, err := p.RegisterClient(ClientMetadata{
		RedirectURIs:            []string{testCallbackURI},
		ClientName:              "ChatGPT",
		TokenEndpointAuthMethod: "none",
	})
	require.NoError(t, err)
	handle, binding := authorize(t, r, client.ClientID, nil)
	session := &http.Cookie{Name: testSessionCookie, Value: "hb-tok"}

	rec := serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil, binding, session)
	require.Equal(t, http.StatusOK, rec.Code)
	var meta oauthRequestMeta
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &meta))
	require.Len(t, meta.Scopes, 1)
	require.Equal(t, ScopeInventoryRead, meta.Scopes[0].Name)
	require.Len(t, meta.AvailableScopes, len(SupportedScopes()))

	// Empty scopes array is rejected without consuming the pending request.
	rec = serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{
		string(TokenRequest): handle,
		testConsentKey:       meta.ConsentNonce,
		"scopes":             []string{},
	}, "https://hb.example", binding, session)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"invalid_scope"`)

	// Unsupported scope is rejected without consuming the pending request.
	rec = serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{
		string(TokenRequest): handle,
		testConsentKey:       meta.ConsentNonce,
		"scopes":             []string{ScopeInventoryRead, "account:delete"},
	}, "https://hb.example", binding, session)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"invalid_scope"`)

	// Unauthenticated consent returns 401 before scope validation leaks errors.
	rec = serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{
		string(TokenRequest): handle,
		testConsentKey:       meta.ConsentNonce,
		"scopes":             []string{"account:delete"},
	}, "https://hb.example", binding)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Valid expanded selection succeeds and persists through token exchange + refresh.
	rec = serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{
		string(TokenRequest): handle,
		testConsentKey:       meta.ConsentNonce,
		"scopes":             []string{ScopeNotifiersDelete, ScopeInventoryDelete, ScopeAccountWrite, ScopeGroupsDelete},
	}, "https://hb.example", binding, session)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out oauthRedirectResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	parsed, err := url.Parse(out.RedirectURL)
	require.NoError(t, err)
	code := parsed.Query().Get("code")
	require.NotEmpty(t, code)

	tokRec := serve(r, http.MethodPost, "/mcp/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {testPKCEVerifier},
		testClientIDKey: {client.ClientID},
		"redirect_uri":  {testCallbackURI},
	})
	require.Equal(t, http.StatusOK, tokRec.Code, tokRec.Body.String())
	var tok TokenResponse
	require.NoError(t, json.Unmarshal(tokRec.Body.Bytes(), &tok))
	expected := strings.Join([]string{ScopeInventoryDelete, ScopeAccountWrite, ScopeGroupsDelete, ScopeNotifiersDelete}, " ")
	require.Equal(t, expected, tok.Scope)

	refRec := serve(r, http.MethodPost, "/mcp/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		testClientIDKey: {client.ClientID},
	})
	require.Equal(t, http.StatusOK, refRec.Code, refRec.Body.String())
	var refTok TokenResponse
	require.NoError(t, json.Unmarshal(refRec.Body.Bytes(), &refTok))
	require.Equal(t, expected, refTok.Scope)
}
