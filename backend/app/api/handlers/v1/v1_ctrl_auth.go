package v1

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
	"go.opentelemetry.io/otel/attribute"
)

const (
	cookieNameToken    = "hb.auth.token"
	cookieNameRemember = "hb.auth.remember"
	cookieNameSession  = "hb.auth.session"
)

type (
	TokenResponse struct {
		Token           string    `json:"token"`
		ExpiresAt       time.Time `json:"expiresAt"`
		AttachmentToken string    `json:"attachmentToken"`
	}

	LoginForm struct {
		Username     string `json:"username"     example:"admin@admin.com"`
		Password     string `json:"password"     example:"admin"`
		StayLoggedIn bool   `json:"stayLoggedIn"`
	}
)

type CookieContents struct {
	Token     string
	ExpiresAt time.Time
	Remember  bool
}

// clientIP returns the address to log for a request. Forwarding headers are
// only honoured when TrustProxy is set, matching the rate limiter, so a client
// cannot forge the logged IP by sending its own X-Forwarded-For.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return ip
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			return strings.TrimSpace(first)
		}
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func GetCookies(r *http.Request) (*CookieContents, error) {
	cookie, err := r.Cookie(cookieNameToken)
	if err != nil {
		return nil, errors.New("authorization cookie is required")
	}

	rememberCookie, err := r.Cookie(cookieNameRemember)
	if err != nil {
		return nil, errors.New("remember cookie is required")
	}

	return &CookieContents{
		Token:     cookie.Value,
		ExpiresAt: cookie.Expires,
		Remember:  rememberCookie.Value == "true",
	}, nil
}

// AuthProvider is an interface that can be implemented by any authentication provider.
// to extend authentication methods for the API.
type AuthProvider interface {
	// Name returns the name of the authentication provider. This should be a unique name.
	// that is URL friendly.
	//
	// Example: "local", "ldap"
	Name() string
	// Authenticate is called when a user attempts to login to the API. The implementation
	// should return an error if the user cannot be authenticated. If an error is returned
	// the API controller will return a vague error message to the user.
	// It returns the issued token detail and whether the user asked to stay logged in.
	Authenticate(w http.ResponseWriter, r *http.Request) (services.UserAuthTokenDetail, bool, error)
}

func (ctrl *V1Controller) issueSessionResponse(w http.ResponseWriter, r *http.Request, newToken services.UserAuthTokenDetail, stayLoggedIn bool) error {
	ctrl.setCookies(w, r, noPort(r.Host), newToken.Raw, newToken.ExpiresAt, stayLoggedIn, newToken.AttachmentToken)
	return server.JSON(w, http.StatusOK, TokenResponse{
		Token:           "Bearer " + newToken.Raw,
		ExpiresAt:       newToken.ExpiresAt,
		AttachmentToken: newToken.AttachmentToken,
	})
}

// HandleAuthLogin godoc
//
//	@Summary	User Login
//	@Tags		Authentication
//	@Accept		x-www-form-urlencoded
//	@Accept		application/json
//	@Param		payload		body	LoginForm	true	"Login Data"
//	@Param		provider	query	string		false	"auth provider"
//	@Produce	json
//	@Success	200	{object}	TokenResponse
//	@Router		/v1/users/login [POST]
func (ctrl *V1Controller) HandleAuthLogin(ps ...AuthProvider) errchain.HandlerFunc {
	if len(ps) == 0 {
		panic("no auth providers provided")
	}

	providers := lo.SliceToMap(ps, func(p AuthProvider) (string, AuthProvider) {
		log.Info().Str("name", p.Name()).Msg("registering auth provider")
		return p.Name(), p
	})

	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleAuthLogin")
		defer span.End()

		provider := r.URL.Query().Get("provider")
		if provider == "" {
			provider = "local"
		}
		span.SetAttributes(attribute.String("auth.provider", provider))

		if provider == "local" && !ctrl.config.Options.AllowLocalLogin {
			span.SetAttributes(attribute.String("auth.outcome", "local_disabled"))
			return validate.NewRequestError(fmt.Errorf("local login is not enabled"), http.StatusForbidden)
		}

		p, ok := providers[provider]
		if !ok {
			span.SetAttributes(attribute.String("auth.outcome", "unknown_provider"))
			return validate.NewRequestError(errors.New("invalid auth provider"), http.StatusBadRequest)
		}

		newToken, stayLoggedIn, err := p.Authenticate(w, r.WithContext(spanCtx))
		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("auth.outcome", "authenticate_failed"))
			log.Warn().Err(err).Str("ip", clientIP(r, ctrl.config.Options.TrustProxy)).Msg("authentication failed")
			return validate.NewUnauthorizedError()
		}
		span.SetAttributes(
			attribute.String("auth.outcome", "success"),
			attribute.String("auth.session.expires_at", newToken.ExpiresAt.Format(time.RFC3339)),
		)

		return ctrl.issueSessionResponse(w, r, newToken, stayLoggedIn)
	}
}

