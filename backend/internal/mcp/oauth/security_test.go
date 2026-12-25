package oauth

import (
	"bytes"
	"encoding/json"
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

func serve(r http.Handler, method, target string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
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

func serveJSON(r http.Handler, method, target string, payload any, origin string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(method, target, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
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

// authorize starts an authorization in a browser holding binding (nil for a new
// browser) and returns the opaque handle and the browser's binding cookie.
func authorize(t *testing.T, r http.Handler, clientID string, binding *http.Cookie) (string, *http.Cookie) {
	t.Helper()
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID},
		"redirect_uri":   {"http://127.0.0.1:9999/cb"},
		"code_challenge": {pkceChallenge(testPKCEVerifier)}, "code_challenge_method": {"S256"}, "state": {"st1"},
	}
	var cookies []*http.Cookie
	if binding != nil {
		cookies = append(cookies, binding)
	}
	rec := serve(r, http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil, cookies...)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	u, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	handle := u.Query().Get("oauth_request")
	require.NotEmpty(t, handle, rec.Header().Get("Location"))
	out := findCookie(rec, bindingCookieName)
	require.NotNil(t, out)
	return handle, out
}

func testRouter(t *testing.T, tune func(*RouterOptions)) (*chi.Mux, *Provider, *ClientInfo) {
	t.Helper()
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	opts := RouterOptions{
		AppBase: "/", AllowLocalLogin: true, OIDCEnabled: true,
		BaseURL:  func(_ *http.Request) string { return "https://hb.example" },
		Provider: p,
		ReadSessionCookie: func(req *http.Request) string {
			c, err := req.Cookie(testSessionCookie)
			if err != nil {
				return ""
			}
			return c.Value
		},
		Auth: stubAuth{
			sessionEmail: "alice@example.com", sessionToken: "tok", sessionUID: stubAliceID,
			altEmail: "bob@example.com", altToken: "bob-tok", altUID: stubBobID,
		},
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
	handle, binding := authorize(t, r, client.ClientID, nil)
	assert.True(t, binding.HttpOnly)
	assert.True(t, binding.Secure)
	assert.Equal(t, http.SameSiteLaxMode, binding.SameSite)
	assert.Equal(t, "/", binding.Path)

	// A second tab reuses the cookie, so the first tab keeps working.
	handle2, binding2 := authorize(t, r, client.ClientID, binding)
	assert.Equal(t, binding.Value, binding2.Value)

	session := &http.Cookie{Name: testSessionCookie, Value: "tok"}
	_, otherBrowser := authorize(t, r, client.ClientID, nil)

	for _, cookies := range [][]*http.Cookie{{session}, {session, otherBrowser}} {
		assert.Equal(t, http.StatusBadRequest,
			serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil, cookies...).Code)
		assert.Equal(t, http.StatusFound,
			serve(r, http.MethodGet, "/mcp/oauth/oidc?request="+url.QueryEscape(handle), nil, cookies...).Code)
		assert.Contains(t,
			serve(r, http.MethodGet, "/mcp/oauth/oidc?request="+url.QueryEscape(handle), nil, cookies...).Header().Get("Location"),
			"oauth_error=invalid_request")
		assert.Contains(t,
			serve(r, http.MethodGet, "/mcp/oauth/oidc/complete?request="+url.QueryEscape(handle), nil, cookies...).Header().Get("Location"),
			"oauth_error=invalid_request")
		assert.Equal(t, http.StatusBadRequest,
			serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: "x"}, "https://hb.example", cookies...).Code)
		assert.Equal(t, http.StatusBadRequest,
			serveJSON(r, http.MethodPost, "/mcp/oauth/deny", map[string]any{string(TokenRequest): handle}, "https://hb.example", cookies...).Code)
	}

	// Valid browser can inspect and approve both tabs.
	for _, h := range []string{handle, handle2} {
		metaRec := serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(h), nil, session, binding)
		require.Equal(t, http.StatusOK, metaRec.Code)
		var meta oauthRequestMeta
		require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
		rec := serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): h, testConsentKey: meta.ConsentNonce}, "https://hb.example", session, binding)
		assert.Equal(t, http.StatusOK, rec.Code)
	}

	// Removed login route returns JSON 404 (not HTML).
	delRec := serve(r, http.MethodPost, "/mcp/oauth/login", url.Values{"email": {"a"}, "password": {"b"}})
	assert.Equal(t, http.StatusNotFound, delRec.Code)
	assert.Contains(t, delRec.Header().Get("Content-Type"), "application/json")
}

