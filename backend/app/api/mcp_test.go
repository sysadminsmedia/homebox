package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func newMCPTestRouter(t *testing.T, tune ...func(*config.Config)) (*app, *chi.Mux, string, string) {
	t.Helper()
	hasher.SetAPIKeyPepper([]byte("test-api-key-pepper-32-bytes-long-minimum"))
	a, tokens := newAuthTestApp(t)
	a.conf = &config.Config{
		Web: config.WebConfig{AppBase: "/"},
		Options: config.Options{
			Hostname:        "https://hb.example",
			AllowLocalLogin: true,
		},
		Auth: config.AuthConfig{
			APIKeyPepper: "test-api-key-pepper-32-bytes-long-minimum",
		},
		MCP: config.MCPConf{
			Enabled:            true,
			Readonly:           false,
			LabelBrandingText:  "Homebox",
			MaxBulkActionItems: 500,
			BodyLimitBytes:     10 * 1024 * 1024,
		},
	}

	for _, fn := range tune {
		fn(a.conf)
	}

	usr, err := a.services.User.GetSelf(context.Background(), tokens.Raw)
	require.NoError(t, err)
	apiKey, err := a.services.User.CreateAPIKey(context.Background(), usr.ID, repo.APIKeyCreate{Name: "mcp-test"})
	require.NoError(t, err)

	r := chi.NewMux()
	a.mountMCPRoutes(r)
	return a, r, tokens.Raw, apiKey.Token
}

func mcpPost(r http.Handler, bearer string, body map[string]any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestMCPAuthAndDirectTools(t *testing.T) {
	a, r, sessionTok, apiKeyTok := newMCPTestRouter(t)
	usr, err := a.services.User.GetSelf(context.Background(), sessionTok)
	require.NoError(t, err)

	// Unauthenticated request returns 401 with RFC 9728 WWW-Authenticate header.
	rec := mcpPost(r, "", map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/list"})
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Contains(t, rec.Header().Get("WWW-Authenticate"), `resource_metadata="https://hb.example/.well-known/oauth-protected-resource/mcp"`)

	// Query-string token is rejected.
	qReq := httptest.NewRequest(http.MethodPost, "/mcp?access_token="+sessionTok, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	qReq.Header.Set("Content-Type", "application/json")
	qRec := httptest.NewRecorder()
	r.ServeHTTP(qRec, qReq)
	require.Equal(t, http.StatusUnauthorized, qRec.Code)

	// Invalid Bearer token returns 401.
	rec = mcpPost(r, "not-a-valid-token", map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/list"})
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// API key authenticates and lists read+write tools (default Readonly=false).
	rec = mcpPost(r, apiKeyTok, map[string]any{keyJSONRPC: "2.0", "id": 2, keyMethod: "tools/list"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "users_self_get")
	require.Contains(t, rec.Body.String(), "items_create")

	// Session token invokes users_self_get directly and returns the real user.
	rec = mcpPost(r, sessionTok, map[string]any{
		keyJSONRPC: "2.0",
		"id":       3,
		keyMethod:  "tools/call",
		"params":   map[string]any{"name": "users_self_get", "arguments": map[string]any{}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), usr.Email)

	// Create an item directly via items_create and verify it exists in repo.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		keyJSONRPC: "2.0",
		"id":       4,
		keyMethod:  "tools/call",
		"params": map[string]any{
			"name":      "items_create",
			"arguments": map[string]any{"name": "Cordless Drill", "quantity": 1},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Cordless Drill")

	// Invalid X-Tenant returns 400.
	badTenantReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`))
	badTenantReq.Header.Set("Content-Type", "application/json")
	badTenantReq.Header.Set("Accept", "application/json, text/event-stream")
	badTenantReq.Header.Set("Authorization", "Bearer "+apiKeyTok)
	badTenantReq.Header.Set("X-Tenant", "not-a-uuid")
	btRec := httptest.NewRecorder()
	r.ServeHTTP(btRec, badTenantReq)
	require.Equal(t, http.StatusBadRequest, btRec.Code)
}

func TestMCPOAuthFullLocalLoginFlow(t *testing.T) {
	a, r, sessionTok, _ := newMCPTestRouter(t)
	usr, err := a.services.User.GetSelf(context.Background(), sessionTok)
	require.NoError(t, err)

	// Register an OAuth client.
	regRec := httptest.NewRecorder()
	r.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/mcp/oauth/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:4444/cb"],"client_name":"CLI"}`)))
	require.Equal(t, http.StatusCreated, regRec.Code)
	var client oauth.ClientInfo
	require.NoError(t, json.Unmarshal(regRec.Body.Bytes(), &client))

	verifier := "pkce-verifier-value-for-testing-1234"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	// GET /mcp/oauth/authorize renders login form.
	authQ := url.Values{
		"response_type":         {"code"},
		keyClientID:             {client.ClientID},
		"redirect_uri":          {"http://127.0.0.1:4444/cb"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"s1"},
	}
	authRec := httptest.NewRecorder()
	r.ServeHTTP(authRec, httptest.NewRequest(http.MethodGet, "/mcp/oauth/authorize?"+authQ.Encode(), nil))
	require.Equal(t, http.StatusOK, authRec.Code)
	body := authRec.Body.String()
	require.Contains(t, body, `name="email"`)
	require.Contains(t, body, `name="password"`)
	binding := authRec.Result().Cookies()

	// Extract hidden request token from HTML.
	signedReq := hiddenRequest(t, body)

	// Wrong password fails with 401.
	badForm := url.Values{"request": {signedReq}, keyEmail: {usr.Email}, keyPassword: {"wrong"}}
	require.Equal(t, http.StatusUnauthorized, mcpForm(r, "/mcp/oauth/login", badForm, binding...).Code)

	// Existing session consent works as an alternative.
	consentRec := mcpForm(r, "/mcp/oauth/consent", url.Values{"request": {signedReq}},
		append(sessionCookies(sessionTok), binding...)...)
	require.Equal(t, http.StatusFound, consentRec.Code, consentRec.Body.String())
	u, err := url.Parse(consentRec.Header().Get("Location"))
	require.NoError(t, err)
	code := u.Query().Get("code")
	require.NotEmpty(t, code)

	tokRec := mcpForm(r, "/mcp/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		keyClientID:     {client.ClientID},
		"client_secret": {client.ClientSecret},
		"redirect_uri":  {"http://127.0.0.1:4444/cb"},
	})
	require.Equal(t, http.StatusOK, tokRec.Code, tokRec.Body.String())
	var tokResp oauth.TokenResponse
	require.NoError(t, json.Unmarshal(tokRec.Body.Bytes(), &tokResp))

	mcpRec := mcpPost(r, tokResp.AccessToken, map[string]any{
		keyJSONRPC: "2.0",
		"id":       10,
		keyMethod:  "tools/call",
		"params":   map[string]any{"name": "users_self_get", "arguments": map[string]any{}},
	})
	require.Equal(t, http.StatusOK, mcpRec.Code, mcpRec.Body.String())
	require.Contains(t, mcpRec.Body.String(), usr.Email)
}