type (
	ForgotPasswordRequest struct {
		Email string `json:"email" validate:"required" example:"user@example.com"`
	}

	// ResetPasswordRequest carries the token from the email link and the new
	// password. The constraints below feed the OpenAPI spec via swaggo and
	// are also enforced by the handler so the spec doesn't over-promise.
	//
	// password min=6 matches the frontend's PASSWORD_MIN_LENGTH. No max:
	// argon2id has no practical input limit, and the inbound body is already
	// bounded by mid.MaxBodySize. Token min=20 fits the 26-char base32 output
	// of hasher.GenerateToken with a little slack; it's spec-only since the
	// lookup itself rejects anything that doesn't match a stored hash.
	ResetPasswordRequest struct {
		Token       string `json:"token"    validate:"required,min=20"`
		NewPassword string `json:"password" validate:"required,min=6"`
	}
)

// resetPasswordMinLength is enforced server-side to keep the OpenAPI spec
// honest about its minLength constraint.
const resetPasswordMinLength = 6

// HandleForgotPassword godoc
//
//	@Summary		Request Password Reset
//	@Description	Sends a password reset email if the address is associated with a local account.
//	@Description	Always returns 204 on success to avoid leaking whether the email is registered.
//	@Tags			Authentication
//	@Accept			application/json
//	@Produce		json
//	@Param			payload	body	ForgotPasswordRequest	true	"Email"
//	@Success		204
//	@Failure		400	{string}	string	"missing or invalid request body, or empty email field"
//	@Failure		403	{string}	string	"demo mode is enabled or local login is disabled"
//	@Failure		500	{string}	string	"internal error while processing the request"
//	@Router			/v1/users/forgot-password [POST]
func (ctrl *V1Controller) HandleForgotPassword() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleForgotPassword")
		defer span.End()

		if ctrl.isDemo {
			span.SetAttributes(attribute.String("forgot.outcome", "demo_blocked"))
			return validate.NewRequestError(nil, http.StatusForbidden)
		}

		if !ctrl.config.Options.AllowLocalLogin {
			span.SetAttributes(attribute.String("forgot.outcome", "local_login_disabled"))
			return validate.NewRequestError(errors.New("local login is not enabled"), http.StatusForbidden)
		}

		var body ForgotPasswordRequest
		if err := server.Decode(r, &body); err != nil {
			span.SetAttributes(attribute.String("forgot.outcome", "decode_failed"))
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		body.Email = strings.TrimSpace(body.Email)
		span.SetAttributes(attribute.Int("user.email.length", len(body.Email)))
		if body.Email == "" {
			span.SetAttributes(attribute.String("forgot.outcome", "missing_email"))
			return validate.NewRequestError(errors.New("email is required"), http.StatusBadRequest)
		}

		// SECURITY: The two configuration failures below (SMTP not ready,
		// no safe base URL) MUST NOT be reported to the client. The whole
		// point of the "always 204" response is that an unauthenticated
		// caller can't probe the server for state — including configuration
		// state. Returning 503 here would let an attacker fingerprint
		// whether the instance has SMTP configured or what HBOX_OPTIONS_*
		// values are set, which is reconnaissance info we deliberately
		// withhold. Operators discover these via server logs instead.
		if !ctrl.svc.User.MailerReady() {
			span.SetAttributes(attribute.String("forgot.outcome", "mailer_not_configured"))
			log.Warn().Msg("forgot-password requested but SMTP mailer is not configured; no email will be sent")
			return server.JSON(w, http.StatusNoContent, nil)
		}

		// SecureBaseURL requires the operator's configured hostname so an
		// attacker can't poison the victim's email with a forged Referer,
		// Host, or X-Forwarded-Host value.
		baseURL := config.JoinAppBase(SecureBaseURL(r, &ctrl.config.Options), ctrl.config.Web.AppBase)
		if baseURL == "" {
			span.SetAttributes(attribute.String("forgot.outcome", "no_safe_base_url"))
			log.Warn().Msg("forgot-password requested but no safe base URL is available; set HBOX_OPTIONS_HOSTNAME to enable")
			return server.JSON(w, http.StatusNoContent, nil)
		}

		if err := ctrl.svc.User.RequestPasswordReset(spanCtx, body.Email, baseURL); err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("forgot.outcome", "service_failed"))
			log.Err(err).Msg("password reset request failed")
			// Don't leak the underlying error to the client; respond with 500
			// but no details.
			return validate.NewRequestError(errors.New("internal error"), http.StatusInternalServerError)
		}

		span.SetAttributes(attribute.String("forgot.outcome", "ok"))
		return server.JSON(w, http.StatusNoContent, nil)
	}
}

