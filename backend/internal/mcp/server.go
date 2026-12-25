package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/apps"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

const (
	ServerName    = "homebox"
	ServerVersion = "1.0.0"
)

// AuthResult describes the authenticated Homebox user resolved from a Bearer token.
type AuthResult struct {
	User            *repo.UserOut
	IsAPIKey        bool
	FederatedCredID uuid.UUID
}

// TokenVerifier validates a raw Homebox credential (session token, API key,
// or workload identity federated token). Return (nil, nil) if the token is not
// recognized/valid.
type TokenVerifier func(ctx context.Context, rawToken string) (*AuthResult, error)

// ServerOptions configures the mounted Streamable HTTP MCP handler.
type ServerOptions struct {
	Env            *tools.Env
	OAuthProvider  *oauth.Provider
	TokenVerifier  TokenVerifier
	AppBase        string
	BodyLimitBytes int64
	BaseURL        func(r *http.Request) string
	// IsSecure reports whether r arrived over HTTPS (respecting TrustProxy).
	IsSecure func(r *http.Request) bool
}

// ResultToContent converts a tool handler return value into MCP content blocks.
func ResultToContent(result any) []sdkmcp.Content {
	if result == nil {
		return []sdkmcp.Content{&sdkmcp.TextContent{Text: "OK"}}
	}
	if s, ok := result.(string); ok {
		return []sdkmcp.Content{&sdkmcp.TextContent{Text: s}}
	}
	if tcr, ok := result.(tools.ToolContentResult); ok {
		return toolContentToBlocks(tcr)
	}
	if tcr, ok := result.(*tools.ToolContentResult); ok && tcr != nil {
		return toolContentToBlocks(*tcr)
	}
	if bin, ok := result.(tools.BinaryContent); ok {
		return binaryToBlocks(bin)
	}
	if bin, ok := result.(*tools.BinaryContent); ok && bin != nil {
		return binaryToBlocks(*bin)
	}
	b, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return []sdkmcp.Content{&sdkmcp.TextContent{Text: fmt.Sprint(result)}}
	}
	return []sdkmcp.Content{&sdkmcp.TextContent{Text: string(b)}}
}

func toolContentToBlocks(tcr tools.ToolContentResult) []sdkmcp.Content {
	text := tcr.TextSummary
	if text == "" {
		b, err := json.MarshalIndent(tcr.Value, "", "  ")
		text = string(b)
		if err != nil {
			text = fmt.Sprint(tcr.Value)
		}
	}
	blocks := make([]sdkmcp.Content, 0, 1+len(tcr.Binaries))
	blocks = append(blocks, &sdkmcp.TextContent{Text: text})
	for _, bin := range tcr.Binaries {
		blocks = append(blocks, binaryToBlocks(bin)...)
	}
	return blocks
}

func binaryToBlocks(bin tools.BinaryContent) []sdkmcp.Content {
	if strings.HasPrefix(bin.MimeType, "image/") {
		return []sdkmcp.Content{&sdkmcp.ImageContent{
			Data:     bin.Data,
			MIMEType: bin.MimeType,
		}}
	}
	return []sdkmcp.Content{&sdkmcp.EmbeddedResource{
		Resource: &sdkmcp.ResourceContents{
			URI:      bin.URI,
			MIMEType: bin.MimeType,
			Blob:     bin.Data,
		},
	}}
}

// resultToStructured extracts structuredContent from a tool result only when
// it marshals to a JSON object ({...}). Per MCP 2025-06-18 CallToolResultSchema,
// arrays and null are rejected by strict clients such as the TypeScript SDK.
func resultToStructured(result any) any {
	if result == nil {
		return nil
	}
	switch v := result.(type) {
	case string, tools.BinaryContent, *tools.BinaryContent:
		return nil
	case tools.ToolContentResult:
		return resultToStructured(v.Value)
	case *tools.ToolContentResult:
		if v == nil {
			return nil
		}
		return resultToStructured(v.Value)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		trimmed := strings.TrimSpace(string(b))
		if !strings.HasPrefix(trimmed, "{") {
			return nil
		}
		return v
	}
}

var missingBundleWarnOnce sync.Once

