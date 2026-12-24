package v1

import (
	"net/http"
	"net/http/httptest"
	"net/url"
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

	// The login the MCP flow starts, via its own redirect, returns to it.
	p := oauth.NewProvider("test-pepper-at-least-32-bytes-long-123456")
	rec := httptest.NewRecorder()
	mcpStart := oauthOIDCStart(t, p, rec)
	intent := map[string]string{}
	for _, c := range rec.Result().Cookies() {
		intent[c.Name] = c.Value
	}
	require.NotEmpty(t, intent[oauth.IntentCookieName])
	copyOf := func() map[string]string {
		out := map[string]string{}
		for k, v := range intent {
			out[k] = v
		}
		return out
	}

	h.ctrl.config.MCP.Enabled = true
	assert.Equal(t, "/mcp/oauth/oidc/complete", h.loginWithIntent(t, "http://homebox.test"+mcpStart, copyOf()))
	// A leftover intent cookie does not hijack an ordinary login.
	assert.Equal(t, "/home", h.loginWithIntent(t, "http://homebox.test/api/v1/users/login/oidc", copyOf()))
	// Nor is it honoured when MCP is disabled.
	h.ctrl.config.MCP.Enabled = false
	assert.Equal(t, "/home", h.loginWithIntent(t, "http://homebox.test"+mcpStart, copyOf()))
}

// oauthOIDCStart drives the MCP router's /authorize and /oidc endpoints and
// returns where /oidc sends the browser.
func oauthOIDCStart(t *testing.T, p *oauth.Provider, rec *httptest.ResponseRecorder) string {
	t.Helper()
	r := chi.NewMux()
	oauth.MountRoutes(r, oauth.RouterOptions{AppBase: "/", OIDCEnabled: true, OIDCAutoRedirect: true, Provider: p})
	client, err := p.RegisterClient(oauth.ClientMetadata{RedirectURIs: []string{"http://127.0.0.1:9999/cb"}})
	require.NoError(t, err)

	authorize := httptest.NewRecorder()
	q := url.Values{
		"response_type": {"code"}, "client_id": {client.ClientID}, "code_challenge": {"x"}, "code_challenge_method": {"S256"},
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