// HandleResetPassword godoc
//
//	@Summary		Reset Password
//	@Description	Consumes a single-use reset token and changes the user's password.
//	@Description	On success, all existing sessions for the user are revoked.
//	@Tags			Authentication
//	@Accept			application/json
//	@Produce		json
//	@Param			payload	body	ResetPasswordRequest	true	"Token + new password"
//	@Success		204
//	@Failure		400	{string}	string	"invalid request body, password shorter than the minimum length, or token that is invalid / expired / already used"
//	@Failure		403	{string}	string	"demo mode is enabled or local login is disabled"
//	@Failure		500	{string}	string	"internal error while processing the request"
//	@Router			/v1/users/reset-password [POST]
func (ctrl *V1Controller) HandleResetPassword() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleResetPassword")
		defer span.End()

		if ctrl.isDemo {
			span.SetAttributes(attribute.String("reset.outcome", "demo_blocked"))
			return validate.NewRequestError(nil, http.StatusForbidden)
		}

		if !ctrl.config.Options.AllowLocalLogin {
			span.SetAttributes(attribute.String("reset.outcome", "local_login_disabled"))
			return validate.NewRequestError(errors.New("local login is not enabled"), http.StatusForbidden)
		}

		var body ResetPasswordRequest
		if err := server.Decode(r, &body); err != nil {
			span.SetAttributes(attribute.String("reset.outcome", "decode_failed"))
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		span.SetAttributes(
			attribute.Int("token.length", len(body.Token)),
			attribute.Int("password.new.length", len(body.NewPassword)),
		)

		// Enforce the documented minimum so the OpenAPI spec's minLength on
		// `password` is honored. Token bounds are spec-only (the hash lookup
		// naturally rejects bad tokens), so we don't re-check them here.
		if len(body.NewPassword) < resetPasswordMinLength {
			span.SetAttributes(attribute.String("reset.outcome", "password_too_short"))
			return validate.NewRequestError(
				fmt.Errorf("password must be at least %d characters", resetPasswordMinLength),
				http.StatusBadRequest,
			)
		}

		if err := ctrl.svc.User.ResetPassword(spanCtx, body.Token, body.NewPassword); err != nil {
			if errors.Is(err, services.ErrorPasswordResetInvalid) {
				span.SetAttributes(attribute.String("reset.outcome", "token_invalid"))
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("reset.outcome", "service_failed"))
			log.Err(err).Msg("password reset failed")
			return validate.NewRequestError(errors.New("internal error"), http.StatusInternalServerError)
		}

		span.SetAttributes(attribute.String("reset.outcome", "success"))
		return server.JSON(w, http.StatusNoContent, nil)
	}
}

