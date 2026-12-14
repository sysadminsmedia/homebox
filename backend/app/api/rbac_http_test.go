package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

// rbacHTTP drives the real router (middleware + routes) so that the tests
// prove enforcement at the API boundary, not just in services.
type rbacHTTP struct {
	t      *testing.T
	router http.Handler
	repos  *repo.AllRepos
	svc    *services.AllServices
}

const rbacPassword = "correct horse battery staple"

func newRBACHTTP(t *testing.T) *rbacHTTP {
	t.Helper()
	hasher.SetAPIKeyPepper([]byte("test-api-key-pepper"))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	client, err := ent.Open("sqlite3", "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))

	bus := eventbus.New()
	go func() { _ = bus.Run(ctx) }()

	repos := repo.New(client, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()},
		"mem://{{ .Topic }}", config.Thumbnail{}, nil)
	require.NoError(t, repos.Roles.EnsureSystemRoles(ctx))
	svc := services.New(repos)

	conf := &config.Config{Web: config.WebConfig{AppBase: "/"}}
	a := &app{conf: conf, repos: repos, services: svc, bus: bus, db: client}
	r := chi.NewRouter()
	a.mountRoutes(r, errchain.New(mid.Errors(zerolog.Nop())), repos)

	return &rbacHTTP{t: t, router: r, repos: repos, svc: svc}
}

type rbacUser struct {
	id    uuid.UUID
	token string
}

func (h *rbacHTTP) user(roles []uuid.UUID, gid, memberRole uuid.UUID) rbacUser {
	h.t.Helper()
	ctx := context.Background()
	pw, err := hasher.HashPassword(rbacPassword)
	require.NoError(h.t, err)
	email := uuid.NewString()[:8] + "@example.com"
	u, err := h.repos.Users.Create(ctx, repo.UserCreate{
		Name: "u", Email: email, Password: &pw,
		DefaultGroupID: gid, MembershipRoleID: memberRole, RoleIDs: roles,
	})
	require.NoError(h.t, err)
	tok, err := h.svc.User.Login(ctx, email, rbacPassword, false)
	require.NoError(h.t, err)
	return rbacUser{id: u.ID, token: tok.Raw}
}

func (h *rbacHTTP) group(name string) uuid.UUID {
	h.t.Helper()
	g, err := h.repos.Groups.GroupCreate(context.Background(), name, uuid.Nil)
	require.NoError(h.t, err)
	return g.ID
}

func (h *rbacHTTP) item(gid uuid.UUID, name string) repo.EntityOut {
	h.t.Helper()
	e, err := h.repos.Entities.Create(context.Background(), gid, repo.EntityCreate{Name: name, AssetID: 0})
	require.NoError(h.t, err)
	return e
}

func (h *rbacHTTP) do(u rbacUser, method, path string, tenant uuid.UUID, body any) *httptest.ResponseRecorder {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(h.t, err)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Authorization", "Bearer "+u.token)
	req.Header.Set("Content-Type", "application/json")
	if tenant != uuid.Nil {
		req.Header.Set("X-Tenant", tenant.String())
	}
	rec := httptest.NewRecorder()
	h.router.ServeHTTP(rec, req)
	return rec
}

func (h *rbacHTTP) status(u rbacUser, method, path string, tenant uuid.UUID, body any) int {
	h.t.Helper()
	return h.do(u, method, path, tenant, body).Code
}

