package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const (
	keyPassword     = "password"
	keyMethod       = "method"
	keyJSONRPC      = "jsonrpc"
	keyClientID     = "client_id"
	keyEmail        = "email"
	keyLocationID   = "locationId"
	keyParentID     = "parentId"
	mcpTestEmail    = "auth-test@example.com"
	mcpTestPassword = "correct horse battery staple"
	mcpTestRedirect = "http://127.0.0.1:4444/cb"
	mcpTestVerifier = "pkce-verifier-value-for-testing-1234"
)

func mcpForm(r http.Handler, target string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// sessionCookies are the two cookies v1.GetCookies requires.
func sessionCookies(token string) []*http.Cookie {
	return []*http.Cookie{
		{Name: "hb.auth.token", Value: token},
		{Name: "hb.auth.remember", Value: "true"},
	}
}

func hiddenRequest(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `name="request" value="`)
	require.True(t, ok, body)
	value, _, ok := strings.Cut(rest, `"`)
	require.True(t, ok)
	return value
}

type mcpBrowser struct {
	t       *testing.T
	r       *chi.Mux
	client  oauth.ClientInfo
	signed  string
	cookies []*http.Cookie
}

func newMCPBrowser(t *testing.T, r *chi.Mux) *mcpBrowser {
	t.Helper()
	reg := httptest.NewRecorder()
	r.ServeHTTP(reg, httptest.NewRequest(http.MethodPost, "/mcp/oauth/register",
		strings.NewReader(`{"redirect_uris":["`+mcpTestRedirect+`"],"token_endpoint_auth_method":"none"}`)))
	require.Equal(t, http.StatusCreated, reg.Code)
	b := &mcpBrowser{t: t, r: r}
	require.NoError(t, json.Unmarshal(reg.Body.Bytes(), &b.client))

	sum := sha256.Sum256([]byte(mcpTestVerifier))
	q := url.Values{
		"response_type": {"code"}, keyClientID: {b.client.ClientID}, "redirect_uri": {mcpTestRedirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	b.signed = hiddenRequest(t, rec.Body.String())
	b.cookies = rec.Result().Cookies()
	return b
}

func (b *mcpBrowser) login(password string) *httptest.ResponseRecorder {
	return mcpForm(b.r, "/mcp/oauth/login",
		url.Values{"request": {b.signed}, keyEmail: {mcpTestEmail}, keyPassword: {password}}, b.cookies...)
}

func (b *mcpBrowser) consent(sessionToken string) *httptest.ResponseRecorder {
	return mcpForm(b.r, "/mcp/oauth/consent", url.Values{"request": {b.signed}},
		append(sessionCookies(sessionToken), b.cookies...)...)
}

// tokens redeems the code in a successful login or consent redirect.
func (b *mcpBrowser) tokens(rec *httptest.ResponseRecorder) oauth.TokenResponse {
	b.t.Helper()
	require.Equal(b.t, http.StatusFound, rec.Code, rec.Body.String())
	u, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(b.t, err)
	res := mcpForm(b.r, "/mcp/oauth/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {u.Query().Get("code")},
		"code_verifier": {mcpTestVerifier}, keyClientID: {b.client.ClientID},
	})
	require.Equal(b.t, http.StatusOK, res.Code, res.Body.String())
	var out oauth.TokenResponse
	require.NoError(b.t, json.Unmarshal(res.Body.Bytes(), &out))
	return out
}

func (b *mcpBrowser) refresh(tok oauth.TokenResponse) *httptest.ResponseRecorder {
	return mcpForm(b.r, "/mcp/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, keyClientID: {b.client.ClientID},
	})
}

var mcpListTools = map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/list"}