func TestConsentAccountMismatchAndExpiredSessionNonConsuming(t *testing.T) {
	r, _, client := testRouter(t, nil)
	handle, binding := authorize(t, r, client.ClientID, nil)
	alice := &http.Cookie{Name: testSessionCookie, Value: "tok"}
	bob := &http.Cookie{Name: testSessionCookie, Value: "bob-tok"}

	metaRec := serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil, alice, binding)
	require.Equal(t, http.StatusOK, metaRec.Code)
	var meta oauthRequestMeta
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))

	// Expired/missing session returns 401 WITHOUT consuming the handle.
	assert.Equal(t, http.StatusUnauthorized,
		serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", binding).Code)

	// Account switched to Bob: Alice's consentNonce returns 409 WITHOUT consuming the handle.
	assert.Equal(t, http.StatusConflict,
		serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", bob, binding).Code)

	// CSRF checks: foreign origin and non-JSON content type rejected.
	assert.Equal(t, http.StatusForbidden,
		serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://evil.example", alice, binding).Code)
	assert.Equal(t, http.StatusUnsupportedMediaType,
		serve(r, http.MethodPost, "/mcp/oauth/consent", url.Values{string(TokenRequest): {handle}}, alice, binding).Code)

	// Handle still works when Alice approves explicitly.
	rec := serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", alice, binding)
	require.Equal(t, http.StatusOK, rec.Code)

	// Single-use handle cannot be replayed.
	assert.Equal(t, http.StatusBadRequest,
		serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", alice, binding).Code)
}

func TestConcurrentConsentAndDeny(t *testing.T) {
	r, _, client := testRouter(t, nil)
	handle, binding := authorize(t, r, client.ClientID, nil)
	alice := &http.Cookie{Name: testSessionCookie, Value: "tok"}
	metaRec := serve(r, http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil, alice, binding)
	var meta oauthRequestMeta
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))

	var wins atomic.Int32
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if serveJSON(r, http.MethodPost, "/mcp/oauth/consent", map[string]any{string(TokenRequest): handle, testConsentKey: meta.ConsentNonce}, "https://hb.example", alice, binding).Code == http.StatusOK {
			wins.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		if serveJSON(r, http.MethodPost, "/mcp/oauth/deny", map[string]any{string(TokenRequest): handle}, "https://hb.example", alice, binding).Code == http.StatusOK {
			wins.Add(1)
		}
	}()
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())
}

func TestPKCEAndRedirectURIHardening(t *testing.T) {
	// Canonical 43-byte S256 challenge rejects CR/LF, padding, wrong length.
	valid := pkceChallenge(testPKCEVerifier)
	assert.True(t, validatePKCEChallenge(valid))
	assert.False(t, validatePKCEChallenge(valid+"="))
	assert.False(t, validatePKCEChallenge(valid+"\n"))
	assert.False(t, validatePKCEChallenge(valid[:20]+"\r"+valid[20:]))
	assert.False(t, validatePKCEChallenge(valid[:42]))

	// Verifier alphabet & length.
	assert.True(t, validatePKCEVerifier(testPKCEVerifier))
	assert.False(t, validatePKCEVerifier("short"))
	assert.False(t, validatePKCEVerifier(strings.Repeat("a", 129)))
	assert.False(t, validatePKCEVerifier(strings.Repeat("a", 42)+" "))

	// Redirect URI validation rejects userinfo, fragments, reserved params, duplicates.
	require.NoError(t, validateRedirectURI("http://127.0.0.1:9999/cb?app=mcp"))
	require.Error(t, validateRedirectURI("https://user:pass@example.com/cb"))
	require.Error(t, validateRedirectURI("https://example.com/cb#frag"))
	require.Error(t, validateRedirectURI("https://example.com/cb?code=1"))
	require.Error(t, validateRedirectURI("https://example.com/cb?state=1"))
	require.Error(t, validateRedirectURI("https://example.com/cb?error=1"))
	require.Error(t, validateRedirectURI("https://example.com/cb?a=1&a=2"))

	// Legacy stateless client_id with bad redirect URI is still rejected at /authorize.
	r, p, _ := testRouter(t, nil)
	legacyClientID := Sign(TokenClient, map[string]any{
		"redirect_uris":              []string{"https://example.com/cb#frag"},
		"token_endpoint_auth_method": "none",
	}, p.Key, nil)
	q := url.Values{
		"response_type": {"code"}, "client_id": {legacyClientID},
		"redirect_uri":   {"https://example.com/cb#frag"},
		"code_challenge": {valid}, "code_challenge_method": {"S256"},
	}
	assert.Equal(t, http.StatusBadRequest, serve(r, http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil).Code)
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

func TestStatePairedIntentCookie(t *testing.T) {
	// Matching mcp_intent binds to freshly generated state.
	req := httptest.NewRequest(http.MethodGet, "/homebox/api/v1/users/login/oidc?mcp_intent="+hashValue("handle-1"), nil)
	req.AddCookie(&http.Cookie{Name: IntentCookieName, Value: "handle-1"})
	rec := httptest.NewRecorder()
	handle, ok := PrepareStateIntent(rec, req, "/homebox/", false)
	assert.True(t, ok)
	assert.Equal(t, "handle-1", handle)

	BindIntentToState(rec, "/homebox/", "state-A", handle, false)
	bound := findCookie(rec, IntentCookieName)
	require.NotNil(t, bound)

	cbOK := httptest.NewRequest(http.MethodGet, "/homebox/api/v1/users/login/oidc/callback?state=state-A", nil)
	cbOK.AddCookie(bound)
	gotHandle, matched := MatchStateIntent(cbOK, "state-A")
	assert.True(t, matched)
	assert.Equal(t, "handle-1", gotHandle)

	_, matchedWrong := MatchStateIntent(cbOK, "state-B")
	assert.False(t, matchedWrong)

	// Forged or missing mcp_intent clears stale cookie.
	forgedReq := httptest.NewRequest(http.MethodGet, "/homebox/api/v1/users/login/oidc?mcp_intent=forged", nil)
	forgedReq.AddCookie(&http.Cookie{Name: IntentCookieName, Value: "handle-1"})
	forgedRec := httptest.NewRecorder()
	_, ok = PrepareStateIntent(forgedRec, forgedReq, "/homebox/", false)
	assert.False(t, ok)
	cleared := findCookie(forgedRec, IntentCookieName)
	require.NotNil(t, cleared)
	assert.Negative(t, cleared.MaxAge)
	assert.Equal(t, "/homebox/", cleared.Path)
}