func TestRBACHTTP_CollectionPermissions(t *testing.T) {
	h := newRBACHTTP(t)
	gA, gB := h.group("A"), h.group("B")

	manager := h.user([]uuid.UUID{permissions.RoleIDManager}, gA, permissions.RoleIDManager)
	viewer := h.user([]uuid.UUID{permissions.RoleIDUser}, gA, permissions.RoleIDViewer)
	member := h.user([]uuid.UUID{permissions.RoleIDUser}, gA, permissions.RoleIDUser)
	ownerB := h.user([]uuid.UUID{permissions.RoleIDManager}, gB, permissions.RoleIDManager)

	itemA := h.item(gA, "Drill A")
	itemB := h.item(gB, "Secret B")

	t.Run("viewer reads but cannot write", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, h.status(viewer, http.MethodGet, "/api/v1/entities", gA, nil))
		assert.Equal(t, http.StatusOK, h.status(viewer, http.MethodGet, "/api/v1/entities/"+itemA.ID.String(), gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodPost, "/api/v1/entities", gA, map[string]any{"name": "x"}))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodDelete, "/api/v1/entities/"+itemA.ID.String(), gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodPut, "/api/v1/entities/"+itemA.ID.String(), gA, map[string]any{"name": "renamed"}))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodPost, "/api/v1/tags", gA, map[string]any{"name": "t"}))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodGet, "/api/v1/entities/export", gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodGet, "/api/v1/group/exports", gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodGet, "/api/v1/reporting/bill-of-materials", gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(viewer, http.MethodPost, "/api/v1/label-templates", gA, map[string]any{"name": "t"}))
	})

	t.Run("member works with items but cannot administer the collection", func(t *testing.T) {
		assert.Equal(t, http.StatusCreated, h.status(member, http.MethodPost, "/api/v1/entities", gA, map[string]any{"name": "new"}))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodPut, "/api/v1/groups", gA, map[string]any{"name": "x", "currency": "USD"}))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodDelete, "/api/v1/groups", gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodPost, "/api/v1/groups/invitations", gA, map[string]any{"uses": 1}))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodPost, "/api/v1/actions/wipe-inventory", gA, nil))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodPost, "/api/v1/groups", uuid.Nil, map[string]any{"name": "new"}))
	})

	t.Run("manager administers the collection", func(t *testing.T) {
		assert.Equal(t, http.StatusCreated, h.status(manager, http.MethodPost, "/api/v1/groups/invitations", gA, map[string]any{"uses": 1}))
		assert.Equal(t, http.StatusNoContent, h.status(manager, http.MethodPut, "/api/v1/groups/members/"+viewer.id.String(), gA, map[string]any{"roleId": permissions.RoleIDViewer}))
		assert.Equal(t, http.StatusCreated, h.status(manager, http.MethodPost, "/api/v1/groups", uuid.Nil, map[string]any{"name": "Werkstatt"}))
	})

	t.Run("no cross-tenant access", func(t *testing.T) {
		// Selecting a foreign collection is refused outright.
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodGet, "/api/v1/entities", gB, nil))
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodGet, "/api/v1/entities/"+itemB.ID.String(), gB, nil))
		// Direct ID access from the own collection does not reach foreign items.
		assert.Equal(t, http.StatusNotFound, h.status(member, http.MethodGet, "/api/v1/entities/"+itemB.ID.String(), gA, nil))
		assert.Equal(t, http.StatusNotFound, h.status(member, http.MethodDelete, "/api/v1/entities/"+itemB.ID.String(), gA, nil))
		// Quick labels resolve IDs inside the tenant only.
		assert.Equal(t, http.StatusNotFound, h.status(member, http.MethodPost, "/api/v1/labels/quick", gA, map[string]any{
			"entityIds": []uuid.UUID{itemB.ID}, "height": 12, "format": "json", "baseUrl": "https://hb.example",
		}))
		// Search never returns foreign items.
		rec := h.do(member, http.MethodGet, "/api/v1/entities?q=Secret", gA, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.NotContains(t, rec.Body.String(), "Secret B")
		// The other owner cannot see collection A either.
		assert.Equal(t, http.StatusForbidden, h.status(ownerB, http.MethodGet, "/api/v1/groups", gA, nil))
	})

	t.Run("collection list only shows accessible collections", func(t *testing.T) {
		rec := h.do(member, http.MethodGet, "/api/v1/groups/all", uuid.Nil, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		var groups []repo.Group
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &groups))
		require.Len(t, groups, 1)
		assert.Equal(t, gA, groups[0].ID)
		assert.Contains(t, groups[0].Permissions, string(permissions.ItemsEdit))
	})

	t.Run("members may leave but not remove others", func(t *testing.T) {
		leaver := h.user([]uuid.UUID{permissions.RoleIDUser}, gA, permissions.RoleIDViewer)
		assert.Equal(t, http.StatusForbidden, h.status(leaver, http.MethodDelete, "/api/v1/groups/members/"+member.id.String(), gA, nil))
		rec := h.do(leaver, http.MethodDelete, "/api/v1/groups/members/"+leaver.id.String(), gA, nil)
		assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
		assert.Equal(t, http.StatusForbidden, h.status(leaver, http.MethodGet, "/api/v1/entities", gA, nil))
	})

	t.Run("a role grant opens a collection", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, h.status(member, http.MethodGet, "/api/v1/entities", gB, nil))
		_, err := h.repos.Roles.AddGrant(context.Background(), gB, permissions.RoleIDUser)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, h.status(member, http.MethodGet, "/api/v1/entities/"+itemB.ID.String(), gB, nil))
	})
}