// requiredOAuthScope assigns every tool to a delegated authorization boundary.
// Account deletion is intentionally unavailable because OAuth consent is not
// an independent step-up confirmation for permanently deleting the account.
func requiredOAuthScope(tool tools.ToolDef) string {
	switch {
	case tool.Name == "users_self_delete":
		return ""
	case strings.HasPrefix(tool.Name, "users_"):
		if tool.Write {
			return oauth.ScopeAccountWrite
		}
		return oauth.ScopeAccountRead
	case strings.HasPrefix(tool.Name, "group_"):
		if tool.Name == "group_delete" {
			return oauth.ScopeGroupsDelete
		}
		if tool.Write {
			return oauth.ScopeGroupsWrite
		}
		return oauth.ScopeGroupsRead
	case strings.HasPrefix(tool.Name, "notifiers_"):
		if tool.Name == "notifiers_delete" {
			return oauth.ScopeNotifiersDelete
		}
		if tool.Write {
			return oauth.ScopeNotifiersWrite
		}
		return oauth.ScopeNotifiersRead
	case tool.Annotations != nil && tool.Annotations.Destructive,
		strings.HasSuffix(tool.Name, "_delete"):
		return oauth.ScopeInventoryDelete
	case tool.Write:
		return oauth.ScopeInventoryWrite
	default:
		return oauth.ScopeInventoryRead
	}
}

func oauthTools(active []tools.ToolDef, scopes []string) []tools.ToolDef {
	filtered := make([]tools.ToolDef, 0, len(active))
	for _, tool := range active {
		required := requiredOAuthScope(tool)
		if required != "" && oauth.ScopeAllows(scopes, required) {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}

// BuildServer creates an MCP server instance registered with all active tools
// and (when AppsEnabled and bundles are embedded) MCP App UI resources.
func BuildServer(env *tools.Env) *sdkmcp.Server {
	return buildServer(env, nil, false)
}

func buildServer(env *tools.Env, scopes []string, delegated bool) *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    ServerName,
		Version: ServerVersion,
	}, nil)

	availableApps := map[string]bool{}
	var missingBundles []string
	if env.Config.AppsEnabled {
		for _, app := range apps.Registry() {
			if !apps.HasBundle(app.File) {
				missingBundles = append(missingBundles, app.File)
				continue
			}
			res := app
			availableApps[res.URI] = true
			server.AddResource(&sdkmcp.Resource{
				URI:         res.URI,
				Name:        res.Name,
				Title:       res.Title,
				Description: res.Description,
				MIMEType:    apps.MIMEType,
				Meta:        sdkmcp.Meta(apps.DefaultCSPMeta(res.PrefersBorder)),
			}, func(_ context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
				html, err := apps.ReadHTML(res.File)
				if err != nil {
					return nil, err
				}
				return &sdkmcp.ReadResourceResult{
					Contents: []*sdkmcp.ResourceContents{
						{
							URI:      req.Params.URI,
							MIMEType: apps.MIMEType,
							Text:     html,
							Meta:     sdkmcp.Meta(apps.DefaultCSPMeta(res.PrefersBorder)),
						},
					},
				}, nil
			})
		}
		if len(missingBundles) > 0 {
			missingBundleWarnOnce.Do(func() {
				log.Warn().Strs("files", missingBundles).Msg("MCP App bundle(s) not embedded; skipping UI resources")
			})
		}
	}

	hasAnyApp := len(availableApps) > 0

	activeTools := tools.ActiveTools(env)
	if delegated {
		activeTools = oauthTools(activeTools, scopes)
	}
	for _, t := range activeTools {
		tool := t
		// If no MCP App bundles are embedded in this binary, omit app-only tools cleanly.
		if tool.UI.IsAppOnly() && !hasAnyApp {
			continue
		}
		desc := tool.Description
		if tool.Write {
			if tool.Annotations != nil && tool.Annotations.Destructive {
				desc = "[write] [destructive] " + desc
			} else {
				desc = "[write] " + desc
			}
		}
		sdkTool := &sdkmcp.Tool{
			Name:         tool.Name,
			Title:        tool.Name,
			Description:  desc,
			InputSchema:  tool.InputSchema,
			OutputSchema: tool.OutputSchema,
		}
		if tool.Annotations != nil {
			dh := tool.Annotations.Destructive
			ow := tool.Annotations.OpenWorld
			sdkTool.Annotations = &sdkmcp.ToolAnnotations{
				ReadOnlyHint:    tool.Annotations.ReadOnly,
				DestructiveHint: &dh,
				IdempotentHint:  tool.Annotations.Idempotent,
				OpenWorldHint:   &ow,
			}
		} else {
			dh := false
			ow := false
			sdkTool.Annotations = &sdkmcp.ToolAnnotations{
				ReadOnlyHint:    !tool.Write,
				DestructiveHint: &dh,
				OpenWorldHint:   &ow,
			}
		}
		if env.Config.AppsEnabled && tool.UI != nil {
			uiMeta := map[string]any{}
			if tool.UI.ResourceURI != "" && availableApps[tool.UI.ResourceURI] {
				uiMeta["resourceUri"] = tool.UI.ResourceURI
			}
			if len(tool.UI.Visibility) > 0 && hasAnyApp {
				uiMeta["visibility"] = tool.UI.Visibility
			}
			if len(uiMeta) > 0 {
				sdkTool.Meta = sdkmcp.Meta{"ui": uiMeta}
			}
		}
		server.AddTool(sdkTool, toolHandler(env, tool))
	}

	for _, t := range codemodeTools(env, activeTools) {
		tool := t
		desc := tool.Description
		if tool.Write {
			desc = "[write] " + desc
		}
		server.AddTool(&sdkmcp.Tool{
			Name:        tool.Name,
			Title:       tool.Name,
			Description: desc,
			InputSchema: tool.InputSchema,
			Annotations: codemodeAnnotations(tool.Write),
		}, toolHandler(env, tool))
	}

	return server
}