// HandleAuthLogout godoc
//
//	@Summary	User Logout
//	@Tags		Authentication
//	@Success	204
//	@Router		/v1/users/logout [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAuthLogout() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleAuthLogout")
		defer span.End()

		token := services.UseTokenCtx(spanCtx)
		if token == "" {
			span.SetAttributes(attribute.String("logout.outcome", "no_token"))
			return validate.NewRequestError(errors.New("no token within request context"), http.StatusUnauthorized)
		}

		// API keys are not session tokens — they live in their own table and
		// are managed from the profile page. Returning 204 here would silently
		// delete zero rows from auth_tokens and mislead the caller.
		if services.IsAPIKeyAuth(spanCtx) {
			span.SetAttributes(attribute.String("logout.outcome", "api_key_rejected"))
			return validate.NewRequestError(
				errors.New("API keys cannot be logged out; revoke them from the API keys page"),
				http.StatusBadRequest,
			)
		}

		err := ctrl.svc.User.Logout(spanCtx, token)
		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("logout.outcome", "delete_failed"))
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		span.SetAttributes(attribute.String("logout.outcome", "success"))
		ctrl.unsetCookies(w, r, noPort(r.Host))
		return server.JSON(w, http.StatusNoContent, nil)
	}
}

// HandleAuthLogoutAll godoc
//
//	@Summary		Log Out Of All Sessions
//	@Description	Revokes every session token for the authenticated user across all
//	@Description	devices, including the current one. Use this to invalidate a session
//	@Description	token that may have been leaked or stolen. API keys are stored
//	@Description	separately and are not affected; revoke them from the API keys page.
//	@Tags			Authentication
//	@Success		204
//	@Router			/v1/users/logout/all [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleAuthLogoutAll() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleAuthLogoutAll")
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("user.id", auth.UID.String()))

		revoked, err := ctrl.svc.User.LogoutAll(spanCtx, auth.UID)
		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("logout_all.outcome", "delete_failed"))
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		span.SetAttributes(
			attribute.Int("logout_all.sessions_revoked", revoked),
			attribute.String("logout_all.outcome", "success"),
		)
		ctrl.unsetCookies(w, r, noPort(r.Host))
		return server.JSON(w, http.StatusNoContent, nil)
	}
}

// HandleAuthRefresh godoc
//
//	@Summary		User Token Refresh
//	@Description	handleAuthRefresh returns a handler that will issue a new token from an existing token.
//	@Description	This does not validate that the user still exists within the database.
//	@Tags			Authentication
//	@Success		200
//	@Router			/v1/users/refresh [GET]
//	@Security		Bearer
func (ctrl *V1Controller) HandleAuthRefresh() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleAuthRefresh")
		defer span.End()

		requestToken := services.UseTokenCtx(spanCtx)
		if requestToken == "" {
			span.SetAttributes(attribute.String("refresh.outcome", "no_token"))
			return validate.NewRequestError(errors.New("no token within request context"), http.StatusUnauthorized)
		}

		// API keys are long-lived and don't go through the session refresh
		// flow. Reject the request with a clear error rather than the generic
		// 401 RenewToken would otherwise produce.
		if services.IsAPIKeyAuth(spanCtx) {
			span.SetAttributes(attribute.String("refresh.outcome", "api_key_rejected"))
			return validate.NewRequestError(
				errors.New("API keys do not require refresh"),
				http.StatusBadRequest,
			)
		}

		newToken, err := ctrl.svc.User.RenewToken(spanCtx, requestToken)
		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("refresh.outcome", "renew_failed"))
			return validate.NewUnauthorizedError()
		}

		span.SetAttributes(
			attribute.String("refresh.outcome", "success"),
			attribute.String("refresh.expires_at", newToken.ExpiresAt.Format(time.RFC3339)),
		)
		ctrl.setCookies(w, r, noPort(r.Host), newToken.Raw, newToken.ExpiresAt, false, newToken.AttachmentToken)
		return server.JSON(w, http.StatusOK, newToken)
	}
}

// secureCookies reports whether auth cookies set on this response should carry the
// Secure attribute. It is on whenever the request reached Homebox over HTTPS
// (directly, or via a trusted proxy's X-Forwarded-Proto) or the configured public
// hostname is https, so a session established over HTTPS is never replayed over
// plain HTTP. Plain-HTTP deployments keep working because neither condition holds.
func (ctrl *V1Controller) secureCookies(r *http.Request) bool {
	return httputil.IsSecureRequest(r, ctrl.cookieSecure, ctrl.config.Options.Hostname, ctrl.config.Options.TrustProxy)
}

func noPort(host string) string {
	return strings.Split(host, ":")[0]
}

