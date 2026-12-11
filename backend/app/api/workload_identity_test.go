package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/testidp"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const (
	tokenExchangeGrant = "urn:ietf:params:oauth:grant-type:token-exchange"

	paramGrantType        = "grant_type"
	paramSubjectToken     = "subject_token"
	paramSubjectTokenType = "subject_token_type"
	paramClientID         = "client_id"
)

type workloadIdentityTest struct {
	app      *app
	idp      *testidp.IdP
	session  string
	userID   string
	cred     repo.FederatedCredentialOut
	exchange http.HandlerFunc
}

func newWorkloadIdentityTest(t *testing.T) *workloadIdentityTest {
	t.Helper()
	hasher.SetAPIKeyPepper([]byte("test-api-key-pepper"))
	ctx := context.Background()

	a, tokens := newAuthTestApp(t)
	idp := testidp.New(t)
	a.services.WorkloadIdentity = services.NewWorkloadIdentityService(a.repos, config.WorkloadIdentityConf{
		AllowedIssuers: []string{idp.Issuer()},
		TokenTTL:       time.Hour,
	})

	usr, err := a.services.User.GetSelf(ctx, tokens.Raw)
	require.NoError(t, err)
	cred, err := a.services.WorkloadIdentity.CreateCredential(ctx, usr.ID, repo.FederatedCredentialCreate{
		Name:     "ci",
		Issuer:   idp.Issuer(),
		Subject:  "workload",
		Audience: "homebox",
	})
	require.NoError(t, err)

	ctrl := v1.NewControllerV1(a.services, a.repos, nil, &config.Config{})
	chain := errchain.New(mid.Errors(zerolog.Nop()))

	return &workloadIdentityTest{
		app:      a,
		idp:      idp,
		session:  tokens.Raw,
		userID:   usr.ID.String(),
		cred:     cred,
		exchange: chain.ToHandlerFunc(ctrl.HandleTokenExchange()),
	}
}

func (w *workloadIdentityTest) postForm(form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/token-exchange", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	w.exchange(rec, req)
	return rec
}

func (w *workloadIdentityTest) exchangeToken(t *testing.T) string {
	t.Helper()
	rec := w.postForm(url.Values{
		paramGrantType:        {tokenExchangeGrant},
		paramSubjectToken:     {w.idp.Token(t, nil)},
		paramSubjectTokenType: {"urn:ietf:params:oauth:token-type:jwt"},
		paramClientID:         {w.cred.ID.String()},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out v1.TokenExchangeResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out.AccessToken
}

func TestTokenExchangeEndpoint(t *testing.T) {
	w := newWorkloadIdentityTest(t)

	t.Run("FormRequest", func(t *testing.T) {
		rec := w.postForm(url.Values{
			paramGrantType:        {tokenExchangeGrant},
			paramSubjectToken:     {w.idp.Token(t, nil)},
			paramSubjectTokenType: {"urn:ietf:params:oauth:token-type:jwt"},
			paramClientID:         {w.cred.ID.String()},
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

		var out v1.TokenExchangeResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		assert.True(t, strings.HasPrefix(out.AccessToken, hasher.FederatedTokenPrefix))
		assert.Equal(t, "Bearer", out.TokenType)
		assert.Equal(t, "urn:ietf:params:oauth:token-type:access_token", out.IssuedTokenType)
		assert.InDelta(t, 600, out.ExpiresIn, 5)
	})

	t.Run("JSONRequest", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			paramGrantType:    tokenExchangeGrant,
			paramSubjectToken: w.idp.Token(t, nil),
			paramClientID:     w.cred.ID.String(),
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/token-exchange", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		w.exchange(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})

	errorCases := []struct {
		name   string
		form   url.Values
		status int
		code   string
	}{
		{"WrongGrantType", url.Values{
			paramGrantType: {"client_credentials"}, paramSubjectToken: {"x"}, paramClientID: {w.cred.ID.String()},
		}, http.StatusBadRequest, "unsupported_grant_type"},
		{"UnsupportedTokenType", url.Values{
			paramGrantType: {tokenExchangeGrant}, paramSubjectToken: {"x"}, paramClientID: {w.cred.ID.String()},
			paramSubjectTokenType: {"urn:ietf:params:oauth:token-type:saml2"},
		}, http.StatusBadRequest, "invalid_request"},
		{"MissingSubjectToken", url.Values{
			paramGrantType: {tokenExchangeGrant}, paramClientID: {w.cred.ID.String()},
		}, http.StatusBadRequest, "invalid_request"},
		{"BadClientID", url.Values{
			paramGrantType: {tokenExchangeGrant}, paramSubjectToken: {"x"}, paramClientID: {"nope"},
		}, http.StatusUnauthorized, "invalid_client"},
		{"WrongSubject", url.Values{
			paramGrantType: {tokenExchangeGrant}, paramClientID: {w.cred.ID.String()},
			paramSubjectToken: {w.idp.Token(t, map[string]any{"sub": "someone-else"})},
		}, http.StatusBadRequest, "invalid_grant"},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := w.postForm(tc.form)
			assert.Equal(t, tc.status, rec.Code)
			var out map[string]string
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
			assert.Equal(t, tc.code, out["error"])
		})
	}
}

func TestWorkloadIdentityTokenAuthentication(t *testing.T) {
	w := newWorkloadIdentityTest(t)
	token := w.exchangeToken(t)

	var seen services.Context
	var workload, apiKey bool
	inner := errchain.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) error {
		seen = services.NewContext(r.Context())
		workload = services.IsWorkloadIdentityAuth(r.Context())
		apiKey = services.IsAPIKeyAuth(r.Context())
		return nil
	})

	everyday := w.app.mwAuthToken(w.app.mwTenant(w.app.mwRoles(RoleModeOr, "user")(inner)))
	account := w.app.mwAuthToken(w.app.mwDenyWorkloadIdentity(inner))

	serve := func(h errchain.Handler, setup func(*http.Request)) error {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/entities", nil)
		setup(req)
		return h.ServeHTTP(httptest.NewRecorder(), req)
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	status := func(err error) int {
		var reqErr *validate.RequestError
		if errors.As(err, &reqErr) {
			return reqErr.Status
		}
		return 0
	}

	t.Run("ActsAsOwnerWithAPIKeyAccess", func(t *testing.T) {
		require.NoError(t, serve(everyday, bearer(token)))
		assert.Equal(t, w.userID, seen.UID.String())
		assert.True(t, workload)
		assert.True(t, apiKey)
	})

	t.Run("RefusedOnAccountRoutes", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, status(serve(account, bearer(token))))
	})

	t.Run("SessionStillAllowedOnAccountRoutes", func(t *testing.T) {
		require.NoError(t, serve(account, bearer(w.session)))
		assert.False(t, workload)
	})

	t.Run("NotAcceptedInQueryString", func(t *testing.T) {
		err := serve(everyday, func(r *http.Request) { r.URL.RawQuery = "access_token=" + url.QueryEscape(token) })
		assert.Equal(t, http.StatusUnauthorized, status(err))
	})

	t.Run("UnknownTokenRejected", func(t *testing.T) {
		err := serve(everyday, bearer(hasher.FederatedTokenPrefix+"bogus"))
		assert.Equal(t, http.StatusUnauthorized, status(err))
	})

	t.Run("RevokedWithCredential", func(t *testing.T) {
		uid := seen.UID
		require.NoError(t, w.app.services.WorkloadIdentity.DeleteCredential(context.Background(), uid, w.cred.ID))
		assert.Equal(t, http.StatusUnauthorized, status(serve(everyday, bearer(token))))
	})
}
