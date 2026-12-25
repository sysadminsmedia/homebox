package oauth

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const (
	errCodeInvalidRequest        = "invalid_request"
	errDescInvalidRequest        = "This authorization request is invalid or has expired"
	errCodeInvalidClientMetadata = "invalid_client_metadata"
	errCodeInvalidGrant          = "invalid_grant"
	maxOAuthJSONBody             = 16 * 1024
)

// RouterOptions configures how OAuth 2.0 routes are mounted on the chi router.
type RouterOptions struct {
	// AppBase is the normalized Homebox web base path (e.g. "/" or "/homebox/").
	AppBase string
	// ResourceName is advertised in RFC 9728 Protected Resource Metadata.
	ResourceName string
	// AllowLocalLogin controls whether password/passkey login is enabled.
	AllowLocalLogin bool
	// OIDCEnabled controls whether the OIDC sign-in button is shown.
	OIDCEnabled bool
	// OIDCAutoRedirect redirects straight to OIDC when local login is disabled
	// and there is no existing session.
	OIDCAutoRedirect bool
	// OIDCButtonText labels the OIDC sign-in button.
	OIDCButtonText string
	// BaseURL resolves the trusted external origin (scheme://host) for r, or ""
	// if unavailable.
	BaseURL func(r *http.Request) string
	// ReadSessionCookie extracts the Homebox session token from r's cookies.
	ReadSessionCookie func(r *http.Request) string
	// Auth bridges session verification and grant creation to Homebox's UserService.
	Auth Authenticator
	// Provider manages OAuth client registrations, pending requests, codes, and sealed tokens.
	Provider *Provider
	// IsSecure reports whether r arrived over HTTPS (respecting TrustProxy).
	IsSecure func(r *http.Request) bool
	// ClientIP returns the trusted client address used to key rate limits.
	ClientIP func(r *http.Request) string
}

type (
	oauthScopeItem struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}

	oauthRequestMeta struct {
		ClientName      string           `json:"clientName"`
		RedirectHost    string           `json:"redirectHost"`
		Scopes          []oauthScopeItem `json:"scopes,omitempty"`
		AvailableScopes []oauthScopeItem `json:"availableScopes,omitempty"`
		SessionEmail    string           `json:"sessionEmail,omitempty"`
		ConsentNonce    string           `json:"consentNonce,omitempty"`
		ExpiresAt       time.Time        `json:"expiresAt"`
	}

	oauthConsentBody struct {
		Request      string   `json:"request"`
		ConsentNonce string   `json:"consentNonce"`
		Scopes       []string `json:"scopes,omitempty"`
	}

	oauthDenyBody struct {
		Request string `json:"request"`
	}

	oauthRedirectResponse struct {
		RedirectURL string `json:"redirectUrl"`
	}
)

// ResourcePath returns the normalized MCP resource path (e.g. "/mcp" or "/homebox/mcp").
func ResourcePath(appBase string) string {
	return strings.TrimRight(appBase, "/") + "/mcp"
}

// ProtectedResourceMetadataURL returns the RFC 9728 metadata URL for the MCP endpoint.
func ProtectedResourceMetadataURL(origin, appBase string) string {
	origin = strings.TrimRight(origin, "/")
	if origin == "" {
		return ""
	}
	return origin + "/.well-known/oauth-protected-resource" + ResourcePath(appBase)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOAuthError(w http.ResponseWriter, err error) {
	if oe, ok := AsOAuthError(err); ok {
		status := oe.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, oe)
		return
	}
	writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: err.Error()})
}

func setNoStoreHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func redirectHost(redirectURI string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}
	return u.Host
}

func buildRedirectURL(redirectURI string, params url.Values) (string, error) {
	if err := validateRedirectURI(redirectURI); err != nil {
		return "", err
	}
	target, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	q := target.Query()
	for k, vals := range params {
		for _, v := range vals {
			q.Set(k, v)
		}
	}
	target.RawQuery = q.Encode()
	return target.String(), nil
}

