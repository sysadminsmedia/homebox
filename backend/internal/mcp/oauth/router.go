package oauth

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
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
	// ClientIP returns the trusted client address used to key rate limits.
	ClientIP func(r *http.Request) string
	// ReserveLogin counts a password attempt against the instance's
	// authentication rate limiter before it is checked. When ok, done must be
	// called with the outcome.
	ReserveLogin func(r *http.Request) (done func(success bool), retryAfter time.Duration, ok bool)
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

	authLimiter := NewKeyedLimiter(100, 15*time.Minute)
	regLimiter := NewKeyedLimiter(20, 15*time.Minute)
	loginLimiter := NewKeyedLimiter(loginMaxFailures, loginFailureWindow)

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

	// verifyPending accepts a signed request only from the browser that started it.
	verifyPending := func(w http.ResponseWriter, req *http.Request, token string) (*PendingRequest, bool) {
		pending, ok := opts.Provider.VerifyPendingRequest(token)
		if !ok || !bindingMatches(req, pending) {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return nil, false
		}
		return pending, true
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

	// RFC 7591 Dynamic Client Registration
	r.Post(oauthPrefix+"/register", func(w http.ResponseWriter, req *http.Request) {
		if !regLimiter.Allow(clientIP(req)) {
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
			Scopes:          pending.Scopes,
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
		scopes, err := ParseRequestedScopes(q.Get("scope"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_scope", Description: err.Error()})
			return
		}

		pending := PendingRequest{
			ClientID:      client.ClientID,
			RedirectURI:   redirectURI,
			CodeChallenge: codeChallenge,
			Resource:      expectedResource,
			Scopes:        scopes,
			State:         q.Get("state"),
			Binding:       ensureBinding(w, req, opts.AppBase, secureCookies(req)),
		}
		signedReq := opts.Provider.SignPendingRequest(pending)

		sessionEmail := ""
		if su, _ := sessionUser(req); su != nil {
			sessionEmail = su.Email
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
		req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
		if err := req.ParseForm(); err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid form submission.</p>")
			return
		}

		reqToken := req.PostFormValue("request")
		pending, ok := verifyPending(w, req, reqToken)
		if !ok {
			return
		}

		tooMany := func() {
			log.Warn().Msg("MCP OAuth sign-in rate limited")
			sendHTMLPage(w, http.StatusTooManyRequests, "<p>Too many failed attempts. Try again later.</p>")
		}
		// Attempts are counted before the password is checked, so concurrent
		// guesses cannot all pass the cap.
		ip := clientIP(req)
		if !loginLimiter.Allow(ip) {
			tooMany()
			return
		}
		done := func(bool) {}
		if opts.ReserveLogin != nil {
			record, retryAfter, allowed := opts.ReserveLogin(req)
			if !allowed {
				loginLimiter.Release(ip)
				w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Round(time.Second).Seconds())))
				tooMany()
				return
			}
			done = record
		}

		email := strings.TrimSpace(req.PostFormValue("email"))
		password := req.PostFormValue("password")
		hbToken, err := opts.Auth.Login(req.Context(), email, password)
		done(err == nil)
		if err == nil {
			loginLimiter.Release(ip)
		}
		if err != nil {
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

	// Existing browser session consent submission. This is the only place a
	// browser session turns into an authorization code.
	r.Post(oauthPrefix+"/consent", func(w http.ResponseWriter, req *http.Request) {
		req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
		if err := req.ParseForm(); err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid form submission.</p>")
			return
		}
		pending, ok := verifyPending(w, req, req.PostFormValue("request"))
		if !ok {
			return
		}

		su, cookieTok := sessionUser(req)
		if su == nil {
			sendHTMLPage(w, http.StatusUnauthorized, "<p>Your session has expired. Please start again from your application.</p>")
			return
		}

		grant, err := opts.Auth.NewGrantSession(req.Context(), cookieTok)
		if err != nil {
			log.Error().Err(err).Msg("failed to create MCP grant session")
			sendHTMLPage(w, http.StatusInternalServerError, "<p>Something went wrong. Please try again.</p>")
			return
		}

		redirectWithCode(w, req, opts.Provider, pending, grant)
	})

	// Start OIDC login via Homebox's existing /api/v1/users/login/oidc endpoint
	r.Get(oauthPrefix+"/oidc", func(w http.ResponseWriter, req *http.Request) {
		if !opts.OIDCEnabled {
			sendHTMLPage(w, http.StatusForbidden, "<p>OIDC is not enabled.</p>")
			return
		}
		reqToken := req.URL.Query().Get("request")
		if _, ok := verifyPending(w, req, reqToken); !ok {
			return
		}

		setIntentCookie(w, opts.AppBase, reqToken, int(signInTTLSeconds), secureCookies(req))
		http.Redirect(w, req, oidcLoginPath+"?"+intentQueryParam+"="+hashValue(reqToken), http.StatusFound)
	})

	// Return from OIDC login, after HandleOIDCCallback set the session cookie.
	// Signing in with the identity provider is not consent, and can happen
	// without any interaction, so this only renders the consent page.
	r.Get(oauthPrefix+"/oidc/complete", func(w http.ResponseWriter, req *http.Request) {
		intentCookie, err := req.Cookie(IntentCookieName)
		// Clear the intent cookie immediately regardless of outcome.
		setIntentCookie(w, opts.AppBase, "", -1, secureCookies(req))
		if err != nil || intentCookie.Value == "" {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Missing OAuth sign-in state. Please start again from your application.</p>")
			return
		}
		pending, ok := verifyPending(w, req, intentCookie.Value)
		if !ok {
			return
		}

		su, _ := sessionUser(req)
		if su == nil {
			sendHTMLPage(w, http.StatusUnauthorized, "<p>OIDC sign-in did not establish a Homebox session. Please try again.</p>")
			return
		}

		clientName := ""
		if c, ok := opts.Provider.GetClient(pending.ClientID); ok {
			clientName = c.ClientName
		}
		page := pageOpts(req, pending, intentCookie.Value, clientName, "", su.Email)
		page.AllowLocalLogin, page.OIDCURL = false, ""
		RenderAuthPage(w, page, http.StatusOK)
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
}