func (ctrl *V1Controller) setCookies(w http.ResponseWriter, r *http.Request, domain, token string, expires time.Time, remember bool, attachmentToken string) {
	secure := ctrl.secureCookies(r)

	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameRemember,
		Value:    strconv.FormatBool(remember),
		Expires:  expires,
		Domain:   domain,
		Secure:   secure,
		HttpOnly: true,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	// Set HTTP only cookie
	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameToken,
		Value:    token,
		Expires:  expires,
		Domain:   domain,
		Secure:   secure,
		HttpOnly: true,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	// Set Fake Session cookie
	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameSession,
		Value:    "true",
		Expires:  expires,
		Domain:   domain,
		Secure:   secure,
		HttpOnly: false,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	// Set attachment token cookie (accessible to frontend, not HttpOnly)
	if attachmentToken != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     "hb.auth.attachment_token",
			Value:    attachmentToken,
			Expires:  expires,
			Domain:   domain,
			Secure:   secure,
			HttpOnly: false,
			Path:     ctrl.config.Web.AppBase,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func (ctrl *V1Controller) unsetCookies(w http.ResponseWriter, r *http.Request, domain string) {
	secure := ctrl.secureCookies(r)

	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameToken,
		Value:    "",
		Expires:  time.Unix(0, 0),
		Domain:   domain,
		Secure:   secure,
		HttpOnly: true,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameRemember,
		Value:    "false",
		Expires:  time.Unix(0, 0),
		Domain:   domain,
		Secure:   secure,
		HttpOnly: true,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	// Set Fake Session cookie
	http.SetCookie(w, &http.Cookie{
		Name:     cookieNameSession,
		Value:    "false",
		Expires:  time.Unix(0, 0),
		Domain:   domain,
		Secure:   secure,
		HttpOnly: false,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})

	// Unset attachment token cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "hb.auth.attachment_token",
		Value:    "",
		Expires:  time.Unix(0, 0),
		Domain:   domain,
		Secure:   secure,
		HttpOnly: false,
		Path:     ctrl.config.Web.AppBase,
		SameSite: http.SameSiteLaxMode,
	})
}

// HandleOIDCLogin godoc
//
//	@Summary	OIDC Login Initiation
//	@Tags		Authentication
//	@Produce	json
//	@Success	302
//	@Router		/v1/users/login/oidc [GET]
func (ctrl *V1Controller) HandleOIDCLogin() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleOIDCLogin")
		defer span.End()

		if !ctrl.config.OIDC.Enabled {
			span.SetAttributes(attribute.String("oidc.outcome", "disabled"))
			return validate.NewRequestError(fmt.Errorf("OIDC is not enabled"), http.StatusForbidden)
		}

		if ctrl.oidcProvider == nil {
			span.SetAttributes(attribute.String("oidc.outcome", "provider_unavailable"))
			log.Error().Msg("OIDC provider not initialized")
			return validate.NewRequestError(errors.New("OIDC provider not available"), http.StatusInternalServerError)
		}

		secure := ctrl.secureCookies(r)
		mcpHandle, hasMCPIntent := oauth.PrepareStateIntent(w, r, ctrl.config.Web.AppBase, secure)
		var onState func(state string)
		if hasMCPIntent && ctrl.config.MCP.Enabled {
			onState = func(state string) {
				oauth.BindIntentToState(w, ctrl.config.Web.AppBase, state, mcpHandle, secure)
			}
		} else if hasMCPIntent {
			oauth.ClearIntentCookie(w, ctrl.config.Web.AppBase, secure)
		}

		_, err := ctrl.oidcProvider.InitiateOIDCFlowWithState(w, r.WithContext(spanCtx), onState)
		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("oidc.outcome", "initiate_failed"))
		} else {
			span.SetAttributes(attribute.String("oidc.outcome", "initiated"))
		}
		return err
	}
}