// Attachment tokens leak through URLs and a script-readable cookie, so they must
// not authenticate the MCP endpoint or grant consent.
func TestMCPRejectsAttachmentTokens(t *testing.T) {
	a, r, _, _ := newMCPTestRouter(t)
	tokens, err := a.services.User.Login(context.Background(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err)

	assert.Equal(t, http.StatusUnauthorized, mcpPost(r, tokens.AttachmentToken, mcpListTools).Code)
	assert.Equal(t, http.StatusOK, mcpPost(r, tokens.Raw, mcpListTools).Code)

	b := newMCPBrowser(t, r)
	assert.Equal(t, http.StatusUnauthorized, b.consent(tokens.AttachmentToken).Code)
}

func TestMCPGrantHasItsOwnSession(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	fromConsent := b.tokens(b.consent(sessionTok))
	fromLogin := b.tokens(b.login(mcpTestPassword))

	// Logging out of the web UI does not end the grants.
	require.NoError(t, a.services.User.Logout(ctx, sessionTok))
	for _, tok := range []oauth.TokenResponse{fromConsent, fromLogin} {
		assert.Equal(t, http.StatusOK, mcpPost(r, tok.AccessToken, mcpListTools).Code)
		assert.Equal(t, http.StatusOK, b.refresh(tok).Code)
	}

	// Logging out everywhere does, for access and refresh alike.
	usr, err := a.repos.Users.GetOneEmail(ctx, mcpTestEmail)
	require.NoError(t, err)
	_, err = a.services.User.LogoutAll(ctx, usr.ID)
	require.NoError(t, err)
	for _, tok := range []oauth.TokenResponse{fromConsent, fromLogin} {
		assert.Equal(t, http.StatusUnauthorized, mcpPost(r, tok.AccessToken, mcpListTools).Code)
		res := b.refresh(tok)
		assert.Equal(t, http.StatusBadRequest, res.Code)
		assert.Contains(t, res.Body.String(), "invalid_grant")
	}
}

func TestMCPPasswordChangeRevokesGrants(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	tok := b.tokens(b.consent(sessionTok))

	usr, err := a.services.User.GetSelf(ctx, sessionTok)
	require.NoError(t, err)
	webCtx := services.NewContext(services.SetUserCtx(ctx, &usr, sessionTok))
	require.True(t, a.services.User.ChangePassword(webCtx, mcpTestPassword, "a new long password"))

	assert.Equal(t, http.StatusBadRequest, b.refresh(tok).Code)
}

func TestMCPRefreshRenewsTheSession(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	tok := b.tokens(b.consent(sessionTok))

	provider := oauth.NewProvider(a.conf.Auth.APIKeyPepper)
	info, err := provider.VerifyAccessToken(tok.AccessToken, "")
	require.NoError(t, err)
	require.NotEqual(t, sessionTok, info.HomeboxToken)
	hash := hasher.HashToken(info.HomeboxToken)

	// Nearly expired: a refresh pushes it past the refresh token's lifetime.
	ok, err := a.repos.AuthTokens.ExtendToken(ctx, hash, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
	// Refreshing with the same token concurrently (or retrying) keeps working.
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.Equal(t, http.StatusOK, b.refresh(tok).Code)
		}()
	}
	wg.Wait()
	assert.Equal(t, http.StatusOK, mcpPost(r, tok.AccessToken, mcpListTools).Code)
	auth := homeboxOAuthAuthenticator{app: a}
	alive, err := auth.RenewSession(ctx, info.HomeboxToken)
	require.NoError(t, err)
	assert.True(t, alive)

	// A revoked session is never brought back.
	require.NoError(t, a.services.User.Logout(ctx, info.HomeboxToken))
	ok, err = a.repos.AuthTokens.ExtendToken(ctx, hash, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, b.refresh(tok).Code)
}

// The MCP login form shares the operator's login rate limit with the REST route,
// including under concurrency.
func TestMCPLoginUsesAuthRateLimit(t *testing.T) {
	a, r, _, _ := newMCPTestRouter(t)
	a.authLimiter = newAuthRateLimiter(config.AuthRateLimit{
		Enabled: true, MaxAttempts: 3, Window: time.Minute, BaseBackoff: time.Minute, MaxBackoff: time.Minute,
	})
	t.Cleanup(a.authLimiter.Stop)
	b := newMCPBrowser(t, r)

	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.login("wrong").Code == http.StatusUnauthorized {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	// As on REST, the attempt that trips the limit is the one after MaxAttempts.
	assert.EqualValues(t, 4, checked.Load())
	assert.Equal(t, http.StatusTooManyRequests, b.login(mcpTestPassword).Code)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/login", nil)
	_, allowed := a.authLimiter.shouldAllow(a.authLimiter.keyForRequest(req, false), time.Now())
	assert.False(t, allowed, "REST login shares the budget")
}

// Behind a proxy that only sends X-Forwarded-Proto, the authorization server
// and the MCP endpoint must agree on the origin.
func TestMCPOriginBehindProxy(t *testing.T) {
	_, r, sessionTok, _ := newMCPTestRouter(t, func(c *config.Config) {
		c.Options.Hostname = ""
		c.Options.TrustProxy = true
	})
	proxied := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Header.Set("X-Forwarded-Proto", "https")
		r.ServeHTTP(w, req)
	})
	mux := chi.NewMux()
	mux.Handle("/*", proxied)

	b := newMCPBrowser(t, mux)
	tok := b.tokens(b.consent(sessionTok))
	assert.Equal(t, http.StatusOK, mcpPost(mux, tok.AccessToken, mcpListTools).Code)
}
