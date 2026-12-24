package oauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
)

const (
	loginMaxFailures   = 20
	loginFailureWindow = 15 * time.Minute
)

// RouterOptions configures how OAuth 2.0 routes are mounted on the chi router.
type RouterOptions struct {
	// AppBase is the normalized Homebox web base path (e.g. "/" or "/homebox/").
	AppBase string
	// ResourceName is advertised in RFC 9728 Protected Resource Metadata.
	ResourceName string
	// AllowLocalLogin controls whether the email/password login form is enabled.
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
	// Auth bridges login/session verification to Homebox's UserService.
	Auth Authenticator
	// Provider manages OAuth client registrations, codes, and sealed tokens.
	Provider *Provider
	// IsSecure reports whether r arrived over HTTPS (respecting TrustProxy).
	IsSecure func(r *http.Request) bool
}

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

func redirectHost(redirectURI string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}
	return u.Host
}

func isSecureRequest(r *http.Request, opts RouterOptions) bool {
	if opts.IsSecure != nil {
		return opts.IsSecure(r)
	}
	return r.TLS != nil
}

const (
	errCodeInvalidRequest        = "invalid_request"
	errCodeInvalidClientMetadata = "invalid_client_metadata"
	errCodeInvalidGrant          = "invalid_grant"
)

