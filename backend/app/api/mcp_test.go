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
			Enabled:                true,
			AppsEnabled:            true,
			Readonly:               false,
			LabelBrandingText:      "Homebox",
			MaxBulkActionItems:     500,
			BodyLimitBytes:         10 * 1024 * 1024,
			CodemodeTimeoutSeconds: 30,
			CodemodeMaxCalls:       100,
			CodemodeMaxLogBytes:    65536,
			CodemodeMaxResultBytes: 1024 * 1024,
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
	a.mountMCPRoutes(r, false)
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

const (
	mcpJSONRPCKey   = "jsonrpc"
	mcpMethodKey    = "method"
	mcpParamsKey    = "params"
	mcpToolsList    = "tools/list"
	mcpToolsCall    = "tools/call"
	mcpArgumentsKey = "arguments"
)

func TestMCPAuthAndDirectTools(t *testing.T) {
	a, r, sessionTok, apiKeyTok := newMCPTestRouter(t)
	usr, err := a.services.User.GetSelf(context.Background(), sessionTok)
	require.NoError(t, err)

	// Unauthenticated request returns 401 with RFC 9728 WWW-Authenticate header.
	rec := mcpPost(r, "", map[string]any{mcpJSONRPCKey: "2.0", "id": 1, mcpMethodKey: mcpToolsList})
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Contains(t, rec.Header().Get("WWW-Authenticate"), `resource_metadata="https://hb.example/.well-known/oauth-protected-resource/mcp"`)

	// Query-string token is rejected.
	qReq := httptest.NewRequest(http.MethodPost, "/mcp?access_token="+sessionTok, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	qReq.Header.Set("Content-Type", "application/json")
	qRec := httptest.NewRecorder()
	r.ServeHTTP(qRec, qReq)
	require.Equal(t, http.StatusUnauthorized, qRec.Code)

	// Invalid Bearer token returns 401.
	rec = mcpPost(r, "not-a-valid-token", map[string]any{mcpJSONRPCKey: "2.0", "id": 1, mcpMethodKey: mcpToolsList})
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// API key authenticates and lists read+write tools (default Readonly=false).
	rec = mcpPost(r, apiKeyTok, map[string]any{mcpJSONRPCKey: "2.0", "id": 2, mcpMethodKey: mcpToolsList})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "users_self_get")
	require.Contains(t, rec.Body.String(), "users_self_delete")
	require.Contains(t, rec.Body.String(), "items_create")

	// Session token invokes users_self_get directly and returns the real user.
	rec = mcpPost(r, sessionTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          3,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey:  map[string]any{"name": "users_self_get", mcpArgumentsKey: map[string]any{}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), usr.Email)

	// Create an item directly via items_create and verify it exists in repo.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          4,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "items_create",
			mcpArgumentsKey: map[string]any{"name": "Cordless Drill", "quantity": 1},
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
	_, err := a.services.User.GetSelf(context.Background(), sessionTok)
	require.NoError(t, err)

	// Register an OAuth client.
	regRec := httptest.NewRecorder()
	r.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/mcp/oauth/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:4444/cb"],"client_name":"CLI"}`)))
	require.Equal(t, http.StatusCreated, regRec.Code)
	var client oauth.ClientInfo
	require.NoError(t, json.Unmarshal(regRec.Body.Bytes(), &client))

	verifier := "pkce-verifier-value-for-testing-1234567890-abcdef"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	// GET /mcp/oauth/authorize redirects to regular Homebox SPA with opaque handle.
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
	require.Equal(t, http.StatusFound, authRec.Code)
	authLoc, err := url.Parse(authRec.Header().Get("Location"))
	require.NoError(t, err)
	handle := authLoc.Query().Get("oauth_request")
	require.NotEmpty(t, handle)
	binding := authRec.Result().Cookies()

	// Removed standalone login route returns JSON 404.
	oldLogin := mcpForm(r, "/mcp/oauth/login", url.Values{"request": {handle}}, binding...)
	require.Equal(t, http.StatusNotFound, oldLogin.Code)
	require.Contains(t, oldLogin.Header().Get("Content-Type"), "application/json")

	// SPA fetches metadata & account-bound consent nonce.
	metaReq := httptest.NewRequest(http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil)
	for _, c := range append(sessionCookies(sessionTok), binding...) {
		metaReq.AddCookie(c)
	}
	metaRec := httptest.NewRecorder()
	r.ServeHTTP(metaRec, metaReq)
	require.Equal(t, http.StatusOK, metaRec.Code, metaRec.Body.String())
	var meta struct {
		ClientName   string `json:"clientName"`
		ConsentNonce string `json:"consentNonce"`
		Scopes       []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"scopes"`
	}
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
	require.Equal(t, "CLI", meta.ClientName)
	require.NotEmpty(t, meta.ConsentNonce)
	require.Len(t, meta.Scopes, 1)
	require.Equal(t, oauth.ScopeInventoryRead, meta.Scopes[0].Name)
	require.Equal(t, oauth.ScopeDescription(oauth.ScopeInventoryRead), meta.Scopes[0].Description)

	// Explicit JSON consent returns redirectUrl containing code and state.
	consentRec := mcpJSON(r, http.MethodPost, "/mcp/oauth/consent",
		map[string]any{"request": handle, "consentNonce": meta.ConsentNonce},
		"https://hb.example",
		append(sessionCookies(sessionTok), binding...)...)
	require.Equal(t, http.StatusOK, consentRec.Code, consentRec.Body.String())
	var redir struct {
		RedirectURL string `json:"redirectUrl"`
	}
	require.NoError(t, json.Unmarshal(consentRec.Body.Bytes(), &redir))
	u, err := url.Parse(redir.RedirectURL)
	require.NoError(t, err)
	code := u.Query().Get("code")
	require.NotEmpty(t, code)
	require.Equal(t, "s1", u.Query().Get("state"))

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
	require.Equal(t, oauth.ScopeInventoryRead, tokResp.Scope)

	mcpRec := mcpPost(r, tokResp.AccessToken, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          10,
		mcpMethodKey:  mcpToolsList,
	})
	require.Equal(t, http.StatusOK, mcpRec.Code, mcpRec.Body.String())
	require.Contains(t, mcpRec.Body.String(), "items_list")
	require.NotContains(t, mcpRec.Body.String(), "items_create")
	require.NotContains(t, mcpRec.Body.String(), "users_self_get")
	require.NotContains(t, mcpRec.Body.String(), "users_self_delete")
	require.NotContains(t, mcpRec.Body.String(), "group_delete")
	require.NotContains(t, mcpRec.Body.String(), "notifiers_create")

	deleteRec := mcpPost(r, tokResp.AccessToken, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          11,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey:  map[string]any{"name": "users_self_delete", mcpArgumentsKey: map[string]any{}},
	})
	require.Equal(t, http.StatusOK, deleteRec.Code, deleteRec.Body.String())
	require.Contains(t, deleteRec.Body.String(), "users_self_delete")
	require.NotContains(t, deleteRec.Body.String(), `"deleted":true`)
}

func TestMCPOAuthConsentExpandedScopes(t *testing.T) {
	_, r, sessionTok, _ := newMCPTestRouter(t)

	regRec := httptest.NewRecorder()
	r.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/mcp/oauth/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:4444/cb"],"client_name":"ChatGPT"}`)))
	require.Equal(t, http.StatusCreated, regRec.Code)
	var client oauth.ClientInfo
	require.NoError(t, json.Unmarshal(regRec.Body.Bytes(), &client))

	verifier := "pkce-verifier-value-for-testing-1234567890-abcdef"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authQ := url.Values{
		"response_type":         {"code"},
		keyClientID:             {client.ClientID},
		"redirect_uri":          {"http://127.0.0.1:4444/cb"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"s-expand"},
	}
	authRec := httptest.NewRecorder()
	r.ServeHTTP(authRec, httptest.NewRequest(http.MethodGet, "/mcp/oauth/authorize?"+authQ.Encode(), nil))
	require.Equal(t, http.StatusFound, authRec.Code)
	authLoc, err := url.Parse(authRec.Header().Get("Location"))
	require.NoError(t, err)
	handle := authLoc.Query().Get("oauth_request")
	binding := authRec.Result().Cookies()

	metaReq := httptest.NewRequest(http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(handle), nil)
	for _, c := range append(sessionCookies(sessionTok), binding...) {
		metaReq.AddCookie(c)
	}
	metaRec := httptest.NewRecorder()
	r.ServeHTTP(metaRec, metaReq)
	require.Equal(t, http.StatusOK, metaRec.Code, metaRec.Body.String())
	var meta struct {
		ConsentNonce    string `json:"consentNonce"`
		AvailableScopes []struct {
			Name string `json:"name"`
		} `json:"availableScopes"`
	}
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
	require.Len(t, meta.AvailableScopes, len(oauth.SupportedScopes()))

	consentRec := mcpJSON(r, http.MethodPost, "/mcp/oauth/consent",
		map[string]any{
			"request":      handle,
			"consentNonce": meta.ConsentNonce,
			"scopes":       []string{oauth.ScopeInventoryDelete, oauth.ScopeAccountRead},
		},
		"https://hb.example",
		append(sessionCookies(sessionTok), binding...)...)
	require.Equal(t, http.StatusOK, consentRec.Code, consentRec.Body.String())
	var redir struct {
		RedirectURL string `json:"redirectUrl"`
	}
	require.NoError(t, json.Unmarshal(consentRec.Body.Bytes(), &redir))
	u, err := url.Parse(redir.RedirectURL)
	require.NoError(t, err)

	tokRec := mcpForm(r, "/mcp/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {u.Query().Get("code")},
		"code_verifier": {verifier},
		keyClientID:     {client.ClientID},
		"client_secret": {client.ClientSecret},
		"redirect_uri":  {"http://127.0.0.1:4444/cb"},
	})
	require.Equal(t, http.StatusOK, tokRec.Code, tokRec.Body.String())
	var tokResp oauth.TokenResponse
	require.NoError(t, json.Unmarshal(tokRec.Body.Bytes(), &tokResp))
	require.Equal(t, oauth.ScopeInventoryDelete+" "+oauth.ScopeAccountRead, tokResp.Scope)

	mcpRec := mcpPost(r, tokResp.AccessToken, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          12,
		mcpMethodKey:  mcpToolsList,
	})
	require.Equal(t, http.StatusOK, mcpRec.Code, mcpRec.Body.String())
	require.Contains(t, mcpRec.Body.String(), "items_list")
	require.Contains(t, mcpRec.Body.String(), "items_create")
	require.Contains(t, mcpRec.Body.String(), "users_self_get")
	require.NotContains(t, mcpRec.Body.String(), "users_self_delete")
	require.NotContains(t, mcpRec.Body.String(), "group_delete")
	require.NotContains(t, mcpRec.Body.String(), "notifiers_create")
}

