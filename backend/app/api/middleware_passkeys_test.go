package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func newFullPasskeyTestRouter(t *testing.T, tune func(*config.Config)) (*app, *chi.Mux, services.UserAuthTokenDetail, string) {
	t.Helper()
	hasher.SetAPIKeyPepper([]byte("test-api-key-pepper-32-bytes-long-minimum"))
	a, tokens := newAuthTestApp(t)
	a.bus = eventbus.New()
	a.conf = &config.Config{
		Web: config.WebConfig{
			AppBase:        "/",
			MaxUploadSize:  10,
			MaxImportSize:  100,
			MaxParseMemory: 32,
		},
		Options: config.Options{
			Hostname:        "http://localhost:7745",
			AllowLocalLogin: true,
		},
		Auth: config.AuthConfig{
			APIKeyPepper: "test-api-key-pepper-32-bytes-long-minimum",
			RateLimit: config.AuthRateLimit{
				Enabled:     true,
				Window:      time.Minute,
				MaxAttempts: 5,
				BaseBackoff: time.Second,
				MaxBackoff:  time.Minute,
			},
			Passkeys: config.PasskeysConf{
				Enabled:       true,
				RPDisplayName: "Homebox",
				RPID:          "localhost",
				RPOrigins:     []string{"http://localhost:7745"},
				ChallengeTTL:  5 * time.Minute,
			},
		},
		MCP: config.MCPConf{
			Enabled:                true,
			BodyLimitBytes:         10 * 1024 * 1024,
			CodemodeTimeoutSeconds: 30,
			CodemodeMaxCalls:       100,
			CodemodeMaxLogBytes:    65536,
			CodemodeMaxResultBytes: 1024 * 1024,
		},
	}
	if tune != nil {
		tune(a.conf)
	}
	a.authLimiter = newAuthRateLimiter(a.conf.Auth.RateLimit)
	a.passkeyLoginBeginLimiter = newSimpleRateLimiter(2, time.Minute, a.conf.Options.TrustProxy)
	a.passkeyRegBeginLimiter = newSimpleRateLimiter(2, time.Minute, a.conf.Options.TrustProxy)
	t.Cleanup(func() {
		a.authLimiter.Stop()
		a.passkeyLoginBeginLimiter.Stop()
		a.passkeyRegBeginLimiter.Stop()
	})

	a.services = services.New(
		a.repos,
		services.WithPasskeysConfig(a.conf.Auth.Passkeys, a.conf.Options, a.conf.OIDC),
	)

	usr, err := a.services.User.GetSelf(context.Background(), tokens.Raw)
	require.NoError(t, err)
	key, err := a.services.User.CreateAPIKey(context.Background(), usr.ID, repo.APIKeyCreate{Name: "test-key"})
	require.NoError(t, err)

	router := chi.NewMux()
	chain := errchain.New(mid.Errors(zerolog.Nop()))
	a.mountRoutes(router, chain, a.repos)
	return a, router, tokens, key.Token
}

func TestPasskeyRoutes_APIKeyRejectedAndInteractiveSessionAllowed(t *testing.T) {
	a, router, tokens, apiKey := newFullPasskeyTestRouter(t, nil)

	// Static API keys are rejected with 403 on all passkey management endpoints.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/users/self/passkeys"},
		{http.MethodPost, "/api/v1/users/self/passkeys/register/begin"},
		{http.MethodPost, "/api/v1/users/self/passkeys/register/finish"},
		{http.MethodDelete, "/api/v1/users/self/passkeys/00000000-0000-0000-0000-000000000001"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:7745")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s should reject API key", tc.method, tc.path)
	}

	// Attachment token is also rejected.
	attReq := httptest.NewRequest(http.MethodGet, "/api/v1/users/self/passkeys", nil)
	attReq.Header.Set("Authorization", "Bearer "+tokens.AttachmentToken)
	attRec := httptest.NewRecorder()
	router.ServeHTTP(attRec, attReq)
	assert.Equal(t, http.StatusForbidden, attRec.Code)

	// Interactive session succeeds.
	sessReq := httptest.NewRequest(http.MethodGet, "/api/v1/users/self/passkeys", nil)
	sessReq.Header.Set("Authorization", "Bearer "+tokens.Raw)
	sessRec := httptest.NewRecorder()
	router.ServeHTTP(sessRec, sessReq)
	assert.Equal(t, http.StatusOK, sessRec.Code)
	assert.Equal(t, "no-store", sessRec.Header().Get("Cache-Control"))

	// Token-bucket limit caps successful login-begin requests (limit=2).
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/begin", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, "attempt %d", i)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	}
	overReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/begin", nil)
	overRec := httptest.NewRecorder()
	router.ServeHTTP(overRec, overReq)
	assert.Equal(t, http.StatusTooManyRequests, overRec.Code)

	// Status endpoint advertises enabled + initialized.
	statusReq := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	statusRec := httptest.NewRecorder()
	router.ServeHTTP(statusRec, statusReq)
	require.Equal(t, http.StatusOK, statusRec.Code)
	var summary struct {
		Passkeys struct {
			Enabled     bool `json:"enabled"`
			Initialized bool `json:"initialized"`
		} `json:"passkeys"`
	}
	require.NoError(t, json.Unmarshal(statusRec.Body.Bytes(), &summary))
	assert.True(t, summary.Passkeys.Enabled)
	assert.True(t, summary.Passkeys.Initialized)

	_ = a
}

