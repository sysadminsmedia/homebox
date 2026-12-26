package v1

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/v1/users/login", nil)
	r.RemoteAddr = "10.0.0.5:51234"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")

	assert.Equal(t, "10.0.0.5", clientIP(r, false), "forwarding headers must be ignored without TrustProxy")
	assert.Equal(t, "203.0.113.9", clientIP(r, true))

	r.Header.Set("X-Real-IP", "198.51.100.7")
	assert.Equal(t, "198.51.100.7", clientIP(r, true))

	r.RemoteAddr = "not-a-host-port"
	assert.Equal(t, "not-a-host-port", clientIP(r, false))
}
