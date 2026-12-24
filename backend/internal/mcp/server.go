package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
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
	b, err := json.MarshalIndent(tcr.Value, "", "  ")
	text := string(b)
	if err != nil {
		text = fmt.Sprint(tcr.Value)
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

// BuildServer creates an MCP server instance registered with all active tools.
func BuildServer(env *tools.Env) *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    ServerName,
		Version: ServerVersion,
	}, nil)

	for _, t := range tools.ActiveTools(env) {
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
		}, toolHandler(tool))
	}

	return server
}

func toolError(msg string) *sdkmcp.CallToolResult {
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "Error: " + msg}},
		IsError: true,
	}
}

// toolHandler adapts a ToolDef to the SDK. Server.AddTool leaves argument
// validation to the caller, and the SDK runs handlers in its own goroutines, out
// of reach of the router's recoverer, so both are handled here.
func toolHandler(tool tools.ToolDef) sdkmcp.ToolHandler {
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

		var raw json.RawMessage
		if req != nil && req.Params != nil {
			raw = req.Params.Arguments
		}
		args, err := parseArguments(tool, raw)
		if err != nil {
			log.Warn().Str("tool", tool.Name).Err(err).Msg("MCP tool invalid arguments")
			return toolError("invalid arguments: " + err.Error()), nil
		}

		result, err := tool.Handler(ctx, args)
		if err != nil {
			log.Debug().
				Str("tool", tool.Name).
				Bool("write", tool.Write).
				Dur("duration", time.Since(started)).
				Err(err).
				Msg("MCP tool call failed")
			return toolError(err.Error()), nil
		}

		log.Debug().
			Str("tool", tool.Name).
			Bool("write", tool.Write).
			Dur("duration", time.Since(started)).
			Msg("MCP tool call completed")
		return &sdkmcp.CallToolResult{
			Content: ResultToContent(result),
		}, nil
	}
}

// BuildHTTPHandler builds the authenticated Streamable HTTP handler for /mcp.
// Only Authorization: Bearer headers are accepted (never cookies or query params).
func BuildHTTPHandler(opts ServerOptions) http.Handler {
	mcpHandler := sdkmcp.NewStreamableHTTPHandler(func(_ *http.Request) *sdkmcp.Server {
		return BuildServer(opts.Env)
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
