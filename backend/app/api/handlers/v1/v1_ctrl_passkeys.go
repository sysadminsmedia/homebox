package v1

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"go.opentelemetry.io/otel/attribute"
)

const (
	cookieNamePasskeyBind = "hb.auth.passkey_bind"
	maxPasskeyBeginBody   = 4 * 1024
	maxPasskeyFinishBody  = 64 * 1024
)

type (
	// PasskeyStatus advertises passkey availability on GET /v1/status.
	PasskeyStatus struct {
		Enabled     bool `json:"enabled"`
		Initialized bool `json:"initialized"`
	}

	// PasskeyChallengeResponse wraps the opaque challengeId and the unwrapped
	// WebAuthn publicKey options object expected by navigator.credentials.*.
	PasskeyChallengeResponse struct {
		ChallengeID string `json:"challengeId"`
		Options     any    `json:"options"`
	}

	PasskeyRegisterFinishRequest struct {
		ChallengeID string          `json:"challengeId"`
		Name        string          `json:"name"`
		Credential  json.RawMessage `json:"credential"  swaggertype:"object"`
	}

	PasskeyLoginFinishRequest struct {
		ChallengeID  string          `json:"challengeId"`
		StayLoggedIn bool            `json:"stayLoggedIn"`
		Credential   json.RawMessage `json:"credential"   swaggertype:"object"`
	}
)

func (ctrl *V1Controller) ensurePasskeyBindCookie(w http.ResponseWriter, r *http.Request) []byte {
	var val string
	if c, err := r.Cookie(cookieNamePasskeyBind); err == nil {
		if raw, dErr := base64.RawURLEncoding.DecodeString(c.Value); dErr == nil && len(raw) == 32 {
			val = c.Value
		}
	}
	if val == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		val = base64.RawURLEncoding.EncodeToString(buf)
	}
	ttl := ctrl.svc.Passkeys.ChallengeTTL()
	http.SetCookie(w, &http.Cookie{
		Name:     cookieNamePasskeyBind,
		Value:    val,
		Path:     ctrl.config.Web.AppBase,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   ctrl.secureCookies(r),
	})
	return hasher.HashToken(val)
}

func (ctrl *V1Controller) readPasskeyBindHash(r *http.Request) ([]byte, bool) {
	c, err := r.Cookie(cookieNamePasskeyBind)
	if err != nil {
		return nil, false
	}
	if raw, err := base64.RawURLEncoding.DecodeString(c.Value); err != nil || len(raw) != 32 {
		return nil, false
	}
	return hasher.HashToken(c.Value), true
}

func (ctrl *V1Controller) clearPasskeyBindCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieNamePasskeyBind,
		Value:    "",
		Path:     ctrl.config.Web.AppBase,
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   ctrl.secureCookies(r),
	})
}

func mapPasskeyError(w http.ResponseWriter, err error) error {
	switch {
	case errors.Is(err, services.ErrPasskeysDisabled):
		return validate.NewRequestError(err, http.StatusForbidden)
	case errors.Is(err, services.ErrPasskeysUninit):
		return validate.NewRequestError(err, http.StatusServiceUnavailable)
	case errors.Is(err, repo.ErrPasskeyChallengeCapacityExceeded):
		w.Header().Set("Retry-After", strconv.Itoa(30))
		return validate.NewRequestError(err, http.StatusServiceUnavailable)
	case errors.Is(err, repo.ErrPasskeyChallengeInvalid), errors.Is(err, services.ErrPasskeyAuthFailed):
		return validate.NewUnauthorizedError()
	case errors.Is(err, services.ErrPasskeyNameTooLong):
		return validate.NewRequestError(err, http.StatusBadRequest)
	case errors.Is(err, repo.ErrPasskeyLastSignInMethod):
		return validate.NewRequestError(err, http.StatusConflict)
	case ent.IsConstraintError(err):
		return validate.NewRequestError(errors.New("passkey already registered"), http.StatusConflict)
	case ent.IsNotFound(err):
		return validate.NewRequestError(errors.New("passkey not found"), http.StatusNotFound)
	default:
		return err
	}
}

// HandlePasskeyLoginBegin godoc
//
//	@Summary	Begin Passkey Login
//	@Tags		Authentication
//	@Produce	json
//	@Success	200	{object}	PasskeyChallengeResponse
//	@Router		/v1/users/login/passkey/begin [POST]
func (ctrl *V1Controller) HandlePasskeyLoginBegin() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandlePasskeyLoginBegin")
		defer span.End()

		w.Header().Set("Cache-Control", "no-store")
		if !ctrl.svc.Passkeys.Enabled() {
			return mapPasskeyError(w, services.ErrPasskeysDisabled)
		}
		if !ctrl.svc.Passkeys.Initialized() {
			return mapPasskeyError(w, services.ErrPasskeysUninit)
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPasskeyBeginBody)

		bindHash := ctrl.ensurePasskeyBindCookie(w, r)
		chID, opts, err := ctrl.svc.Passkeys.BeginLogin(spanCtx, bindHash)
		if err != nil {
			ctrl.clearPasskeyBindCookie(w, r)
			recordCtrlSpanError(span, err)
			return mapPasskeyError(w, err)
		}

		return server.JSON(w, http.StatusOK, PasskeyChallengeResponse{
			ChallengeID: chID,
			Options:     opts,
		})
	}
}