func TestRBACHTTP_MoveNeedsItemsMove(t *testing.T) {
	h := newRBACHTTP(t)
	g := h.group("G")
	ctx := context.Background()
	editor, err := h.repos.Roles.Create(ctx, repo.RoleCreate{Name: "Editor", Permissions: []string{
		"collection.view", "items.view", "items.edit",
	}})
	require.NoError(t, err)
	u := h.user(nil, g, editor.ID)

	loc, err := h.repos.Entities.CreateContainer(ctx, g, repo.EntityCreate{Name: "Shelf"})
	require.NoError(t, err)
	it := h.item(g, "Box")

	// Editing in place is allowed, moving is not.
	assert.Equal(t, http.StatusOK, h.status(u, http.MethodPatch, "/api/v1/entities/"+it.ID.String(), g, map[string]any{"quantity": 3}))
	assert.Equal(t, http.StatusForbidden, h.status(u, http.MethodPatch, "/api/v1/entities/"+it.ID.String(), g, map[string]any{"parentId": loc.ID}))

	require.NoError(t, h.repos.Roles.SetMembershipRole(ctx, g, u.id, permissions.RoleIDUser))
	assert.Equal(t, http.StatusOK, h.status(u, http.MethodPatch, "/api/v1/entities/"+it.ID.String(), g, map[string]any{"parentId": loc.ID}))
}

func TestRBACHTTP_AdminAndAccountRoutes(t *testing.T) {
	h := newRBACHTTP(t)
	g := h.group("G")
	admin := h.user([]uuid.UUID{permissions.RoleIDAdmin}, g, permissions.RoleIDManager)
	plain := h.user([]uuid.UUID{permissions.RoleIDUser}, g, permissions.RoleIDUser)
	homeless := h.user([]uuid.UUID{permissions.RoleIDUser}, uuid.Nil, uuid.Nil)

	t.Run("admin area needs global permissions", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, h.status(plain, http.MethodGet, "/api/v1/admin/users", uuid.Nil, nil))
		assert.Equal(t, http.StatusForbidden, h.status(plain, http.MethodPost, "/api/v1/admin/roles", uuid.Nil, map[string]any{"name": "x"}))
		assert.Equal(t, http.StatusOK, h.status(admin, http.MethodGet, "/api/v1/admin/users", uuid.Nil, nil))
		assert.Equal(t, http.StatusCreated, h.status(admin, http.MethodPost, "/api/v1/admin/roles", uuid.Nil, map[string]any{
			"name": "Auditor", "permissions": []string{"collection.view", "items.view"},
		}))
	})

	t.Run("accounts without a collection keep their account routes", func(t *testing.T) {
		rec := h.do(homeless, http.MethodGet, "/api/v1/users/self", uuid.Nil, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"permissions":["collection.view"`)
		assert.Equal(t, http.StatusOK, h.status(homeless, http.MethodGet, "/api/v1/groups/all", uuid.Nil, nil))
		// ... but every inventory route is closed.
		assert.Equal(t, http.StatusForbidden, h.status(homeless, http.MethodGet, "/api/v1/entities", uuid.Nil, nil))
		assert.Equal(t, http.StatusNoContent, h.status(homeless, http.MethodPost, "/api/v1/users/logout", uuid.Nil, nil))
	})

	t.Run("disabled accounts are locked out immediately", func(t *testing.T) {
		key, err := h.svc.User.CreateAPIKey(context.Background(), plain.id, repo.APIKeyCreate{Name: "k"})
		require.NoError(t, err)
		apiKeyUser := rbacUser{id: plain.id, token: key.Token}
		assert.Equal(t, http.StatusOK, h.status(apiKeyUser, http.MethodGet, "/api/v1/entities", g, nil))

		assert.Equal(t, http.StatusOK, h.status(admin, http.MethodPut, "/api/v1/admin/users/"+plain.id.String(), uuid.Nil, map[string]any{"disabled": true}))
		assert.Equal(t, http.StatusUnauthorized, h.status(plain, http.MethodGet, "/api/v1/users/self", uuid.Nil, nil))
		assert.Equal(t, http.StatusUnauthorized, h.status(apiKeyUser, http.MethodGet, "/api/v1/entities", g, nil))
	})

	t.Run("quick labels render for permitted users", func(t *testing.T) {
		it := h.item(g, "Akku")
		rec := h.do(admin, http.MethodPost, "/api/v1/labels/quick", g, map[string]any{
			"entityIds": []uuid.UUID{it.ID}, "preset": "ptouch_tze_12", "format": "json",
			"showName": true, "compact": true, "baseUrl": "https://hb.example",
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `\u003csvg`)

		rec = h.do(admin, http.MethodPost, "/api/v1/labels/quick", g, map[string]any{
			"entityIds": []uuid.UUID{it.ID}, "preset": "ptouch_tze_24", "format": "pdf", "baseUrl": "https://hb.example",
		})
		require.Equal(t, http.StatusOK, rec.Code)
		assert.True(t, strings.HasPrefix(rec.Body.String(), "%PDF"))

		assert.Equal(t, http.StatusBadRequest, h.status(admin, http.MethodPost, "/api/v1/labels/quick", g, map[string]any{
			"entityIds": []uuid.UUID{it.ID}, "height": 12, "format": "json", "baseUrl": "javascript:alert(1)",
		}))
	})
}