func toolError(msg string) *sdkmcp.CallToolResult {
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "Error: " + msg}},
		IsError: true,
	}
}

func structuredToolError(se *tools.StructuredError) *sdkmcp.CallToolResult {
	b, err := json.Marshal(se)
	if err != nil {
		return toolError(se.Message)
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(b)}},
		IsError: true,
	}
}

// toolHandler adapts a ToolDef to the SDK. Server.AddTool leaves argument
// validation to the caller, and the SDK runs handlers in its own goroutines, out
// of reach of the router's recoverer, so both are handled here.
func toolHandler(env *tools.Env, tool tools.ToolDef) sdkmcp.ToolHandler {
	return func(ctx context.Context, req *sdkmcp.CallToolRequest) (res *sdkmcp.CallToolResult, _ error) {
		started := time.Now()
		defer func() {
			if rec := recover(); rec != nil {
				log.Error().
					Str("tool", tool.Name).
					Interface("panic", rec).
					Bytes("stack", debug.Stack()).
					Msg("MCP tool panicked")
				res = toolError("internal error while running " + tool.Name)
			}
		}()

		if scopes, delegated := oauth.GrantScopesFromContext(ctx); delegated && !isCodemodeTool(tool.Name) {
			required := requiredOAuthScope(tool)
			if required == "" || !oauth.ScopeAllows(scopes, required) {
				return structuredToolError(tools.NewStructuredError("insufficient_scope", "OAuth grant does not authorize "+tool.Name)), nil
			}
		}

		if env != nil && env.Config.ToolAttempt != nil {
			if retryAfter, rlErr := env.Config.ToolAttempt(ctx, tool.Name, tool.Write); rlErr != nil {
				retrySec := 0
				if retryAfter > 0 {
					retrySec = int(math.Ceil(retryAfter.Seconds()))
				}
				return structuredToolError(&tools.StructuredError{
					Code:              "rate_limited",
					Message:           rlErr.Error(),
					RetryAfterSeconds: retrySec,
				}), nil
			}
		}

		var raw json.RawMessage
		if req != nil && req.Params != nil {
			raw = req.Params.Arguments
		}
		args, err := parseArguments(tool, raw)
		if err != nil {
			log.Warn().Str("tool", tool.Name).Err(err).Msg("MCP tool invalid arguments")
			return structuredToolError(tools.NewStructuredError("validation_error", "invalid arguments: "+err.Error())), nil
		}

		result, err := tool.Handler(ctx, args)
		if err != nil {
			log.Debug().
				Str("tool", tool.Name).
				Bool("write", tool.Write).
				Dur("duration", time.Since(started)).
				Err(err).
				Msg("MCP tool call failed")
			var se *tools.StructuredError
			if errors.As(err, &se) {
				return structuredToolError(se), nil
			}
			return toolError(err.Error()), nil
		}

		log.Debug().
			Str("tool", tool.Name).
			Bool("write", tool.Write).
			Dur("duration", time.Since(started)).
			Msg("MCP tool call completed")
		return &sdkmcp.CallToolResult{
			Content:           ResultToContent(result),
			StructuredContent: resultToStructured(result),
		}, nil
	}
}