// HandlePasskeyLoginFinish godoc
//
//	@Summary	Finish Passkey Login
//	@Tags		Authentication
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		PasskeyLoginFinishRequest	true	"Passkey assertion"
//	@Success	200		{object}	TokenResponse
//	@Router		/v1/users/login/passkey/finish [POST]
func (ctrl *V1Controller) HandlePasskeyLoginFinish() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandlePasskeyLoginFinish")
		defer span.End()

		w.Header().Set("Cache-Control", "no-store")
		if !ctrl.svc.Passkeys.Enabled() {
			return mapPasskeyError(w, services.ErrPasskeysDisabled)
		}
		if !ctrl.svc.Passkeys.Initialized() {
			return mapPasskeyError(w, services.ErrPasskeysUninit)
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPasskeyFinishBody)

		bindHash, ok := ctrl.readPasskeyBindHash(r)
		if !ok {
			span.SetAttributes(attribute.String("passkey.outcome", "missing_bind_cookie"))
			return validate.NewUnauthorizedError()
		}

		var body PasskeyLoginFinishRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return validate.NewRequestError(errors.New("payload too large"), http.StatusRequestEntityTooLarge)
			}
			return validate.NewRequestError(errors.New("invalid JSON payload"), http.StatusBadRequest)
		}
		parsed, err := protocol.ParseCredentialRequestResponseBytes(body.Credential)
		if err != nil {
			return validate.NewRequestError(errors.New("invalid passkey assertion"), http.StatusBadRequest)
		}

		tok, err := ctrl.svc.Passkeys.FinishLogin(spanCtx, body.ChallengeID, bindHash, body.StayLoggedIn, parsed)
		ctrl.clearPasskeyBindCookie(w, r)
		if err != nil {
			recordCtrlSpanError(span, err)
			return mapPasskeyError(w, err)
		}

		return ctrl.issueSessionResponse(w, r, tok, body.StayLoggedIn)
	}
}

// HandlePasskeysList godoc
//
//	@Summary	List Passkeys
//	@Tags		User
//	@Produce	json
//	@Success	200	{object}	[]repo.PasskeyOut
//	@Router		/v1/users/self/passkeys [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePasskeysList() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "no-store")
		actor := services.UseUserCtx(r.Context())
		list, err := ctrl.svc.Passkeys.List(r.Context(), actor.ID)
		if err != nil {
			return err
		}
		return server.JSON(w, http.StatusOK, list)
	}
}

// HandlePasskeyRegisterBegin godoc
//
//	@Summary	Begin Passkey Registration
//	@Tags		User
//	@Produce	json
//	@Success	200	{object}	PasskeyChallengeResponse
//	@Router		/v1/users/self/passkeys/register/begin [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePasskeyRegisterBegin() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandlePasskeyRegisterBegin")
		defer span.End()

		w.Header().Set("Cache-Control", "no-store")
		if ctrl.isDemo {
			return validate.NewRequestError(nil, http.StatusForbidden)
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPasskeyBeginBody)

		actor := services.UseUserCtx(spanCtx)
		chID, opts, err := ctrl.svc.Passkeys.BeginRegistration(spanCtx, actor.ID)
		if err != nil {
			recordCtrlSpanError(span, err)
			return mapPasskeyError(w, err)
		}

		return server.JSON(w, http.StatusOK, PasskeyChallengeResponse{
			ChallengeID: chID,
			Options:     opts,
		})
	}
}

// HandlePasskeyRegisterFinish godoc
//
//	@Summary	Finish Passkey Registration
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		PasskeyRegisterFinishRequest	true	"Passkey attestation"
//	@Success	201		{object}	repo.PasskeyOut
//	@Router		/v1/users/self/passkeys/register/finish [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePasskeyRegisterFinish() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandlePasskeyRegisterFinish")
		defer span.End()

		w.Header().Set("Cache-Control", "no-store")
		if ctrl.isDemo {
			return validate.NewRequestError(nil, http.StatusForbidden)
		}
		if !ctrl.svc.Passkeys.Enabled() {
			return mapPasskeyError(w, services.ErrPasskeysDisabled)
		}
		if !ctrl.svc.Passkeys.Initialized() {
			return mapPasskeyError(w, services.ErrPasskeysUninit)
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPasskeyFinishBody)

		var body PasskeyRegisterFinishRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return validate.NewRequestError(errors.New("payload too large"), http.StatusRequestEntityTooLarge)
			}
			return validate.NewRequestError(errors.New("invalid JSON payload"), http.StatusBadRequest)
		}
		parsed, err := protocol.ParseCredentialCreationResponseBytes(body.Credential)
		if err != nil {
			return validate.NewRequestError(errors.New("invalid passkey attestation"), http.StatusBadRequest)
		}

		actor := services.UseUserCtx(spanCtx)
		out, err := ctrl.svc.Passkeys.FinishRegistration(spanCtx, actor.ID, body.ChallengeID, body.Name, parsed)
		if err != nil {
			recordCtrlSpanError(span, err)
			return mapPasskeyError(w, err)
		}

		return server.JSON(w, http.StatusCreated, out)
	}
}

// HandlePasskeyDelete godoc
//
//	@Summary	Delete Passkey
//	@Tags		User
//	@Param		id	path	string	true	"Passkey ID"
//	@Success	204
//	@Router		/v1/users/self/passkeys/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePasskeyDelete() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandlePasskeyDelete")
		defer span.End()

		w.Header().Set("Cache-Control", "no-store")
		if ctrl.isDemo {
			return validate.NewRequestError(nil, http.StatusForbidden)
		}

		rawID := chi.URLParam(r, "id")
		passkeyID, err := uuid.Parse(rawID)
		if err != nil {
			return validate.NewRequestError(errors.New("invalid passkey id"), http.StatusBadRequest)
		}

		actor := services.UseUserCtx(spanCtx)
		if err := ctrl.svc.Passkeys.Delete(spanCtx, actor.ID, passkeyID, ctrl.oidcProvider != nil); err != nil {
			recordCtrlSpanError(span, err)
			return mapPasskeyError(w, err)
		}
		return server.JSON(w, http.StatusNoContent, nil)
	}
}
