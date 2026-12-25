package oauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const formRequest = "request"

func serve(r http.Handler, method, target string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func hiddenRequest(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `name="request" value="`)
	require.True(t, ok, body)
	value, _, ok := strings.Cut(rest, `"`)
	require.True(t, ok)
	return value
}

// authorize starts an authorization in a browser holding binding (nil for a new
// browser) and returns the signed request and the browser's binding cookie.
func authorize(t *testing.T, r http.Handler, clientID string, binding *http.Cookie) (string, *http.Cookie) {
	t.Helper()
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID},
		"redirect_uri":   {"http://127.0.0.1:9999/cb"},
		"code_challenge": {pkceChallenge("v123")}, "code_challenge_method": {"S256"}, "state": {"st1"},
	}
	var cookies []*http.Cookie
	if binding != nil {
		cookies = append(cookies, binding)
	}
	rec := serve(r, http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil, cookies...)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := findCookie(rec, bindingCookieName)
	require.NotNil(t, out)
	return hiddenRequest(t, rec.Body.String()), out
}

func testRouter(t *testing.T, tune func(*RouterOptions)) (*chi.Mux, *Provider, *ClientInfo) {
	t.Helper()
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	opts := RouterOptions{
		AppBase: "/", AllowLocalLogin: true, OIDCEnabled: true,
		BaseURL:  func(_ *http.Request) string { return "https://hb.example" },
		Provider: p,
		ReadSessionCookie: func(req *http.Request) string {
			c, err := req.Cookie("hb_session")
			if err != nil {
				return ""
			}
			return c.Value
		},
		Auth: stubAuth{sessionEmail: "alice@example.com", sessionToken: "tok"},
	}
	if tune != nil {
		tune(&opts)
	}
	r := chi.NewMux()
	MountRoutes(r, opts)
	client, err := p.RegisterClient(ClientMetadata{
		RedirectURIs: []string{"http://127.0.0.1:9999/cb"}, TokenEndpointAuthMethod: "none",
	})
	require.NoError(t, err)
	return r, p, client
}

