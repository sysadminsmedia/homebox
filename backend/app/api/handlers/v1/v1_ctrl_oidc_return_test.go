package v1

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers/oidcfake"
)

// newLinkedHarness returns a harness whose fake IdP identity belongs to an
// existing account, so every sign-in succeeds.
func newLinkedHarness(t *testing.T) *oidcLinkHarness {
	t.Helper()
	h := newOIDCLinkHarness(t)
	usr, tok := h.newUser(t, "return@example.com")
	require.Equal(t, "/profile?oidc_linked=1", h.callback(t, usr.ID, tok))
	return h
}

// login drives a full OIDC sign-in through both handlers. query is the raw query
// string sent to the login endpoint. It returns the final redirect location and
// the cookies set by the callback.
func (h *oidcLinkHarness) login(t *testing.T, query string, extra ...*http.Cookie) (string, []*http.Cookie) {
	t.Helper()

	start := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc?"+query, nil)
	require.NoError(t, h.ctrl.HandleOIDCLogin()(start, req))
	require.Equal(t, http.StatusFound, start.Code)

	u, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	h.idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get("nonce") })

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(u.Query().Get("state")), nil)
	for _, c := range start.Result().Cookies() {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}
	for _, c := range extra {
		cb.AddCookie(c)
	}

	rec := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCCallback()(rec, cb))
	require.Equal(t, http.StatusFound, rec.Code)
	return rec.Header().Get("Location"), rec.Result().Cookies()
}

func TestOIDCCallback_ReturnsToRequestedPage(t *testing.T) {
	h := newLinkedHarness(t)

	loc, cookies := h.login(t, "redirect="+url.QueryEscape("/a/000-001?x=1"))
	assert.Equal(t, "/a/000-001?x=1", loc)

	var cleared bool
	for _, c := range cookies {
		if c.Name == "oidc_return_to" {
			cleared = c.Value == "" && c.MaxAge < 0
		}
	}
	assert.True(t, cleared, "callback must clear the return path")

	// Without a requested page the landing page is unchanged.
	loc, _ = h.login(t, "")
	assert.Equal(t, "/home", loc)
}

func TestOIDCCallback_IgnoresUnsafeReturnPath(t *testing.T) {
	h := newLinkedHarness(t)

	loc, _ := h.login(t, "redirect="+url.QueryEscape("https://evil.example/a"))
	assert.Equal(t, "/home", loc)

	// The cookie is client-controlled too, so the callback validates it again.
	loc, _ = h.login(t, "", &http.Cookie{Name: "oidc_return_to", Value: url.QueryEscape("//evil.example")})
	assert.Equal(t, "/home", loc)
}

func TestOIDCCallback_ReturnPathStaysUnderAppBase(t *testing.T) {
	h := newLinkedHarness(t)
	h.ctrl.config.Web.AppBase = "/box/"

	loc, _ := h.login(t, "redirect="+url.QueryEscape("/box/item/1"))
	assert.Equal(t, "/box/item/1", loc)

	loc, _ = h.login(t, "redirect="+url.QueryEscape("/other/item/1"))
	assert.Equal(t, "/box/home", loc)
}