// HandleOIDCCallback godoc
//
//	@Summary	OIDC Callback Handler
//	@Tags		Authentication
//	@Param		code	query	string	true	"Authorization code"
//	@Param		state	query	string	true	"State parameter"
//	@Success	302
//	@Router		/v1/users/login/oidc/callback [GET]
func (ctrl *V1Controller) HandleOIDCCallback() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleOIDCCallback",
			attribute.Bool("oidc.has_code", r.URL.Query().Get("code") != ""),
			attribute.Bool("oidc.has_state", r.URL.Query().Get("state") != ""),
		)
		defer span.End()

		if !ctrl.config.OIDC.Enabled {
			span.SetAttributes(attribute.String("oidc.outcome", "disabled"))
			return validate.NewRequestError(fmt.Errorf("OIDC is not enabled"), http.StatusForbidden)
		}

		if ctrl.oidcProvider == nil {
			span.SetAttributes(attribute.String("oidc.outcome", "provider_unavailable"))
			log.Error().Msg("OIDC provider not initialized")
			return validate.NewRequestError(errors.New("OIDC provider not available"), http.StatusInternalServerError)
		}

		if linkUID, ok := ctrl.oidcProvider.LinkIntent(r); ok {
			return ctrl.completeOIDCLink(w, r.WithContext(spanCtx), linkUID)
		}

		newToken, validatedState, err := ctrl.oidcProvider.HandleCallbackWithState(w, r.WithContext(spanCtx))
		mcpHandle, hasMCPIntent := "", false
		if validatedState != "" {
			mcpHandle, hasMCPIntent = oauth.MatchStateIntent(r, validatedState)
			if hasMCPIntent {
				oauth.ClearIntentCookie(w, ctrl.config.Web.AppBase, ctrl.secureCookies(r))
			}
		}

		if err != nil {
			recordCtrlSpanError(span, err)
			span.SetAttributes(attribute.String("oidc.outcome", "callback_failed"))
			log.Err(err).Msg("OIDC callback failed")
			if hasMCPIntent && ctrl.config.MCP.Enabled {
				http.Redirect(w, r, ctrl.config.Web.AppBase+"?oauth_error=oidc_failed", http.StatusFound)
				return nil
			}
			code := "oidc_auth_failed"
			if errors.Is(err, providers.ErrOIDCStateMismatch) {
				code = "oidc_security_error"
			} else if errors.Is(err, services.ErrOIDCAccountExists) {
				code = "oidc_account_exists"
			}
			http.Redirect(w, r, ctrl.config.Web.AppBase+"?oidc_error="+code, http.StatusFound)
			return nil
		}

		span.SetAttributes(
			attribute.String("oidc.outcome", "success"),
			attribute.String("session.expires_at", newToken.ExpiresAt.Format(time.RFC3339)),
		)
		ctrl.setCookies(w, r, noPort(r.Host), newToken.Raw, newToken.ExpiresAt, true, newToken.AttachmentToken)
		if hasMCPIntent && ctrl.config.MCP.Enabled {
			http.Redirect(w, r, strings.TrimRight(ctrl.config.Web.AppBase, "/")+"/mcp/oauth/oidc/complete?request="+url.QueryEscape(mcpHandle), http.StatusFound)
			return nil
		}
		http.Redirect(w, r, ctrl.config.Web.AppBase+"home", http.StatusFound)
		return nil
	}
}

// completeOIDCLink finishes a link flow started from the profile page. The
// provider identity is attached to the account only when the browser completing
// the flow is signed in as the same user that started it: the link-intent cookie
// alone is not trusted. Outcomes are reported back to the profile page.
func (ctrl *V1Controller) completeOIDCLink(w http.ResponseWriter, r *http.Request, linkUID uuid.UUID) error {
	ctx, span := startEntityCtrlSpan(r.Context(), "controller.V1.completeOIDCLink",
		attribute.String("user.id", linkUID.String()))
	defer span.End()

	redirect := func(param string) error {
		span.SetAttributes(attribute.String("oidc.link.outcome", param))
		http.Redirect(w, r, ctrl.config.Web.AppBase+"profile?"+param, http.StatusFound)
		return nil
	}

	identity, err := ctrl.oidcProvider.HandleLinkCallback(w, r)
	if err != nil {
		recordCtrlSpanError(span, err)
		log.Err(err).Msg("OIDC link callback failed")
		return redirect("oidc_error=oidc_link_failed")
	}

	cookies, err := GetCookies(r)
	if err != nil || cookies.Token == "" {
		log.Warn().Str("user_id", linkUID.String()).Msg("OIDC link callback without a session; refusing to link")
		return redirect("oidc_error=oidc_link_failed")
	}
	usr, err := ctrl.svc.User.GetSelf(ctx, cookies.Token)
	if err != nil || usr.ID != linkUID {
		log.Warn().Str("user_id", linkUID.String()).Msg("OIDC link callback session does not match the user who started the link; refusing to link")
		return redirect("oidc_error=oidc_link_failed")
	}

	switch err := ctrl.svc.User.LinkOIDC(ctx, usr.ID, identity); {
	case err == nil:
		return redirect("oidc_linked=1")
	case errors.Is(err, services.ErrOIDCIdentityInUse):
		return redirect("oidc_error=oidc_link_identity_in_use")
	case errors.Is(err, services.ErrOIDCAlreadyLinked):
		return redirect("oidc_error=oidc_link_already_linked")
	default:
		recordCtrlSpanError(span, err)
		log.Err(err).Str("user_id", usr.ID.String()).Msg("failed to link OIDC identity")
		return redirect("oidc_error=oidc_link_failed")
	}
}

