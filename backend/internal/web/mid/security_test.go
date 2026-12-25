package mid

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The cross-origin isolation headers were spelled "Content-Origin-*" instead of
// "Cross-Origin-*". Browsers ignore header names they do not recognise, so all
// three policies were silently inert rather than merely misconfigured, and
// nothing in the response looked wrong enough to notice. This is issue #1665.
func TestSecurityHeadersUsesStandardCrossOriginNames(t *testing.T) {
	rec := httptest.NewRecorder()

	handler := SecurityHeaders()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	want := map[string]string{
		"Cross-Origin-Embedder-Policy":      "require-corp",
		"Cross-Origin-Opener-Policy":        "same-origin",
		"Cross-Origin-Resource-Policy":      "same-site",
		"Referrer-Policy":                   "no-referrer",
		"X-Content-Type-Options":            "nosniff",
		"X-Frame-Options":                   "DENY",
		"X-Permitted-Cross-Domain-Policies": "none",
	}
	for name, value := range want {
		assert.Equal(t, value, rec.Header().Get(name), "%s should be set", name)
	}

	// Guard against the misspelling coming back: a stray "Content-Origin-*"
	// header is indistinguishable from a working one without checking the
	// exact name, which is what let this go unnoticed in the first place.
	for _, name := range []string{
		"Content-Origin-Embedder-Policy",
		"Content-Origin-Opener-Policy",
		"Content-Origin-Resource-Policy",
	} {
		assert.Empty(t, rec.Header().Values(name), "%s is not a real header and should not be sent", name)
	}
}

// WebUSB drives the browser's label printing (frontend/lib/ptouch).
func TestSecurityHeadersAllowSameOriginUSB(t *testing.T) {
	rec := httptest.NewRecorder()
	SecurityHeaders()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	policy := rec.Header().Get("Permissions-Policy")
	for _, want := range []string{"usb=(self)", "serial=()", "publickey-credentials-get=(self)", "publickey-credentials-create=(self)"} {
		if !strings.Contains(policy, want) {
			t.Errorf("Permissions-Policy lacks %q: %s", want, policy)
		}
	}
}

func TestCheckSameOrigin(t *testing.T) {
	originFn := func(_ *http.Request) string { return "https://home.example" }

	cases := []struct {
		name        string
		contentType string
		origin      string
		fetchSite   string
		requireJSON bool
		wantOK      bool
		wantStatus  int
	}{
		{name: "same origin json", contentType: "application/json; charset=utf-8", origin: "https://home.example", requireJSON: true, wantOK: true},
		{name: "default port normalized", contentType: "application/json", origin: "https://HOME.example:443/", requireJSON: true, wantOK: true},
		{name: "non-browser client no headers", contentType: "application/x-www-form-urlencoded", requireJSON: false, wantOK: true},
		{name: "missing json content type rejected", contentType: "text/plain", origin: "https://home.example", requireJSON: true, wantOK: false, wantStatus: http.StatusUnsupportedMediaType},
		{name: "foreign origin rejected", contentType: "application/json", origin: "https://evil.example", requireJSON: true, wantOK: false, wantStatus: http.StatusForbidden},
		{name: "foreign origin rejected non-json", contentType: "application/x-www-form-urlencoded", origin: "https://evil.example", requireJSON: false, wantOK: false, wantStatus: http.StatusForbidden},
		{name: "cross-site fetch rejected", contentType: "application/json", fetchSite: "cross-site", requireJSON: true, wantOK: false, wantStatus: http.StatusForbidden},
		{name: "malformed origin rejected", contentType: "application/json", origin: "null", requireJSON: true, wantOK: false, wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://home.example/test", nil)
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			rec := httptest.NewRecorder()
			ok := CheckSameOrigin(rec, req, originFn, tc.requireJSON)
			assert.Equal(t, tc.wantOK, ok)
			if !tc.wantOK {
				assert.Equal(t, tc.wantStatus, rec.Code)
			}
		})
	}
}