func isSecureRequest(r *http.Request, opts RouterOptions) bool {
	if opts.IsSecure != nil {
		return opts.IsSecure(r)
	}
	return r.TLS != nil
}

// MountRoutes registers RFC 9728 / RFC 8414 discovery endpoints at the origin
// root and all interactive/API OAuth endpoints under <appBase>mcp/oauth/*.
func MountRoutes(r chi.Router, opts RouterOptions) { //nolint:gocyclo // declarative route mounting
	base := strings.TrimRight(opts.AppBase, "/")
	appRoot := cookiePath(opts.AppBase)
	resourcePath := ResourcePath(opts.AppBase)
	oauthPrefix := base + "/mcp/oauth"
	oidcLoginPath := base + "/api/v1/users/login/oidc"

	authLimiter := NewKeyedLimiter(100, 15*time.Minute)
	regLimiter := NewKeyedLimiter(20, 15*time.Minute)

	clientIP := func(req *http.Request) string {
		if opts.ClientIP != nil {
			return opts.ClientIP(req)
		}
		host, _, err := net.SplitHostPort(req.RemoteAddr)
		if err != nil {
			return req.RemoteAddr
		}
		return host
	}

	originFor := func(req *http.Request) string {
		return RequestOrigin(req, opts.BaseURL, opts.IsSecure)
	}

	secureCookies := func(req *http.Request) bool {
		return isSecureRequest(req, opts) || strings.HasPrefix(originFor(req), "https://")
	}

	sessionUser := func(req *http.Request) (*SessionUser, string) {
		if opts.ReadSessionCookie == nil || opts.Auth == nil {
			return nil, ""
		}
		cookieTok := opts.ReadSessionCookie(req)
		if cookieTok == "" {
			return nil, ""
		}
		su, ok := opts.Auth.SessionFromRequest(req.Context(), cookieTok)
		if !ok || su == nil {
			return nil, ""
		}
		return su, cookieTok
	}

	redirectToError := func(w http.ResponseWriter, req *http.Request, code string) {
		setNoStoreHeaders(w)
		http.Redirect(w, req, appRoot+"?oauth_error="+url.QueryEscape(code), http.StatusFound)
	}

	// RFC 9728 Protected Resource Metadata
	prmHandler := func(w http.ResponseWriter, req *http.Request) {
		origin := originFor(req)
		writeJSON(w, http.StatusOK, map[string]any{
			"resource":              origin + resourcePath,
			"authorization_servers": []string{origin},
			"resource_name":         opts.ResourceName,
			"scopes_supported":      SupportedScopes(),
		})
	}
	r.Get("/.well-known/oauth-protected-resource", prmHandler)
	r.Get("/.well-known/oauth-protected-resource"+resourcePath, prmHandler)

	// RFC 8414 Authorization Server Metadata
	r.Get("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, req *http.Request) {
		origin := originFor(req)
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                origin,
			"authorization_endpoint":                origin + oauthPrefix + "/authorize",
			"token_endpoint":                        origin + oauthPrefix + "/token",
			"registration_endpoint":                 origin + oauthPrefix + "/register",
			"response_types_supported":              []string{"code"},
			"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_post", "none"},
			"scopes_supported":                      SupportedScopes(),
		})
	})

	// Reserve the /mcp/oauth namespace so unknown paths/methods (including the
	// removed POST /mcp/oauth/login) always return JSON 404/405 instead of
	// falling through to the outer router's 200 text/html SPA fallback.
	r.Route(oauthPrefix, func(or chi.Router) {
		or.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			setNoStoreHeaders(w)
			writeJSON(w, http.StatusNotFound, OAuthError{Code: "not_found", Description: "Unknown OAuth endpoint"})
		})
		or.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			setNoStoreHeaders(w)
			writeJSON(w, http.StatusMethodNotAllowed, OAuthError{Code: "method_not_allowed", Description: "Method not allowed"})
		})

		// RFC 7591 Dynamic Client Registration
		or.Post("/register", func(w http.ResponseWriter, req *http.Request) {
			if !regLimiter.Allow(clientIP(req)) {
				writeJSON(w, http.StatusTooManyRequests, OAuthError{Code: "too_many_requests"})
				return
			}
			req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
			var meta ClientMetadata
			if err := json.NewDecoder(req.Body).Decode(&meta); err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeJSON(w, http.StatusRequestEntityTooLarge, OAuthError{Code: errCodeInvalidClientMetadata, Description: "Request body too large"})
					return
				}
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidClientMetadata, Description: "Invalid JSON body"})
				return
			}
			info, err := opts.Provider.RegisterClient(meta)
			if err != nil {
				writeOAuthError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, info)
		})

		// Authorization Endpoint -> redirects to regular Homebox SPA login/consent screen
		or.Get("/authorize", func(w http.ResponseWriter, req *http.Request) {
			if !authLimiter.Allow(clientIP(req)) {
				writeJSON(w, http.StatusTooManyRequests, OAuthError{Code: "too_many_requests"})
				return
			}
			q := req.URL.Query()
			clientID := q.Get("client_id")
			client, ok := opts.Provider.GetClient(clientID)
			if !ok {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_client", Description: "Unknown client_id"})
				return
			}

			redirectURI := q.Get("redirect_uri")
			redirectSupplied := redirectURI != ""
			if !redirectSupplied {
				if len(client.RedirectURIs) == 1 {
					redirectURI = client.RedirectURIs[0]
				} else {
					writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "redirect_uri is required"})
					return
				}
			} else if !slices.Contains(client.RedirectURIs, redirectURI) {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Unregistered redirect_uri"})
				return
			}

			// Re-validate redirect_uri at authorize time to harden legacy stateless clients.
			if err := validateRedirectURI(redirectURI); err != nil {
				writeOAuthError(w, err)
				return
			}

			if q.Get("response_type") != "code" {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "unsupported_response_type", Description: "Only response_type=code is supported"})
				return
			}
			codeChallenge := q.Get("code_challenge")
			if q.Get("code_challenge_method") != "S256" || !validatePKCEChallenge(codeChallenge) {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Canonical PKCE S256 code_challenge is required"})
				return
			}

			expectedResource := originFor(req) + resourcePath
			if requested := q.Get("resource"); requested != "" && requested != expectedResource {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_target", Description: "Unknown resource"})
				return
			}
			scopes, err := ParseRequestedScopes(q.Get("scope"))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_scope", Description: err.Error()})
				return
			}

			pending := PendingRequest{
				ClientID:            client.ClientID,
				RedirectURI:         redirectURI,
				RedirectURISupplied: redirectSupplied,
				CodeChallenge:       codeChallenge,
				Resource:            expectedResource,
				Scopes:              scopes,
				State:               q.Get("state"),
				Binding:             ensureBinding(w, req, opts.AppBase, secureCookies(req)),
			}
			handle, _, err := opts.Provider.StorePendingRequest(pending)
			if err != nil {
				writeOAuthError(w, err)
				return
			}

			su, _ := sessionUser(req)
			setNoStoreHeaders(w)
			if su == nil && opts.OIDCEnabled && opts.OIDCAutoRedirect && !opts.AllowLocalLogin {
				http.Redirect(w, req, oauthPrefix+"/oidc?request="+url.QueryEscape(handle), http.StatusFound)
				return
			}

			http.Redirect(w, req, appRoot+"?oauth_request="+url.QueryEscape(handle), http.StatusFound)
		})

		// Metadata endpoint for the regular Homebox SPA login / consent screen.
		or.Get("/request", func(w http.ResponseWriter, req *http.Request) {
			setNoStoreHeaders(w)
			handle := req.URL.Query().Get("request")
			pending, expiresAt, ok := opts.Provider.PeekPendingRequest(handle)
			if !ok || !bindingMatches(req, pending) {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: errDescInvalidRequest})
				return
			}

			clientName := ""
			if c, ok := opts.Provider.GetClient(pending.ClientID); ok {
				clientName = c.ClientName
			}

			scopes := make([]oauthScopeItem, 0, len(pending.Scopes))
			for _, s := range pending.Scopes {
				scopes = append(scopes, oauthScopeItem{
					Name:        s,
					Description: ScopeDescription(s),
				})
			}

			supported := SupportedScopes()
			availableScopes := make([]oauthScopeItem, 0, len(supported))
			for _, s := range supported {
				availableScopes = append(availableScopes, oauthScopeItem{
					Name:        s,
					Description: ScopeDescription(s),
				})
			}

			meta := oauthRequestMeta{
				ClientName:      clientName,
				RedirectHost:    redirectHost(pending.RedirectURI),
				Scopes:          scopes,
				AvailableScopes: availableScopes,
				ExpiresAt:       expiresAt,
			}

			if su, _ := sessionUser(req); su != nil {
				meta.SessionEmail = su.Email
				if nonce, ok := opts.Provider.BindConsentNonce(handle, su.UserID); ok {
					meta.ConsentNonce = nonce
				}
			}

			writeJSON(w, http.StatusOK, meta)
		})

		// Explicit account-bound consent submission.
		or.Post("/consent", func(w http.ResponseWriter, req *http.Request) {
			setNoStoreHeaders(w)
			if !mid.CheckSameOrigin(w, req, originFor, true) {
				return
			}
			req.Body = http.MaxBytesReader(w, req.Body, maxOAuthJSONBody)
			var body oauthConsentBody
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeJSON(w, http.StatusRequestEntityTooLarge, OAuthError{Code: errCodeInvalidRequest, Description: "Request body too large"})
					return
				}
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Invalid JSON body"})
				return
			}

			peeked, _, ok := opts.Provider.PeekPendingRequest(body.Request)
			if !ok || !bindingMatches(req, peeked) {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: errDescInvalidRequest})
				return
			}

			su, cookieTok := sessionUser(req)
			if su == nil {
				writeJSON(w, http.StatusUnauthorized, OAuthError{Code: "login_required", Description: "Your session has expired. Please sign in again."})
				return
			}

			var selectedScopes []string
			if body.Scopes != nil {
				parsed, err := ParseSelectedScopes(body.Scopes)
				if err != nil {
					writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_scope", Description: err.Error()})
					return
				}
				selectedScopes = parsed
			}

			// Verify account-bound consent nonce and consume atomically.
			pending, exists, matched := opts.Provider.ConsumePendingWithConsent(body.Request, body.ConsentNonce, su.UserID)
			if !exists {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: errDescInvalidRequest})
				return
			}
			if !matched {
				writeJSON(w, http.StatusConflict, OAuthError{Code: "account_mismatch", Description: "Signed-in account changed. Please review and approve again."})
				return
			}
			if selectedScopes != nil {
				pending.Scopes = selectedScopes
			}

			grant, err := opts.Auth.NewGrantSession(req.Context(), cookieTok)
			if err != nil {
				log.Error().Err(err).Msg("failed to create MCP grant session")
				writeJSON(w, http.StatusInternalServerError, OAuthError{Code: "server_error", Description: "Failed to create grant session"})
				return
			}

			params := url.Values{"code": {opts.Provider.IssueCode(pending, grant)}}
			if pending.State != "" {
				params.Set("state", pending.State)
			}
			target, err := buildRedirectURL(pending.RedirectURI, params)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Invalid redirect URI"})
				return
			}
			writeJSON(w, http.StatusOK, oauthRedirectResponse{RedirectURL: target})
		})

		// Explicit deny / cancel submission.
		or.Post("/deny", func(w http.ResponseWriter, req *http.Request) {
			setNoStoreHeaders(w)
			if !mid.CheckSameOrigin(w, req, originFor, true) {
				return
			}
			req.Body = http.MaxBytesReader(w, req.Body, maxOAuthJSONBody)
			var body oauthDenyBody
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeJSON(w, http.StatusRequestEntityTooLarge, OAuthError{Code: errCodeInvalidRequest, Description: "Request body too large"})
					return
				}
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Invalid JSON body"})
				return
			}

			peeked, _, ok := opts.Provider.PeekPendingRequest(body.Request)
			if !ok || !bindingMatches(req, peeked) {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: errDescInvalidRequest})
				return
			}

			pending, ok := opts.Provider.ConsumePendingRequest(body.Request)
			if !ok {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: errDescInvalidRequest})
				return
			}

			params := url.Values{"error": {"access_denied"}}
			if pending.State != "" {
				params.Set("state", pending.State)
			}
			target, err := buildRedirectURL(pending.RedirectURI, params)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Invalid redirect URI"})
				return
			}
			writeJSON(w, http.StatusOK, oauthRedirectResponse{RedirectURL: target})
		})

		// Start OIDC login via Homebox's existing /api/v1/users/login/oidc endpoint.
		or.Get("/oidc", func(w http.ResponseWriter, req *http.Request) {
			if !opts.OIDCEnabled {
				redirectToError(w, req, "oidc_disabled")
				return
			}
			handle := req.URL.Query().Get("request")
			pending, _, ok := opts.Provider.PeekPendingRequest(handle)
			if !ok || !bindingMatches(req, pending) {
				redirectToError(w, req, "invalid_request")
				return
			}

			setIntentCookie(w, opts.AppBase, handle, int(signInTTLSeconds), secureCookies(req))
			setNoStoreHeaders(w)
			http.Redirect(w, req, oidcLoginPath+"?"+intentQueryParam+"="+hashValue(handle), http.StatusFound)
		})

		// Return from OIDC login after HandleOIDCCallback validated state-paired
		// intent and established the Homebox session cookie.
		or.Get("/oidc/complete", func(w http.ResponseWriter, req *http.Request) {
			handle := req.URL.Query().Get("request")
			pending, _, ok := opts.Provider.PeekPendingRequest(handle)
			if !ok || !bindingMatches(req, pending) {
				redirectToError(w, req, "invalid_request")
				return
			}

			su, _ := sessionUser(req)
			if su == nil {
				redirectToError(w, req, "oidc_failed")
				return
			}

			setNoStoreHeaders(w)
			http.Redirect(w, req, appRoot+"?oauth_request="+url.QueryEscape(handle), http.StatusFound)
		})

		// Token Endpoint
		or.Post("/token", func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
			if err := req.ParseForm(); err != nil {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "Invalid form body"})
				return
			}

			clientID := req.PostFormValue("client_id")
			client, ok := opts.Provider.GetClient(clientID)
			if !ok {
				writeJSON(w, http.StatusUnauthorized, OAuthError{Code: "invalid_client", Description: "Unknown client_id"})
				return
			}
			if client.TokenEndpointAuthMethod != "none" {
				if !SafeEqual(req.PostFormValue("client_secret"), client.ClientSecret) {
					writeJSON(w, http.StatusUnauthorized, OAuthError{Code: "invalid_client", Description: "Invalid client_secret"})
					return
				}
			}

			switch req.PostFormValue("grant_type") {
			case "authorization_code":
				tok, err := opts.Provider.ExchangeAuthorizationCode(
					client,
					req.PostFormValue("code"),
					req.PostFormValue("code_verifier"),
					req.PostFormValue("redirect_uri"),
					req.PostFormValue("resource"),
				)
				if err != nil {
					writeOAuthError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, tok)
			case "refresh_token":
				hbToken, err := opts.Provider.RefreshSessionToken(
					client,
					req.PostFormValue("refresh_token"),
					req.PostFormValue("resource"),
				)
				if err != nil {
					writeOAuthError(w, err)
					return
				}
				alive, err := opts.Auth.RenewSession(req.Context(), hbToken)
				if err != nil {
					log.Error().Err(err).Msg("failed to renew MCP grant session")
					writeJSON(w, http.StatusInternalServerError, OAuthError{Code: "server_error"})
					return
				}
				if !alive {
					writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidGrant, Description: "The Homebox session for this grant has ended"})
					return
				}
				tok, err := opts.Provider.ExchangeRefreshToken(
					client,
					req.PostFormValue("refresh_token"),
					req.PostFormValue("resource"),
				)
				if err != nil {
					writeOAuthError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, tok)
			default:
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "unsupported_grant_type", Description: "Unsupported grant_type"})
			}
		})
	})
}
