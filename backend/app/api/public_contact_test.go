package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

func (o *mcpOwner) setContact(message, details string) {
	o.t.Helper()
	_, err := o.a.repos.Groups.GroupUpdate(context.Background(), o.gid, repo.GroupUpdate{
		Name: "home", Currency: "usd", ContactMessage: &message, ContactDetails: &details,
	})
	require.NoError(o.t, err)
}

// newContactOwner is newMCPOwner with the REST routes mounted, since the
// lookup is not part of the MCP router.
func newContactOwner(t *testing.T, tune ...func(*config.Config)) *mcpOwner {
	t.Helper()
	o := newMCPOwner(t, tune...)
	o.a.bus = eventbus.New()
	o.r = chi.NewMux()
	o.a.mountRoutes(o.r, errchain.New(mid.Errors(zerolog.Nop())), o.a.repos)
	return o
}

func (o *mcpOwner) publicContact(query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	o.r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/contact"+query, nil))
	return rec
}

func TestPublicContact_NeedsNoLogin(t *testing.T) {
	o := newContactOwner(t)
	o.setContact("Please return me", "owner@example.com")
	item := o.item("Drill", o.location("Shed", uuid.Nil))

	rec := o.publicContact("?entity=" + item.String())

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"message":"Please return me","details":"owner@example.com"}`, rec.Body.String())
}

// A malformed ID is just a link we cannot resolve, not an error: the login
// screen has nothing useful to do with one.
func TestPublicContact_IgnoresMalformedIDs(t *testing.T) {
	o := newContactOwner(t)
	o.setContact("", "owner@example.com")

	rec := o.publicContact("?entity=nope&assetId=abc")

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"message":"","details":""}`, rec.Body.String())
}

func TestPublicContact_EmptyInDemoMode(t *testing.T) {
	o := newContactOwner(t, func(c *config.Config) { c.Demo = true })
	o.setContact("Please return me", "owner@example.com")
	item := o.item("Drill", o.location("Shed", uuid.Nil))

	rec := o.publicContact("?entity=" + item.String())

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"message":"","details":""}`, rec.Body.String())
}

func TestPublicContact_RateLimited(t *testing.T) {
	o := newContactOwner(t, func(c *config.Config) { c.Auth.RateLimit.Enabled = true })
	o.a.publicContactLimiter = newSimpleRateLimiter(1, time.Minute, false)
	t.Cleanup(o.a.publicContactLimiter.Stop)
	// The middleware is bound when routes are mounted.
	o.r = chi.NewMux()
	o.a.mountRoutes(o.r, errchain.New(mid.Errors(zerolog.Nop())), o.a.repos)

	assert.Equal(t, http.StatusOK, o.publicContact("").Code)
	assert.Equal(t, http.StatusTooManyRequests, o.publicContact("").Code)
}
