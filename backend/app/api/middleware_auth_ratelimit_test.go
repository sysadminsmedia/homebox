package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

func testAuthLimiter(t *testing.T) *authRateLimiter {
	t.Helper()
	l := newAuthRateLimiter(config.AuthRateLimit{
		Enabled: true, MaxAttempts: 5, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, Window: time.Minute,
	})
	t.Cleanup(l.Stop)
	return l
}

func TestAuthRateLimiterSuccessOnlyClearsSameAccount(t *testing.T) {
	l := testAuthLimiter(t)
	now := time.Now()

	// Attacker logs into their own account after every four guesses.
	blocked := false
	for i := 0; i < 20 && !blocked; i++ {
		if _, ok := l.shouldAllow("ip|login", now); !ok {
			blocked = true
			break
		}
		l.record("ip|login", "victim@example.com", now, false)
		if i%4 == 3 {
			l.record("ip|login", "attacker@example.com", now, true)
		}
	}
	assert.True(t, blocked, "logging into another account must not reset the lockout")
}

func TestAuthRateLimiterSuccessClearsOwnFailures(t *testing.T) {
	l := testAuthLimiter(t)
	now := time.Now()

	// Someone who mistypes and then gets it right starts fresh every time.
	for range 5 {
		for range 4 {
			l.record("ip|login", "user@example.com", now, false)
		}
		_, ok := l.shouldAllow("ip|login", now)
		require.True(t, ok)
		l.record("ip|login", "user@example.com", now, true)
	}
	assert.Empty(t, l.state)
}

// Drives the real login handler, so the account name has to travel from the
// request body to the limiter.
func TestLoginRateLimitNotResetByOtherAccount(t *testing.T) {
	a, _ := newAuthTestApp(t)
	a.conf.Options.AllowLocalLogin = true
	a.authLimiter = testAuthLimiter(t)

	ctrl := v1.NewControllerV1(a.services, a.repos, nil, a.conf)
	h := errchain.New(mid.Errors(zerolog.Nop())).ToHandlerFunc(
		ctrl.HandleAuthLogin(providers.NewLocalProvider(a.services.User)), a.mwAuthRateLimit)

	login := func(path, user, password string) int {
		body := `{"username":"` + user + `","password":"` + password + `"}`
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec.Code
	}

	const path = "/api/v1/users/login"
	codes := map[int]int{}
	for i := range 12 {
		// Alternate the trailing slash: both forms must share one counter.
		codes[login(path+strings.Repeat("/", i%2), "victim@example.com", "wrong")]++
		if i%4 == 3 {
			login(path, "auth-test@example.com", "correct horse battery staple")
		}
	}
	assert.Equal(t, 6, codes[http.StatusUnauthorized], "guesses let through: %v", codes)
	assert.Equal(t, 6, codes[http.StatusTooManyRequests], "guesses blocked: %v", codes)
}