// MountRoutes registers RFC 9728 / RFC 8414 discovery endpoints at the origin
// root and all interactive/API OAuth endpoints under <appBase>mcp/oauth/*.
func MountRoutes(r chi.Router, opts RouterOptions) { //nolint:gocyclo // declarative route mounting
	base := strings.TrimRight(opts.AppBase, "/")
	resourcePath := ResourcePath(opts.AppBase)
	oauthPrefix := base + "/mcp/oauth"
	oidcLoginPath := base + "/api/v1/users/login/oidc"

	authLimiter := NewFailureLimiter(100, 15*time.Minute)
	regLimiter := NewFailureLimiter(20, 15*time.Minute)
	loginLimiter := NewFailureLimiter(loginMaxFailures, loginFailureWindow)

	originFor := func(req *http.Request) string {
		if opts.BaseURL != nil {
			if o := strings.TrimRight(opts.BaseURL(req), "/"); o != "" {
				return o
			}
		}
		scheme := "http"
		if isSecureRequest(req, opts) {
			scheme = "https"
		}
		return scheme + "://" + req.Host
	}

	// RFC 9728 Protected Resource Metadata
	prmHandler := func(w http.ResponseWriter, req *http.Request) {
		origin := originFor(req)
		writeJSON(w, http.StatusOK, map[string]any{
			"resource":              origin + resourcePath,
			"authorization_servers": []string{origin},
			"resource_name":         opts.ResourceName,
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
		})
	})

	// RFC 7591 Dynamic Client Registration
	r.Post(oauthPrefix+"/register", func(w http.ResponseWriter, req *http.Request) {
		if !regLimiter.Allow() {
			writeJSON(w, http.StatusTooManyRequests, OAuthError{Code: "too_many_requests"})
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
		var meta ClientMetadata
		if err := json.NewDecoder(req.Body).Decode(&meta); err != nil {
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

	pageOpts := func(req *http.Request, pending *PendingRequest, signedReq, clientName, errMsg, sessionEmail string) PageOptions {
		oidcURL := ""
		if opts.OIDCEnabled {
			oidcURL = oauthPrefix + "/oidc?request=" + url.QueryEscape(signedReq)
		}
		return PageOptions{
			Request:         signedReq,
			ClientName:      clientName,
			RedirectHost:    redirectHost(pending.RedirectURI),
			Error:           errMsg,
			LoginAction:     oauthPrefix + "/login",
			ConsentAction:   oauthPrefix + "/consent",
			OIDCURL:         oidcURL,
			OIDCButtonText:  opts.OIDCButtonText,
			AllowLocalLogin: opts.AllowLocalLogin,
			SessionEmail:    sessionEmail,
		}
	}

	// Authorization Endpoint
	r.Get(oauthPrefix+"/authorize", func(w http.ResponseWriter, req *http.Request) {
		if !authLimiter.Allow() {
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
		if redirectURI == "" {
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

		if q.Get("response_type") != "code" {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "unsupported_response_type", Description: "Only response_type=code is supported"})
			return
		}
		codeChallenge := q.Get("code_challenge")
		if codeChallenge == "" || q.Get("code_challenge_method") != "S256" {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: errCodeInvalidRequest, Description: "PKCE S256 code_challenge is required"})
			return
		}

		expectedResource := originFor(req) + resourcePath
		if requested := q.Get("resource"); requested != "" && requested != expectedResource {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_target", Description: "Unknown resource"})
			return
		}

		pending := PendingRequest{
			ClientID:      client.ClientID,
			RedirectURI:   redirectURI,
			CodeChallenge: codeChallenge,
			Resource:      expectedResource,
			State:         q.Get("state"),
		}
		signedReq := opts.Provider.SignPendingRequest(pending)

		sessionEmail := ""
		if opts.ReadSessionCookie != nil && opts.Auth != nil {
			if cookieTok := opts.ReadSessionCookie(req); cookieTok != "" {
				if su, ok := opts.Auth.SessionFromRequest(req.Context(), cookieTok); ok && su != nil {
					sessionEmail = su.Email
				}
			}
		}

		if sessionEmail == "" && opts.OIDCEnabled && opts.OIDCAutoRedirect && !opts.AllowLocalLogin {
			http.Redirect(w, req, oauthPrefix+"/oidc?request="+url.QueryEscape(signedReq), http.StatusFound)
			return
		}

		RenderAuthPage(w, pageOpts(req, &pending, signedReq, client.ClientName, "", sessionEmail), http.StatusOK)
	})

	// Local email/password login submission
	r.Post(oauthPrefix+"/login", func(w http.ResponseWriter, req *http.Request) {
		if !opts.AllowLocalLogin {
			sendHTMLPage(w, http.StatusForbidden, "<p>Local login is disabled.</p>")
			return
		}
		if loginLimiter.Blocked() {
			log.Warn().Msg("MCP OAuth sign-in rate limited")
			sendHTMLPage(w, http.StatusTooManyRequests, "<p>Too many failed attempts. Try again later.</p>")
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
		if err := req.ParseForm(); err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid form submission.</p>")
			return
		}

		reqToken := req.PostFormValue("request")
		pending, ok := opts.Provider.VerifyPendingRequest(reqToken)
		if !ok {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return
		}

		email := strings.TrimSpace(req.PostFormValue("email"))
		password := req.PostFormValue("password")
		hbToken, err := opts.Auth.Login(req.Context(), email, password)
		if err != nil {
			loginLimiter.RecordFailure()
			log.Warn().Str("email", email).Msg("MCP OAuth login failed")
			clientName := ""
			if c, ok := opts.Provider.GetClient(pending.ClientID); ok {
				clientName = c.ClientName
			}
			RenderAuthPage(w, pageOpts(req, pending, reqToken, clientName, "Invalid email or password.", ""), http.StatusUnauthorized)
			return
		}

		log.Info().Msg("MCP OAuth sign-in succeeded")
		redirectWithCode(w, req, opts.Provider, pending, hbToken)
	})

	// Existing browser session consent submission
	r.Post(oauthPrefix+"/consent", func(w http.ResponseWriter, req *http.Request) {
		req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
		if err := req.ParseForm(); err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid form submission.</p>")
			return
		}
		reqToken := req.PostFormValue("request")
		pending, ok := opts.Provider.VerifyPendingRequest(reqToken)
		if !ok {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return
		}

		var su *SessionUser
		if opts.ReadSessionCookie != nil && opts.Auth != nil {
			if cookieTok := opts.ReadSessionCookie(req); cookieTok != "" {
				if s, ok := opts.Auth.SessionFromRequest(req.Context(), cookieTok); ok {
					su = s
				}
			}
		}
		if su == nil {
			sendHTMLPage(w, http.StatusUnauthorized, "<p>Your session has expired. Please start again from your application.</p>")
			return
		}

		redirectWithCode(w, req, opts.Provider, pending, su.Token)
	})

	// Start OIDC login via Homebox's existing /api/v1/users/login/oidc endpoint
	r.Get(oauthPrefix+"/oidc", func(w http.ResponseWriter, req *http.Request) {
		if !opts.OIDCEnabled {
			sendHTMLPage(w, http.StatusForbidden, "<p>OIDC is not enabled.</p>")
			return
		}
		reqToken := req.URL.Query().Get("request")
		if _, ok := opts.Provider.VerifyPendingRequest(reqToken); !ok {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return
		}

		http.SetCookie(w, &http.Cookie{
			Name:     IntentCookieName,
			Value:    reqToken,
			Path:     "/",
			MaxAge:   int(signInTTLSeconds),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   isSecureRequest(req, opts),
		})
		http.Redirect(w, req, oidcLoginPath, http.StatusFound)
	})

	// Complete OIDC login after HandleOIDCCallback sets the Homebox session cookie
	r.Get(oauthPrefix+"/oidc/complete", func(w http.ResponseWriter, req *http.Request) {
		intentCookie, err := req.Cookie(IntentCookieName)
		// Clear the intent cookie immediately regardless of outcome.
		http.SetCookie(w, &http.Cookie{
			Name:     IntentCookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   isSecureRequest(req, opts),
		})
		if err != nil || intentCookie.Value == "" {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Missing OAuth sign-in state. Please start again from your application.</p>")
			return
		}
		pending, ok := opts.Provider.VerifyPendingRequest(intentCookie.Value)
		if !ok {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return
		}

		var su *SessionUser
		if opts.ReadSessionCookie != nil && opts.Auth != nil {
			if cookieTok := opts.ReadSessionCookie(req); cookieTok != "" {
				if s, ok := opts.Auth.SessionFromRequest(req.Context(), cookieTok); ok {
					su = s
				}
			}
		}
		if su == nil {
			sendHTMLPage(w, http.StatusUnauthorized, "<p>OIDC sign-in did not establish a Homebox session. Please try again.</p>")
			return
		}

		redirectWithCode(w, req, opts.Provider, pending, su.Token)
	})

	// Token Endpoint
	r.Post(oauthPrefix+"/token", func(w http.ResponseWriter, req *http.Request) {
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
}