func TestPasskeyRoutes_AllowLocalLoginFalseAllowsBodylessDelete(t *testing.T) {
	a, router, tokens, _ := newFullPasskeyTestRouter(t, func(c *config.Config) {
		c.Options.AllowLocalLogin = false
	})

	usr, err := a.services.User.GetSelf(context.Background(), tokens.Raw)
	require.NoError(t, err)
	cred, err := a.repos.Passkeys.CreateCredential(context.Background(), usr.ID, "Old Key", webauthn.Credential{
		ID:        []byte("cred-cleanup-1"),
		PublicKey: []byte("pk-cleanup-1"),
	})
	require.NoError(t, err)

	// Login and registration return 403 when AllowLocalLogin is false, without setting bind cookie.
	beginLogin := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/begin", nil)
	beginRec := httptest.NewRecorder()
	router.ServeHTTP(beginRec, beginLogin)
	assert.Equal(t, http.StatusForbidden, beginRec.Code)
	assert.Empty(t, beginRec.Result().Cookies(), "disabled login/begin must not set bind cookie")

	// Finish without bind cookie still returns 403 (policy checked first).
	finishLogin := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/finish", strings.NewReader(`{}`))
	finishLogin.Header.Set("Content-Type", "application/json")
	finishLogin.Header.Set("Origin", "http://localhost:7745")
	finishRec := httptest.NewRecorder()
	router.ServeHTTP(finishRec, finishLogin)
	assert.Equal(t, http.StatusForbidden, finishRec.Code)

	beginReg := httptest.NewRequest(http.MethodPost, "/api/v1/users/self/passkeys/register/begin", nil)
	beginReg.Header.Set("Authorization", "Bearer "+tokens.Raw)
	beginRegRec := httptest.NewRecorder()
	router.ServeHTTP(beginRegRec, beginReg)
	assert.Equal(t, http.StatusForbidden, beginRegRec.Code)

	// Bodyless DELETE without Content-Type: application/json succeeds with same Origin.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/users/self/passkeys/"+cred.ID.String(), nil)
	delReq.Header.Set("Authorization", "Bearer "+tokens.Raw)
	delReq.Header.Set("Origin", "http://localhost:7745")
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	assert.Equal(t, http.StatusNoContent, delRec.Code)

	// Cross-origin DELETE is rejected with 403.
	badDel := httptest.NewRequest(http.MethodDelete, "/api/v1/users/self/passkeys/"+cred.ID.String(), nil)
	badDel.Header.Set("Authorization", "Bearer "+tokens.Raw)
	badDel.Header.Set("Origin", "https://evil.example")
	badDelRec := httptest.NewRecorder()
	router.ServeHTTP(badDelRec, badDel)
	assert.Equal(t, http.StatusForbidden, badDelRec.Code)
}

