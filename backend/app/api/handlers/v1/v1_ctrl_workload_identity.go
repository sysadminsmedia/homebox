package v1

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// RFC 8693 (OAuth 2.0 Token Exchange) identifiers.
const (
	grantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	tokenTypeJWT           = "urn:ietf:params:oauth:token-type:jwt"
	tokenTypeIDToken       = "urn:ietf:params:oauth:token-type:id_token"
	tokenTypeAccessToken   = "urn:ietf:params:oauth:token-type:access_token"

	// maxTokenExchangeBody caps the request body. Workload JWTs are a few
	// KB at most.
	maxTokenExchangeBody = 64 << 10
)

type (
	// TokenExchangeRequest is an RFC 8693 token exchange request. ClientID is
	// the ID of the federated credential to exchange against.
	TokenExchangeRequest struct {
		GrantType        string `json:"grant_type"`
		SubjectToken     string `json:"subject_token"`
		SubjectTokenType string `json:"subject_token_type"`
		ClientID         string `json:"client_id"`
	}

	// TokenExchangeResponse is an RFC 8693 token exchange response.
	TokenExchangeResponse struct {
		AccessToken     string `json:"access_token"`
		IssuedTokenType string `json:"issued_token_type"`
		TokenType       string `json:"token_type"`
		ExpiresIn       int64  `json:"expires_in"`
	}
)

// oauthError returns an error rendered as {"error": code}, the RFC 6749
// section 5.2 error shape. It is returned (not written) so the auth rate
// limiter counts it as a failure.
func oauthError(code string, status int) error {
	return validate.NewRequestError(errors.New(code), status)
}

func parseTokenExchangeRequest(r *http.Request) (TokenExchangeRequest, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxTokenExchangeBody)

	var in TokenExchangeRequest
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "application/json" {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return in, err
		}
		return in, nil
	}

	if err := r.ParseForm(); err != nil {
		return in, err
	}
	in.GrantType = r.PostForm.Get("grant_type")
	in.SubjectToken = r.PostForm.Get("subject_token")
	in.SubjectTokenType = r.PostForm.Get("subject_token_type")
	in.ClientID = r.PostForm.Get("client_id")
	return in, nil
}

// HandleTokenExchange godoc
//
//	@Summary		Exchange A Workload Token
//	@Description	Workload identity federation (RFC 8693 token exchange). Send a JWT from an
//	@Description	issuer the server trusts, plus the ID of a federated credential, as
//	@Description	application/x-www-form-urlencoded or JSON. If the token matches the
//	@Description	credential, a short-lived bearer token acting as the credential's owner is
//	@Description	returned. Errors use the OAuth error shape, e.g. {"error": "invalid_grant"}.
//	@Tags			Authentication
//	@Accept			x-www-form-urlencoded
//	@Accept			json
//	@Produce		json
//	@Param			grant_type			formData	string	true	"urn:ietf:params:oauth:grant-type:token-exchange"
//	@Param			subject_token		formData	string	true	"The workload's JWT"
//	@Param			subject_token_type	formData	string	false	"urn:ietf:params:oauth:token-type:jwt (default) or urn:ietf:params:oauth:token-type:id_token"
//	@Param			client_id			formData	string	true	"Federated credential ID"
//	@Success		200					{object}	TokenExchangeResponse
//	@Router			/v1/users/token-exchange [POST]
func (ctrl *V1Controller) HandleTokenExchange() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		in, err := parseTokenExchangeRequest(r)
		if err != nil {
			return oauthError("invalid_request", http.StatusBadRequest)
		}

		if in.GrantType != grantTypeTokenExchange {
			return oauthError("unsupported_grant_type", http.StatusBadRequest)
		}
		switch in.SubjectTokenType {
		case "", tokenTypeJWT, tokenTypeIDToken:
		default:
			return oauthError("invalid_request", http.StatusBadRequest)
		}
		subjectToken := strings.TrimSpace(in.SubjectToken)
		if subjectToken == "" {
			return oauthError("invalid_request", http.StatusBadRequest)
		}
		credentialID, err := uuid.Parse(strings.TrimSpace(in.ClientID))
		if err != nil {
			return oauthError("invalid_client", http.StatusUnauthorized)
		}

		out, err := ctrl.svc.WorkloadIdentity.Exchange(r.Context(), credentialID, subjectToken)
		switch {
		case err == nil:
		case errors.Is(err, services.ErrWorkloadIdentityDisabled):
			return oauthError("unsupported_grant_type", http.StatusBadRequest)
		case errors.Is(err, services.ErrFederatedGrantInvalid):
			return oauthError("invalid_grant", http.StatusBadRequest)
		case errors.Is(err, services.ErrIssuerUnavailable):
			return oauthError("temporarily_unavailable", http.StatusServiceUnavailable)
		default:
			return err
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		return server.JSON(w, http.StatusOK, TokenExchangeResponse{
			AccessToken:     out.Raw,
			IssuedTokenType: tokenTypeAccessToken,
			TokenType:       "Bearer",
			ExpiresIn:       int64(time.Until(out.ExpiresAt).Round(time.Second) / time.Second),
		})
	}
}

