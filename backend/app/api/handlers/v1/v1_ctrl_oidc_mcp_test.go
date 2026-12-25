package v1

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers/oidcfake"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

// loginWithIntent runs a login through HandleOIDCLogin and the callback in a
// browser holding cookies, applying cookie changes made along the way.
func (h *oidcLinkHarness) loginWithIntent(t *testing.T, startURL string, cookies map[string]string) string {
	t.Helper()
	jar := func(req *http.Request) *http.Request {
		for name, value := range cookies {
			req.AddCookie(&http.Cookie{Name: name, Value: value})
		}
		return req
	}
	apply := func(rec *httptest.ResponseRecorder) {
		for _, c := range rec.Result().Cookies() {
			if c.MaxAge < 0 || c.Value == "" {
				delete(cookies, c.Name)
			} else {
				cookies[c.Name] = c.Value
			}
		}
	}

	start := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCLogin()(start, jar(httptest.NewRequest(http.MethodGet, startURL, nil))))
	apply(start)
	u, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	h.idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get("nonce") })

	rec := httptest.NewRecorder()
	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(u.Query().Get("state")), nil)
	require.NoError(t, h.ctrl.HandleOIDCCallback()(rec, jar(cb)))
	return rec.Header().Get("Location")
}

func TestOIDCLogin_McpIntent(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, aliceTok := h.newUser(t, "mcp-intent@example.com")
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject = uuid.NewString() })
	require.Equal(t, "/profile?oidc_linked=1", h.callback(t, alice.ID, aliceTok))

	p := oauth.NewProvider("test-pepper-at-least-32-bytes-long-123456")
	rec := httptest.NewRecorder()
	mcpStart := oauthOIDCStart(t, p, rec)
	intent := map[string]string{}
	for _, c := range rec.Result().Cookies() {
		intent[c.Name] = c.Value
	}
	handle := intent[oauth.IntentCookieName]
	require.NotEmpty(t, handle)
	copyOf := func() map[string]string {
		out := map[string]string{}
		for k, v := range intent {
			out[k] = v
		}
		return out
	}

	h.ctrl.config.MCP.Enabled = true
	loc := h.loginWithIntent(t, "http://homebox.test"+mcpStart, copyOf())
	assert.Equal(t, "/mcp/oauth/oidc/complete?request="+url.QueryEscape(handle), loc)

	// A leftover intent cookie does not hijack an ordinary login.
	assert.Equal(t, "/home", h.loginWithIntent(t, "http://homebox.test/api/v1/users/login/oidc", copyOf()))

	// Nor is it honoured when MCP is disabled.
	h.ctrl.config.MCP.Enabled = false
	assert.Equal(t, "/home", h.loginWithIntent(t, "http://homebox.test"+mcpStart, copyOf()))
}

func TestOIDCLogin_StaleCallbackPreservesNewerTransactionAndRoutesMCPError(t *testing.T) {
	h := newOIDCLinkHarness(t)
	h.ctrl.config.MCP.Enabled = true
	p := oauth.NewProvider("test-pepper-at-least-32-bytes-long-123456")
	rec := httptest.NewRecorder()
	mcpStart := oauthOIDCStart(t, p, rec)

	cookies := map[string]string{}
	for _, c := range rec.Result().Cookies() {
		cookies[c.Name] = c.Value
	}
	jar := func(req *http.Request) *http.Request {
		for k, v := range cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		return req
	}
	start := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCLogin()(start, jar(httptest.NewRequest(http.MethodGet, "http://homebox.test"+mcpStart, nil))))
	for _, c := range start.Result().Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(cookies, c.Name)
		} else {
			cookies[c.Name] = c.Value
		}
	}
	u, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	activeState := u.Query().Get("state")
	require.Contains(t, cookies[oauth.IntentCookieName], ".")

	// A stale callback with wrong state and ?error=access_denied must NOT clear cookies.
	stale := httptest.NewRecorder()
	staleCB := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?state=stale-state&error=access_denied", nil)
	require.NoError(t, h.ctrl.HandleOIDCCallback()(stale, jar(staleCB)))
	assert.Equal(t, "/?oidc_error=oidc_security_error", stale.Header().Get("Location"))
	for _, c := range stale.Result().Cookies() {
		assert.NotEqual(t, -1, c.MaxAge, "stale callback must not clear cookie %s", c.Name)
	}

	// Matching callback error for the active MCP transaction routes to oauth_error.
	mcpErr := httptest.NewRecorder()
	errCB := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?state="+url.QueryEscape(activeState)+"&error=access_denied", nil)
	require.NoError(t, h.ctrl.HandleOIDCCallback()(mcpErr, jar(errCB)))
	assert.True(t, strings.HasPrefix(mcpErr.Header().Get("Location"), "/?oauth_error=oidc_failed"))
}

// oauthOIDCStart drives the MCP router's /authorize and /oidc endpoints and
// returns where /oidc sends the browser.
func oauthOIDCStart(t *testing.T, p *oauth.Provider, rec *httptest.ResponseRecorder) string {
	t.Helper()
	r := chi.NewMux()
	oauth.MountRoutes(r, oauth.RouterOptions{AppBase: "/", OIDCEnabled: true, OIDCAutoRedirect: true, Provider: p})
	client, err := p.RegisterClient(oauth.ClientMetadata{RedirectURIs: []string{"http://127.0.0.1:9999/cb"}})
	require.NoError(t, err)

	sum := sha256.Sum256([]byte("test-pkce-verifier-value-at-least-43-characters-long"))
	ch := base64.RawURLEncoding.EncodeToString(sum[:])

	authorize := httptest.NewRecorder()
	q := url.Values{
		"response_type": {"code"}, "client_id": {client.ClientID}, "code_challenge": {ch}, "code_challenge_method": {"S256"},
	}
	r.ServeHTTP(authorize, httptest.NewRequest(http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil))
	require.Equal(t, http.StatusFound, authorize.Code, authorize.Body.String())

	req := httptest.NewRequest(http.MethodGet, authorize.Header().Get("Location"), nil)
	for _, c := range authorize.Result().Cookies() {
		req.AddCookie(c)
	}
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	return rec.Header().Get("Location")
}