func TestLogin_RememberCookieMatchesStayLoggedInAndCSRF(t *testing.T) {
	app, router, _, _ := newFullPasskeyTestRouter(t, nil)
	require.NotNil(t, app)

	// Cross-origin login rejected.
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/login", strings.NewReader(`{"username":"auth-test@example.com","password":"correct horse battery staple"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Origin", "https://evil.example")
	csrfRec := httptest.NewRecorder()
	router.ServeHTTP(csrfRec, csrfReq)
	assert.Equal(t, http.StatusForbidden, csrfRec.Code)

	// stayLoggedIn=false sets hb.auth.remember=false.
	formFalse := url.Values{"username": {"auth-test@example.com"}, "password": {"correct horse battery staple"}, "stayLoggedIn": {"false"}}
	reqFalse := httptest.NewRequest(http.MethodPost, "/api/v1/users/login", strings.NewReader(formFalse.Encode()))
	reqFalse.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recFalse := httptest.NewRecorder()
	router.ServeHTTP(recFalse, reqFalse)
	require.Equal(t, http.StatusOK, recFalse.Code)
	for _, c := range recFalse.Result().Cookies() {
		if c.Name == "hb.auth.remember" {
			assert.Equal(t, "false", c.Value)
		}
	}

	// stayLoggedIn=true sets hb.auth.remember=true.
	reqTrue := httptest.NewRequest(http.MethodPost, "/api/v1/users/login", strings.NewReader(`{"username":"auth-test@example.com","password":"correct horse battery staple","stayLoggedIn":true}`))
	reqTrue.Header.Set("Content-Type", "application/json")
	recTrue := httptest.NewRecorder()
	router.ServeHTTP(recTrue, reqTrue)
	require.Equal(t, http.StatusOK, recTrue.Code)
	for _, c := range recTrue.Result().Cookies() {
		if c.Name == "hb.auth.remember" {
			assert.Equal(t, "true", c.Value)
		}
	}
}

func TestMCPOAuthDeletedLoginReturnsJSON404UnderSubpath(t *testing.T) {
	app, router, _, _ := newFullPasskeyTestRouter(t, func(c *config.Config) {
		c.Web.AppBase = "/homebox/"
	})
	require.NotNil(t, app)

	req := httptest.NewRequest(http.MethodPost, "/homebox/mcp/oauth/login", strings.NewReader("email=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
}

func TestPasskeyRoutes_CSRFOnBeginAndDemoAndUninitAnd413(t *testing.T) {
	// Cross-origin begin requests are rejected with 403.
	app, router, tokens, _ := newFullPasskeyTestRouter(t, nil)
	require.NotNil(t, app)

	badBegin := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/begin", nil)
	badBegin.Header.Set("Origin", "https://evil.example")
	badBeginRec := httptest.NewRecorder()
	router.ServeHTTP(badBeginRec, badBegin)
	assert.Equal(t, http.StatusForbidden, badBeginRec.Code)

	badRegBegin := httptest.NewRequest(http.MethodPost, "/api/v1/users/self/passkeys/register/begin", nil)
	badRegBegin.Header.Set("Authorization", "Bearer "+tokens.Raw)
	badRegBegin.Header.Set("Origin", "https://evil.example")
	badRegBeginRec := httptest.NewRecorder()
	router.ServeHTTP(badRegBeginRec, badRegBegin)
	assert.Equal(t, http.StatusForbidden, badRegBeginRec.Code)

	// Oversized finish body returns 413 Request Entity Too Large.
	bigBody := strings.Repeat("a", 70*1024)
	bigReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/self/passkeys/register/finish", strings.NewReader(`{"name":"`+bigBody+`"}`))
	bigReq.Header.Set("Authorization", "Bearer "+tokens.Raw)
	bigReq.Header.Set("Content-Type", "application/json")
	bigReq.Header.Set("Origin", "http://localhost:7745")
	bigRec := httptest.NewRecorder()
	router.ServeHTTP(bigRec, bigReq)
	assert.Equal(t, http.StatusRequestEntityTooLarge, bigRec.Code)

	// Demo mode rejects registration & deletion with 403.
	demoApp, demoRouter, demoTokens, _ := newFullPasskeyTestRouter(t, func(c *config.Config) {
		c.Demo = true
	})
	require.NotNil(t, demoApp)
	demoReg := httptest.NewRequest(http.MethodPost, "/api/v1/users/self/passkeys/register/begin", nil)
	demoReg.Header.Set("Authorization", "Bearer "+demoTokens.Raw)
	demoRegRec := httptest.NewRecorder()
	demoRouter.ServeHTTP(demoRegRec, demoReg)
	assert.Equal(t, http.StatusForbidden, demoRegRec.Code)

	// Uninitialized passkeys return 503 without setting bind cookie.
	uninitApp, uninitRouter, _, _ := newFullPasskeyTestRouter(t, func(c *config.Config) {
		c.Options.Hostname = ""
		c.Auth.Passkeys.RPID = ""
		c.Auth.Passkeys.RPOrigins = nil
	})
	require.NotNil(t, uninitApp)
	uninitReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/login/passkey/begin", nil)
	uninitRec := httptest.NewRecorder()
	uninitRouter.ServeHTTP(uninitRec, uninitReq)
	assert.Equal(t, http.StatusServiceUnavailable, uninitRec.Code)
	assert.Empty(t, uninitRec.Result().Cookies())
}