type (
	// OIDCPasswordConfirm carries the password that confirms an OIDC link or unlink.
	OIDCPasswordConfirm struct {
		Password string `json:"password"`
	}

	// OIDCLinkStartOut is the provider URL the browser must navigate to.
	OIDCLinkStartOut struct {
		AuthURL string `json:"authUrl"`
	}
)

// oidcLinkErrorStatus maps link/unlink service errors to HTTP statuses.
func oidcLinkErrorStatus(err error) int {
	switch {
	case errors.Is(err, services.ErrorInvalidLogin):
		return http.StatusUnauthorized
	case errors.Is(err, services.ErrOIDCPasswordRequired),
		errors.Is(err, services.ErrOIDCAlreadyLinked),
		errors.Is(err, services.ErrOIDCNotLinked):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// HandleOIDCLinkStart godoc
//
//	@Summary		Start linking an SSO identity
//	@Description	Confirms the current password and starts an OIDC flow whose callback links the returned identity to the signed-in account.
//	@Tags			User
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		OIDCPasswordConfirm	true	"Current password"
//	@Success		200		{object}	OIDCLinkStartOut
//	@Router			/v1/users/self/oidc/link [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleOIDCLinkStart() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleOIDCLinkStart")
		defer span.End()

		if !ctrl.config.OIDC.Enabled || ctrl.oidcProvider == nil {
			return validate.NewRequestError(errors.New("OIDC is not enabled"), http.StatusForbidden)
		}
		if ctrl.isDemo {
			return validate.NewRequestError(nil, http.StatusForbidden)
		}

		var body OIDCPasswordConfirm
		if err := server.Decode(r, &body); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}

		ctx := services.NewContext(spanCtx)
		if err := ctrl.svc.User.CheckOIDCLinkAllowed(ctx, body.Password); err != nil {
			span.SetAttributes(attribute.String("oidc.link.outcome", "rejected"))
			return validate.NewRequestError(err, oidcLinkErrorStatus(err))
		}

		oauth.ClearIntentCookie(w, ctrl.config.Web.AppBase, ctrl.secureCookies(r))
		authURL, err := ctrl.oidcProvider.InitiateLinkFlow(w, r.WithContext(spanCtx), ctx.UID)
		if err != nil {
			recordCtrlSpanError(span, err)
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		span.SetAttributes(attribute.String("oidc.link.outcome", "started"))
		return server.JSON(w, http.StatusOK, OIDCLinkStartOut{AuthURL: authURL})
	}
}

// HandleOIDCUnlink godoc
//
//	@Summary		Unlink the SSO identity
//	@Description	Confirms the current password and removes the OIDC identity linked to the signed-in account.
//	@Tags			User
//	@Accept			json
//	@Param			payload	body	OIDCPasswordConfirm	true	"Current password"
//	@Success		204
//	@Router			/v1/users/self/oidc/unlink [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleOIDCUnlink() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleOIDCUnlink")
		defer span.End()

		if ctrl.isDemo {
			return validate.NewRequestError(nil, http.StatusForbidden)
		}

		var body OIDCPasswordConfirm
		if err := server.Decode(r, &body); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}

		ctx := services.NewContext(spanCtx)
		if err := ctrl.svc.User.UnlinkOIDC(ctx, body.Password); err != nil {
			span.SetAttributes(attribute.String("oidc.unlink.outcome", "rejected"))
			return validate.NewRequestError(err, oidcLinkErrorStatus(err))
		}

		span.SetAttributes(attribute.String("oidc.unlink.outcome", "unlinked"))
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
