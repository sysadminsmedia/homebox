package httputil

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetScheme(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	assert.Equal(t, "http", GetScheme(req, false))
	assert.Equal(t, "http", GetScheme(req, true))

	req.Header.Set("X-Forwarded-Proto", "https, http")
	assert.Equal(t, "http", GetScheme(req, false), "untrusted proxy header ignored")
	assert.Equal(t, "https", GetScheme(req, true), "first hop https honored")

	req.Header.Set("X-Forwarded-Proto", "http, https")
	assert.Equal(t, "http", GetScheme(req, true), "first hop http honored")

	tlsReq := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	tlsReq.TLS = &tls.ConnectionState{}
	assert.Equal(t, "https", GetScheme(tlsReq, false))
}

func TestNormalizeOrigin(t *testing.T) {
	valid := map[string]string{
		"https://Example.COM/":     "https://example.com",
		"https://example.com:443":  "https://example.com",
		"http://example.com:80/":   "http://example.com",
		"http://localhost:7745":    "http://localhost:7745",
		"https://[::1]:8443/":      "https://[::1]:8443",
		"http://[::1]:80":          "http://[::1]",
		"https://home.example.com": "https://home.example.com",
	}
	gotTrimmed, okTrimmed := NormalizeOrigin("  https://home.example.com ")
	assert.True(t, okTrimmed)
	assert.Equal(t, "https://home.example.com", gotTrimmed)
	for in, want := range valid {
		got, ok := NormalizeOrigin(in)
		assert.True(t, ok, "expected valid: %q", in)
		assert.Equal(t, want, got, "input: %q", in)
	}

	invalid := []string{
		"",
		"example.com",
		"ftp://example.com",
		"https://user:pass@example.com",
		"https://example.com/subpath",
		"https://example.com?a=1",
		"https://example.com#frag",
	}
	for _, in := range invalid {
		_, ok := NormalizeOrigin(in)
		assert.False(t, ok, "expected invalid: %q", in)
	}
}

func TestCanonicalRequestOrigin(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://internal:7745/api", nil)
	req.Host = "internal:7745"
	req.Header.Set("X-Forwarded-Proto", "https, http")
	req.Header.Set("X-Forwarded-Host", "evil.example")

	assert.Equal(t, "https://home.example", CanonicalRequestOrigin(req, "https://home.example/", true))
	assert.Equal(t, "https://home.example", CanonicalRequestOrigin(req, "home.example", true))
	assert.Equal(t, "http://home.example", CanonicalRequestOrigin(req, "home.example", false))
	assert.Equal(t, "https://internal:7745", CanonicalRequestOrigin(req, "", true))
	assert.Equal(t, "http://internal:7745", CanonicalRequestOrigin(req, "", false))
}

func TestIsSecureRequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://home.example/", nil)
	assert.False(t, IsSecureRequest(req, false, "", false))
	assert.True(t, IsSecureRequest(req, true, "", false))
	assert.True(t, IsSecureRequest(req, false, "https://home.example", false))
	req.Header.Set("X-Forwarded-Proto", "https, http")
	assert.False(t, IsSecureRequest(req, false, "", false))
	assert.True(t, IsSecureRequest(req, false, "", true))
}