// BuildHTTPHandler builds the authenticated Streamable HTTP handler for /mcp.
// Only Authorization: Bearer headers are accepted (never cookies or query params).
func BuildHTTPHandler(opts ServerOptions) http.Handler {
	mcpHandler := sdkmcp.NewStreamableHTTPHandler(func(req *http.Request) *sdkmcp.Server {
		scopes, delegated := oauth.GrantScopesFromContext(req.Context())
		return buildServer(opts.Env, scopes, delegated)
	}, &sdkmcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		MaxRequestBodyBytes:        opts.BodyLimitBytes,
		DisableLocalhostProtection: true,
	})

	resourcePath := oauth.ResourcePath(opts.AppBase)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := oauth.RequestOrigin(r, opts.BaseURL, opts.IsSecure)
		expectedResource := origin + resourcePath
		metadataURL := oauth.ProtectedResourceMetadataURL(origin, opts.AppBase)

		writeUnauthorized := func(invalid bool) {
			if metadataURL != "" {
				errPart := ""
				if invalid {
					errPart = `error="invalid_token", `
				}
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer %sresource_metadata="%s"`, errPart, metadataURL))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
		}

		rawBearer := oauth.ExtractBearerToken(r.Header.Get("Authorization"))
		if rawBearer == "" {
			writeUnauthorized(false)
			return
		}

		hbToken := rawBearer
		var grantScopes []string
		delegated := false
		authRes, err := opts.TokenVerifier(r.Context(), hbToken)
		if err != nil {
			log.Error().Err(err).Msg("MCP token verification failed")
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// If not directly a Homebox token, try unsealing as an MCP OAuth access token.
		if authRes == nil && opts.OAuthProvider != nil {
			if info, vErr := opts.OAuthProvider.VerifyAccessToken(rawBearer, expectedResource); vErr == nil {
				hbToken = info.HomeboxToken
				grantScopes = info.Scopes
				delegated = true
				authRes, err = opts.TokenVerifier(r.Context(), hbToken)
				if err != nil {
					log.Error().Err(err).Msg("MCP OAuth token verification failed")
					http.Error(w, "internal server error", http.StatusInternalServerError)
					return
				}
			}
		}

		if authRes == nil || authRes.User == nil {
			writeUnauthorized(true)
			return
		}

		// Resolve target tenant group (X-Tenant header or default group).
		tenantID := authRes.User.DefaultGroupID
		if tenantHeader := strings.TrimSpace(r.Header.Get("X-Tenant")); tenantHeader != "" {
			parsed, parseErr := uuid.Parse(tenantHeader)
			if parseErr != nil {
				http.Error(w, "invalid X-Tenant header format", http.StatusBadRequest)
				return
			}
			tenantID = parsed
		}
		hasAccess := false
		for _, gid := range authRes.User.GroupIDs {
			if gid == tenantID {
				hasAccess = true
				break
			}
		}
		if !hasAccess {
			http.Error(w, "user does not have access to the requested tenant", http.StatusForbidden)
			return
		}

		ctx := services.SetUserCtx(tools.WithOrigin(r.Context(), origin), authRes.User, hbToken)
		ctx = services.SetTenantCtx(ctx, tenantID)
		if delegated {
			ctx = oauth.WithGrantScopes(ctx, grantScopes)
		}
		if authRes.IsAPIKey {
			ctx = services.SetAPIKeyAuth(ctx)
		}
		if authRes.FederatedCredID != uuid.Nil {
			ctx = services.SetAPIKeyAuth(ctx)
			ctx = services.SetWorkloadIdentityAuth(ctx, authRes.FederatedCredID)
		}

		mcpHandler.ServeHTTP(w, r.WithContext(ctx))
	})
}