func TestMCPAppsResourcesMetadataAndHelpers(t *testing.T) {
	a, r, _, apiKeyTok := newMCPTestRouter(t)

	// Unauthenticated resources/list and resources/read return 401.
	rec := mcpPost(r, "", map[string]any{mcpJSONRPCKey: "2.0", "id": 1, mcpMethodKey: "resources/list"})
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	rec = mcpPost(r, "", map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          2,
		mcpMethodKey:  "resources/read",
		mcpParamsKey:  map[string]any{"uri": "ui://homebox/spend-dashboard.html"},
	})
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Authenticated tools/list includes _meta.ui.resourceUri and app-only tools.
	rec = mcpPost(r, apiKeyTok, map[string]any{mcpJSONRPCKey: "2.0", "id": 3, mcpMethodKey: mcpToolsList})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var toolsResp struct {
		Result struct {
			Tools []struct {
				Name string         `json:"name"`
				Meta map[string]any `json:"_meta"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &toolsResp))

	toolMap := map[string]map[string]any{}
	for _, tl := range toolsResp.Result.Tools {
		toolMap[tl.Name] = tl.Meta
	}
	require.Contains(t, toolMap, "reporting_spend_summary")
	require.Contains(t, toolMap, "items_list")
	require.Contains(t, toolMap, "app_config_get")
	require.Contains(t, toolMap, "items_thumbnail_get")

	spendUI := toolMap["reporting_spend_summary"]["ui"].(map[string]any)
	require.Equal(t, "ui://homebox/spend-dashboard.html", spendUI["resourceUri"])

	itemsUI := toolMap["items_list"]["ui"].(map[string]any)
	require.Equal(t, "ui://homebox/inventory-explorer.html", itemsUI["resourceUri"])

	cfgUI := toolMap["app_config_get"]["ui"].(map[string]any)
	require.Equal(t, []any{"app"}, cfgUI["visibility"])

	// resources/list returns MCP App resources with text/html;profile=mcp-app MIME type and strict CSP.
	rec = mcpPost(r, apiKeyTok, map[string]any{mcpJSONRPCKey: "2.0", "id": 4, mcpMethodKey: "resources/list"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "ui://homebox/spend-dashboard.html")
	require.Contains(t, rec.Body.String(), "ui://homebox/inventory-explorer.html")
	require.Contains(t, rec.Body.String(), "text/html;profile=mcp-app")
	require.Contains(t, rec.Body.String(), "connectDomains")

	// resources/read returns valid embedded HTML.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          5,
		mcpMethodKey:  "resources/read",
		mcpParamsKey:  map[string]any{"uri": "ui://homebox/spend-dashboard.html"},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var readResp struct {
		Result struct {
			Contents []struct {
				URI      string         `json:"uri"`
				MIMEType string         `json:"mimeType"`
				Text     string         `json:"text"`
				Meta     map[string]any `json:"_meta"`
			} `json:"contents"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &readResp))
	require.Len(t, readResp.Result.Contents, 1)
	require.Equal(t, "text/html;profile=mcp-app", readResp.Result.Contents[0].MIMEType)
	require.Contains(t, readResp.Result.Contents[0].Text, "<!doctype html>")

	// app_config_get returns host config with readonly=false.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          6,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey:  map[string]any{"name": "app_config_get", mcpArgumentsKey: map[string]any{}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var cfgResp struct {
		Result struct {
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &cfgResp))
	require.Equal(t, false, cfgResp.Result.StructuredContent["readonly"])
	require.NotEmpty(t, cfgResp.Result.StructuredContent["tenantId"])

	// reporting_spend_summary returns both content and structuredContent.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          7,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey:  map[string]any{"name": "reporting_spend_summary", mcpArgumentsKey: map[string]any{}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var spendResp struct {
		Result struct {
			Content           []map[string]any `json:"content"`
			StructuredContent map[string]any   `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &spendResp))
	require.NotEmpty(t, spendResp.Result.Content)
	require.Contains(t, spendResp.Result.StructuredContent, "totalSpend")

	// Disabling AppsEnabled hides _meta.ui, app-only tools, and ui:// resources.
	a.conf.MCP.AppsEnabled = false
	rNoApps := chi.NewMux()
	a.mountMCPRoutes(rNoApps, false)

	rec = mcpPost(rNoApps, apiKeyTok, map[string]any{mcpJSONRPCKey: "2.0", "id": 8, mcpMethodKey: mcpToolsList})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "app_config_get")
	require.NotContains(t, rec.Body.String(), "items_thumbnail_get")
	require.NotContains(t, rec.Body.String(), "ui://homebox/")

	rec = mcpPost(rNoApps, apiKeyTok, map[string]any{mcpJSONRPCKey: "2.0", "id": 9, mcpMethodKey: "resources/list"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "ui://homebox/")
}

func TestMCPRegressionFixes(t *testing.T) {
	a, r, sessionTok, apiKeyTok := newMCPTestRouter(t)
	usr, err := a.services.User.GetSelf(context.Background(), sessionTok)
	require.NoError(t, err)
	gid := usr.DefaultGroupID

	// 1. #3: List-returning tool (tags_list) must NOT emit structuredContent ([] breaks strict clients).
	rec := mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          100,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey:  map[string]any{"name": "tags_list", mcpArgumentsKey: map[string]any{}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var rawResp struct {
		Result map[string]any `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rawResp))
	_, hasStructured := rawResp.Result["structuredContent"]
	require.False(t, hasStructured, "array-returning tool must not emit structuredContent")

	// 2. #5 & #9: Create a location, nested item with purchase date, and verify spend summary resolves location + chronological months.
	loc, err := a.repos.Entities.CreateContainer(context.Background(), gid, repo.EntityCreate{Name: "Garage"})
	require.NoError(t, err)

	item1, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:     "Air Compressor",
		Quantity: 1,
		ParentID: loc.ID,
	})
	require.NoError(t, err)
	upd := repo.EntityUpdate{
		ID:            item1.ID,
		Name:          item1.Name,
		Quantity:      1,
		ParentID:      loc.ID,
		PurchasePrice: 250,
		PurchaseFrom:  "Harbor Freight",
	}
	require.NoError(t, upd.PurchaseDate.UnmarshalJSON([]byte(`"2025-01-15"`)))
	_, err = a.repos.Entities.UpdateByGroup(context.Background(), gid, upd)
	require.NoError(t, err)

	item2, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:     "Impact Wrench",
		Quantity: 1,
		ParentID: loc.ID,
	})
	require.NoError(t, err)
	upd2 := repo.EntityUpdate{
		ID:            item2.ID,
		Name:          item2.Name,
		Quantity:      1,
		ParentID:      loc.ID,
		PurchasePrice: 150,
		PurchaseFrom:  "Harbor Freight",
	}
	require.NoError(t, upd2.PurchaseDate.UnmarshalJSON([]byte(`"2025-03-10"`)))
	_, err = a.repos.Entities.UpdateByGroup(context.Background(), gid, upd2)
	require.NoError(t, err)

	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          101,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "reporting_spend_summary",
			mcpArgumentsKey: map[string]any{"locationIds": []string{loc.ID.String()}, "topN": 1},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var spendResp struct {
		Result struct {
			StructuredContent struct {
				Matched    int     `json:"matched"`
				TotalSpend float64 `json:"totalSpend"`
				ByLocation []struct {
					Key   string  `json:"key"`
					Label string  `json:"label"`
					Total float64 `json:"total"`
				} `json:"byLocation"`
				ByMonth []struct {
					Key   string  `json:"key"`
					Total float64 `json:"total"`
				} `json:"byMonth"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &spendResp))
	sc := spendResp.Result.StructuredContent
	require.Equal(t, 2, sc.Matched)
	require.InDelta(t, 400.0, sc.TotalSpend, 0.001)
	require.Len(t, sc.ByLocation, 1)
	require.Equal(t, loc.ID.String(), sc.ByLocation[0].Key)
	require.Equal(t, "Garage", sc.ByLocation[0].Label)
	// Chronological months must NOT be truncated by topN=1, and must include the empty 2025-02 gap.
	require.Len(t, sc.ByMonth, 3)
	require.Equal(t, "2025-01", sc.ByMonth[0].Key)
	require.Equal(t, "2025-02", sc.ByMonth[1].Key)
	require.InDelta(t, 0.0, sc.ByMonth[1].Total, 0.001)
	require.Equal(t, "2025-03", sc.ByMonth[2].Key)

	// Explicit location override: item inside a box in Garage overridden to Attic.
	attic, err := a.repos.Entities.CreateContainer(context.Background(), gid, repo.EntityCreate{Name: "Attic"})
	require.NoError(t, err)
	box, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:     "Storage Box",
		Quantity: 1,
		ParentID: loc.ID,
	})
	require.NoError(t, err)
	overrideItem, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:       "Holiday Lights",
		Quantity:   1,
		ParentID:   box.ID,
		LocationID: attic.ID,
	})
	require.NoError(t, err)
	updOverride := repo.EntityUpdate{
		ID:            overrideItem.ID,
		Name:          overrideItem.Name,
		Quantity:      1,
		ParentID:      box.ID,
		LocationID:    attic.ID,
		PurchasePrice: 100,
	}
	require.NoError(t, updOverride.PurchaseDate.UnmarshalJSON([]byte(`"2025-02-10"`)))
	_, err = a.repos.Entities.UpdateByGroup(context.Background(), gid, updOverride)
	require.NoError(t, err)

	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          103,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "reporting_spend_summary",
			mcpArgumentsKey: map[string]any{"locationIds": []string{attic.ID.String()}},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var atticResp struct {
		Result struct {
			StructuredContent struct {
				Matched    int     `json:"matched"`
				TotalSpend float64 `json:"totalSpend"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &atticResp))
	require.Equal(t, 1, atticResp.Result.StructuredContent.Matched)
	require.InDelta(t, 100.0, atticResp.Result.StructuredContent.TotalSpend, 0.001)

	// reporting_spend_items matches the exact summary bucket + date filter.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          104,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name": "reporting_spend_items",
			mcpArgumentsKey: map[string]any{
				"dimension": "location",
				"key":       attic.ID.String(),
				"startDate": "2025-02-01",
				"endDate":   "2025-02-28",
			},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var drillResp struct {
		Result struct {
			StructuredContent struct {
				Total int `json:"total"`
				Items []struct {
					Name         string `json:"name"`
					LocationName string `json:"locationName"`
				} `json:"items"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &drillResp))
	require.Equal(t, 1, drillResp.Result.StructuredContent.Total)
	require.Equal(t, "Holiday Lights", drillResp.Result.StructuredContent.Items[0].Name)
	require.Equal(t, "Attic", drillResp.Result.StructuredContent.Items[0].LocationName)

	// Child inside a box overridden to Attic (without its own override) inherits Garage,
	// matching Homebox's resolveEntityLocation semantics.
	overriddenBox, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:       "Overridden Box",
		Quantity:   1,
		ParentID:   box.ID,
		LocationID: attic.ID,
	})
	require.NoError(t, err)
	childInOverriddenBox, err := a.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{
		Name:     "Cable Bundle",
		Quantity: 1,
		ParentID: overriddenBox.ID,
	})
	require.NoError(t, err)
	updChild := repo.EntityUpdate{
		ID:            childInOverriddenBox.ID,
		Name:          childInOverriddenBox.Name,
		Quantity:      1,
		ParentID:      overriddenBox.ID,
		PurchasePrice: 25,
	}
	_, err = a.repos.Entities.UpdateByGroup(context.Background(), gid, updChild)
	require.NoError(t, err)

	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          105,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name": "reporting_spend_items",
			mcpArgumentsKey: map[string]any{
				"dimension": "location",
				"key":       loc.ID.String(),
			},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var garageDrillResp struct {
		Result struct {
			StructuredContent struct {
				Items []struct {
					Name         string `json:"name"`
					LocationName string `json:"locationName"`
				} `json:"items"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &garageDrillResp))
	foundCable := false
	for _, it := range garageDrillResp.Result.StructuredContent.Items {
		if it.Name == "Cable Bundle" {
			foundCable = true
			require.Equal(t, "Garage", it.LocationName)
		}
	}
	require.True(t, foundCable, "child in box overridden to Attic should inherit Garage")

	// 3. #4 & #10: items_thumbnail_get returns short text in content and dataUrl only in structuredContent.
	rec = mcpPost(r, apiKeyTok, map[string]any{
		mcpJSONRPCKey: "2.0",
		"id":          102,
		mcpMethodKey:  mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "items_thumbnail_get",
			mcpArgumentsKey: map[string]any{"id": item1.ID.String()},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var thumbResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &thumbResp))
	require.NotEmpty(t, thumbResp.Result.Content)
	require.Equal(t, "No thumbnail available", thumbResp.Result.Content[0].Text)
	require.Equal(t, item1.ID.String(), thumbResp.Result.StructuredContent["entityId"])
}