func workloadIdentityError(err error) error {
	switch {
	case errors.Is(err, services.ErrWorkloadIdentityDisabled),
		errors.Is(err, services.ErrIssuerNotAllowed),
		errors.Is(err, services.ErrReservedClaimCondition):
		return validate.NewRequestError(err, http.StatusBadRequest)
	}
	return err
}

// HandleWorkloadIdentityConfig godoc
//
//	@Summary	Get Workload Identity Settings
//	@Tags		User
//	@Produce	json
//	@Success	200	{object}	services.WorkloadIdentityConfigOut
//	@Router		/v1/users/self/federated-credentials/config [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleWorkloadIdentityConfig() errchain.HandlerFunc {
	fn := func(_ *http.Request, _ struct{}) (services.WorkloadIdentityConfigOut, error) {
		return ctrl.svc.WorkloadIdentity.Config(), nil
	}
	return adapters.Query(fn, http.StatusOK)
}

// HandleFederatedCredentialsList godoc
//
//	@Summary	List Federated Credentials
//	@Tags		User
//	@Produce	json
//	@Success	200	{object}	[]repo.FederatedCredentialOut
//	@Router		/v1/users/self/federated-credentials [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleFederatedCredentialsList() errchain.HandlerFunc {
	fn := func(r *http.Request, _ struct{}) ([]repo.FederatedCredentialOut, error) {
		actor := services.UseUserCtx(r.Context())
		return ctrl.svc.WorkloadIdentity.ListCredentials(r.Context(), actor.ID)
	}
	return adapters.Query(fn, http.StatusOK)
}

// HandleFederatedCredentialCreate godoc
//
//	@Summary	Create Federated Credential
//	@Tags		User
//	@Produce	json
//	@Param		payload	body		repo.FederatedCredentialCreate	true	"Federated Credential Data"
//	@Success	201		{object}	repo.FederatedCredentialOut
//	@Router		/v1/users/self/federated-credentials [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleFederatedCredentialCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, in repo.FederatedCredentialCreate) (repo.FederatedCredentialOut, error) {
		actor := services.UseUserCtx(r.Context())
		out, err := ctrl.svc.WorkloadIdentity.CreateCredential(r.Context(), actor.ID, in)
		return out, workloadIdentityError(err)
	}
	return adapters.Action(fn, http.StatusCreated)
}

// HandleFederatedCredentialDelete godoc
//
//	@Summary	Delete Federated Credential
//	@Tags		User
//	@Param		id	path	string	true	"Federated Credential ID"
//	@Success	204
//	@Router		/v1/users/self/federated-credentials/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleFederatedCredentialDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (any, error) {
		actor := services.UseUserCtx(r.Context())
		return nil, ctrl.svc.WorkloadIdentity.DeleteCredential(r.Context(), actor.ID, id)
	}
	return adapters.CommandID("id", fn, http.StatusNoContent)
}