func TestAuthorizeRejectsUnknownScope(t *testing.T) {
	r, _, client := testRouter(t, nil)
	q := url.Values{
		"response_type": {"code"}, "client_id": {client.ClientID},
		"redirect_uri":   {"http://127.0.0.1:9999/cb"},
		"code_challenge": {pkceChallenge("v123")}, "code_challenge_method": {"S256"},
		"scope": {ScopeInventoryRead + " account:delete"},
	}
	rec := serve(r, http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid_scope")
}

func TestSignInLinkIsBoundToTheBrowser(t *testing.T) {
	r, _, client := testRouter(t, nil)
	signed, binding := authorize(t, r, client.ClientID, nil)
	assert.True(t, binding.HttpOnly)
	assert.True(t, binding.Secure)
	assert.Equal(t, http.SameSiteLaxMode, binding.SameSite)
	assert.Equal(t, "/", binding.Path)

	// A second tab reuses the cookie, so the first tab keeps working.
	signed2, binding2 := authorize(t, r, client.ClientID, binding)
	assert.Equal(t, binding.Value, binding2.Value)

	session := &http.Cookie{Name: "hb_session", Value: "tok"}
	_, otherBrowser := authorize(t, r, client.ClientID, nil)
	intent := &http.Cookie{Name: IntentCookieName, Value: signed}

	for _, cookies := range [][]*http.Cookie{{session}, {session, otherBrowser}} {
		assert.Equal(t, http.StatusBadRequest,
			serve(r, http.MethodGet, "/mcp/oauth/oidc?request="+url.QueryEscape(signed), nil, cookies...).Code)
		assert.Equal(t, http.StatusBadRequest,
			serve(r, http.MethodGet, "/mcp/oauth/oidc/complete", nil, append(cookies, intent)...).Code)
		assert.Equal(t, http.StatusBadRequest,
			serve(r, http.MethodPost, "/mcp/oauth/consent", url.Values{formRequest: {signed}}, cookies...).Code)
		form := url.Values{formRequest: {signed}, "email": {"alice@example.com"}, "password": {"correct"}}
		assert.Equal(t, http.StatusBadRequest, serve(r, http.MethodPost, "/mcp/oauth/login", form, cookies...).Code)
	}

	for _, s := range []string{signed, signed2} {
		rec := serve(r, http.MethodPost, "/mcp/oauth/consent", url.Values{formRequest: {s}}, session, binding)
		assert.Equal(t, http.StatusFound, rec.Code)
	}
}

func TestLoginLimitIsPerClientAndAtomic(t *testing.T) {
	r, _, client := testRouter(t, func(o *RouterOptions) {
		o.ClientIP = func(r *http.Request) string { return r.Header.Get("X-Test-IP") }
	})
	signed, binding := authorize(t, r, client.ClientID, nil)
	login := func(ip, password string) int {
		form := url.Values{formRequest: {signed}, "email": {"alice@example.com"}, "password": {password}}
		req := httptest.NewRequest(http.MethodPost, "/mcp/oauth/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Test-IP", ip)
		req.AddCookie(binding)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	var checked atomic.Int32
	var wg sync.WaitGroup
	for range loginMaxFailures * 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if login("1.1.1.1", "wrong") == http.StatusUnauthorized {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, loginMaxFailures, checked.Load())
	assert.Equal(t, http.StatusTooManyRequests, login("1.1.1.1", "correct"))
	// Another client is unaffected.
	assert.Equal(t, http.StatusFound, login("2.2.2.2", "correct"))
}

func TestKeyedLimiterIsBounded(t *testing.T) {
	l := NewKeyedLimiter(1, time.Hour)
	l.maxKeys = 3
	for i := range 50 {
		assert.True(t, l.Allow(strconv.Itoa(i)))
	}
	assert.Len(t, l.events, 3)
	assert.False(t, l.Allow("49"))
	l.Release("49")
	assert.True(t, l.Allow("49"))
}

func TestRefreshChecksTheGrantSession(t *testing.T) {
	r, p, client := testRouter(t, nil)
	refresh := func(session string) *httptest.ResponseRecorder {
		tok := p.issueTokens(p.clientHash(client.ClientID), "https://hb.example/mcp", session, []string{ScopeInventoryRead})
		return serve(r, http.MethodPost, "/mcp/oauth/token", url.Values{
			"grant_type": {"refresh_token"}, "client_id": {client.ClientID}, "refresh_token": {tok.RefreshToken},
		})
	}
	assert.Equal(t, http.StatusOK, refresh("alive").Code)

	dead := refresh("dead")
	assert.Equal(t, http.StatusBadRequest, dead.Code)
	assert.Contains(t, dead.Body.String(), "invalid_grant")

	broken := refresh("broken")
	assert.Equal(t, http.StatusInternalServerError, broken.Code)
	assert.NotContains(t, broken.Body.String(), "invalid_grant")
}

func TestClearStaleIntentCookie(t *testing.T) {
	run := func(target string) *http.Cookie {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.AddCookie(&http.Cookie{Name: IntentCookieName, Value: "signed"})
		rec := httptest.NewRecorder()
		ClearStaleIntentCookie(rec, req, "/homebox/", false)
		return findCookie(rec, IntentCookieName)
	}
	cleared := run("/homebox/api/v1/users/login/oidc")
	require.NotNil(t, cleared)
	assert.Negative(t, cleared.MaxAge)
	assert.Equal(t, "/homebox/", cleared.Path)
	assert.NotNil(t, run("/homebox/api/v1/users/login/oidc?mcp_intent=forged"))
	assert.Nil(t, run("/homebox/api/v1/users/login/oidc?mcp_intent="+hashValue("signed")))
}
