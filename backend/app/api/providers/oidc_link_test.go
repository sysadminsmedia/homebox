package providers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers/oidcfake"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func newLinkTestProvider(t *testing.T, idp *oidcfake.IdP) *OIDCProvider {
	t.Helper()
	conf := oidcConf(idp.URL, "")
	conf.StateExpiry = time.Minute
	p, err := NewOIDCProvider(nil, conf, &config.Options{}, &config.WebConfig{AppBase: "/"}, false)
	require.NoError(t, err)
	return p
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLinkFlowSetsIntentAndReturnsVerifiedIdentity(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	uid := uuid.New()

	start := httptest.NewRecorder()
	authURL, err := p.InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/api/v1/users/self/oidc/link", nil), uid)
	require.NoError(t, err)

	u, err := url.Parse(authURL)
	require.NoError(t, err)
	idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get("nonce") })
	state := u.Query().Get("state")

	cookies := start.Result().Cookies()
	link := cookieNamed(cookies, oidcLinkCookie)
	require.NotNil(t, link)
	assert.Equal(t, uid.String(), link.Value)
	assert.True(t, link.HttpOnly)

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(state), nil)
	for _, c := range cookies {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}

	got, ok := p.LinkIntent(cb)
	require.True(t, ok)
	assert.Equal(t, uid, got)

	res := httptest.NewRecorder()
	identity, err := p.HandleLinkCallback(res, cb)
	require.NoError(t, err)
	assert.Equal(t, idp.URL, identity.Issuer)
	assert.Equal(t, "idp-sub", identity.Subject)
	assert.Equal(t, "user@example.com", identity.Email)
	assert.True(t, identity.EmailVerified, "email_verified is read even when verify_email is off")

	cleared := cookieNamed(res.Result().Cookies(), oidcLinkCookie)
	require.NotNil(t, cleared, "callback must clear the link intent")
	assert.Empty(t, cleared.Value)
}

// TestLoginFlowClearsStaleLinkIntent: an abandoned link attempt must not turn a
// later sign-in into a link.
func TestLoginFlowClearsStaleLinkIntent(t *testing.T) {
	p := newLinkTestProvider(t, oidcfake.New(t))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc", nil)
	req.AddCookie(&http.Cookie{Name: oidcLinkCookie, Value: uuid.NewString()})
	_, err := p.InitiateOIDCFlow(rec, req)
	require.NoError(t, err)

	c := cookieNamed(rec.Result().Cookies(), oidcLinkCookie)
	require.NotNil(t, c)
	assert.Empty(t, c.Value)
	assert.True(t, c.Expires.Before(time.Now()))
}

func TestLinkCallbackRejectsStateMismatch(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)

	start := httptest.NewRecorder()
	_, err := p.InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/x", nil), uuid.New())
	require.NoError(t, err)

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/cb?code=c&state=forged", nil)
	for _, c := range start.Result().Cookies() {
		cb.AddCookie(c)
	}
	_, err = p.HandleLinkCallback(httptest.NewRecorder(), cb)
	require.Error(t, err)
}
