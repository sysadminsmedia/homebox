package v1

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// fixtureAppURL is the canonical URL used across SecureBaseURL test cases.
// Extracted to satisfy goconst.
const fixtureAppURL = "https://app.example.com"

func TestSecureBaseURL(t *testing.T) {
	cases := []struct {
		name        string
		hostname    string
		trustProxy  bool
		xfHost      string
		xfProto     string
		expectURL   string
		expectEmpty bool
	}{
		{
			name:       "Hostname configured wins outright",
			hostname:   fixtureAppURL,
			trustProxy: true,
			xfHost:     "evil.attacker.example",
			xfProto:    "http",
			expectURL:  fixtureAppURL,
		},
		{
			name:       "Hostname without scheme uses forwarded proto",
			hostname:   "app.example.com",
			trustProxy: true,
			xfHost:     "evil.attacker.example",
			xfProto:    schemeHTTPS,
			expectURL:  fixtureAppURL,
		},
		{
			name:        "no hostname, no trust proxy → refuse",
			expectEmpty: true,
		},
		{
			name:        "trust proxy but no XF-Host → refuse",
			trustProxy:  true,
			expectEmpty: true,
		},
		{
			name:        "trust proxy + valid XF-Host → refuse",
			trustProxy:  true,
			xfHost:      "app.example.com",
			xfProto:     schemeHTTPS,
			expectEmpty: true,
		},
		{
			name:        "trust proxy + XF-Host with port → refuse",
			trustProxy:  true,
			xfHost:      "app.example.com:8443",
			xfProto:     schemeHTTPS,
			expectEmpty: true,
		},
		{
			name:        "trust proxy + IPv6 XF-Host → refuse",
			trustProxy:  true,
			xfHost:      "[2001:db8::1]:8443",
			xfProto:     schemeHTTPS,
			expectEmpty: true,
		},

		// Multi-hop / multi-value headers remain untrusted as a whole.
		{
			name:        "comma-separated XF-Host → refuse",
			trustProxy:  true,
			xfHost:      "app.example.com, internal.example.com",
			xfProto:     schemeHTTPS,
			expectEmpty: true,
		},
		{
			name:        "comma-separated XF-Proto without hostname → refuse",
			trustProxy:  true,
			xfHost:      "app.example.com",
			xfProto:     "https, http",
			expectEmpty: true,
		},

		// Forwarded authorities are never canonical, regardless of syntax.
		{
			name:        "XF-Host with embedded scheme is ignored",
			trustProxy:  true,
			xfHost:      "https://evil.com",
			expectEmpty: true,
		},
		// Without TrustProxy, even legitimately-set XF-Host is ignored.
		{
			name:        "untrusted proxy headers are ignored",
			trustProxy:  false,
			xfHost:      "app.example.com",
			xfProto:     schemeHTTPS,
			expectEmpty: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/users/forgot-password", nil)
			if tc.xfHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.xfHost)
			}
			if tc.xfProto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.xfProto)
			}

			opts := &config.Options{
				Hostname:   tc.hostname,
				TrustProxy: tc.trustProxy,
			}

			got := SecureBaseURL(req, opts)
			if tc.expectEmpty {
				assert.Empty(t, got, "expected empty (refuse), got %q", got)
				return
			}
			assert.Equal(t, tc.expectURL, got)
		})
	}
}

func TestFirstHeaderValue(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"foo", "foo"},
		{"foo, bar", "foo"},
		{"foo,bar", "foo"},
		{"  foo , bar", "foo"},
		{"https, http", schemeHTTPS},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			assert.Equal(t, c.want, firstHeaderValue(c.in))
		})
	}
}
