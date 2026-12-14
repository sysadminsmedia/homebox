package services

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// rbacEnv is an isolated database so that instance-wide rules (first user,
// last administrator) are not influenced by other tests.
type rbacEnv struct {
	db    *ent.Client
	repos *repo.AllRepos
	svc   *AllServices
	ctx   context.Context
}

func newRBACEnv(t *testing.T, opts ...OptionsFunc) *rbacEnv {
	t.Helper()
	ctx := context.Background()
	client, err := ent.Open("sqlite3", "file:rbac"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))
	repos := repo.New(client, eventbus.New(), config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()},
		"mem://{{ .Topic }}", config.Thumbnail{}, nil)
	require.NoError(t, repos.Roles.EnsureSystemRoles(ctx))
	return &rbacEnv{db: client, repos: repos, svc: New(repos, opts...), ctx: ctx}
}

// user creates an account with global roles and, optionally, a membership.
func (e *rbacEnv) user(t *testing.T, roles []uuid.UUID, gid uuid.UUID, memberRole uuid.UUID) Context {
	t.Helper()
	u, err := e.repos.Users.Create(e.ctx, repo.UserCreate{
		Name:             fk.Str(8),
		Email:            fk.Email(),
		Password:         new(fk.Str(10)),
		DefaultGroupID:   gid,
		MembershipRoleID: memberRole,
		RoleIDs:          roles,
	})
	require.NoError(t, err)
	return Context{Context: e.ctx, UID: u.ID, GID: gid}
}

func (e *rbacEnv) group(t *testing.T) uuid.UUID {
	t.Helper()
	g, err := e.repos.Groups.GroupCreate(e.ctx, fk.Str(8), uuid.Nil)
	require.NoError(t, err)
	return g.ID
}

func ids(xs ...uuid.UUID) []uuid.UUID { return xs }

func requireStatus(t *testing.T, err error, status int) {
	t.Helper()
	require.Error(t, err)
	var reqErr *validate.RequestError
	require.ErrorAs(t, err, &reqErr, "expected a request error, got %T: %v", err, err)
	assert.Equal(t, status, reqErr.Status, reqErr.Error())
}

func TestRBAC_CollectionPermissionResolution(t *testing.T) {
	e := newRBACEnv(t)
	g1, g2 := e.group(t), e.group(t)

	viewer := e.user(t, ids(permissions.RoleIDUser), g1, permissions.RoleIDViewer)
	admin := e.user(t, ids(permissions.RoleIDAdmin), uuid.Nil, uuid.Nil)
	outsider := e.user(t, ids(permissions.RoleIDViewer), uuid.Nil, uuid.Nil)

	t.Run("membership role applies only in its collection", func(t *testing.T) {
		p1, err := e.svc.Authz.CollectionPermissions(e.ctx, viewer.UID, g1)
		require.NoError(t, err)
		assert.True(t, p1.Has(permissions.CollectionView, permissions.ItemsView))
		assert.False(t, p1.HasAny(permissions.ItemsCreate, permissions.ItemsEdit, permissions.ItemsDelete, permissions.DataExport))

		p2, err := e.svc.Authz.CollectionPermissions(e.ctx, viewer.UID, g2)
		require.NoError(t, err)
		assert.Empty(t, p2)
	})

	t.Run("global role permissions do not leak into collections without a grant", func(t *testing.T) {
		// viewer holds the global User role, which has items.edit, but that
		// does not apply in g1 where the membership role is Viewer.
		p, err := e.svc.Authz.CollectionPermissions(e.ctx, viewer.UID, g1)
		require.NoError(t, err)
		assert.False(t, p.Has(permissions.ItemsEdit))
	})

	t.Run("role grant opens a collection to every holder", func(t *testing.T) {
		p, err := e.svc.Authz.CollectionPermissions(e.ctx, outsider.UID, g2)
		require.NoError(t, err)
		assert.Empty(t, p)

		_, err = e.repos.Roles.AddGrant(e.ctx, g2, permissions.RoleIDViewer)
		require.NoError(t, err)
		p, err = e.svc.Authz.CollectionPermissions(e.ctx, outsider.UID, g2)
		require.NoError(t, err)
		assert.True(t, p.Has(permissions.CollectionView, permissions.ItemsView))
		assert.False(t, p.Has(permissions.ItemsEdit))
		// Global permissions are never collection permissions.
		assert.False(t, p.HasAny(permissions.UsersView, permissions.CollectionsCreate))

		access, err := e.svc.Authz.AccessibleCollections(e.ctx, outsider.UID)
		require.NoError(t, err)
		assert.Contains(t, access, g2)
		assert.NotContains(t, access, g1)
	})

	t.Run("manage_all reaches every collection", func(t *testing.T) {
		access, err := e.svc.Authz.AccessibleCollections(e.ctx, admin.UID)
		require.NoError(t, err)
		assert.Contains(t, access, g1)
		assert.Contains(t, access, g2)
		assert.True(t, access[g1].Has(permissions.AllCollection()...))
	})

	t.Run("disabled accounts have no permissions", func(t *testing.T) {
		require.NoError(t, e.repos.Users.SetDisabled(e.ctx, viewer.UID, true))
		p, err := e.svc.Authz.CollectionPermissions(e.ctx, viewer.UID, g1)
		require.NoError(t, err)
		assert.Empty(t, p)
		g, err := e.svc.Authz.GlobalPermissions(e.ctx, viewer.UID)
		require.NoError(t, err)
		assert.Empty(t, g)
	})
}

func TestRBAC_LegacyMembershipWithoutRoleID(t *testing.T) {
	e := newRBACEnv(t)
	g := e.group(t)
	owner, err := e.repos.Users.Create(e.ctx, repo.UserCreate{Name: "o", Email: fk.Email(), DefaultGroupID: g, IsOwner: true})
	require.NoError(t, err)
	member, err := e.repos.Users.Create(e.ctx, repo.UserCreate{Name: "m", Email: fk.Email(), DefaultGroupID: g})
	require.NoError(t, err)
	// Rows written before RBAC (or by an upstream build) carry only the flag.
	_, err = e.db.UserGroup.Update().ClearRoleID().Save(e.ctx)
	require.NoError(t, err)

	p, err := e.svc.Authz.CollectionPermissions(e.ctx, owner.ID, g)
	require.NoError(t, err)
	assert.True(t, p.Has(permissions.CollectionMembers, permissions.CollectionDelete), "owner flag maps to Manager")
	p, err = e.svc.Authz.CollectionPermissions(e.ctx, member.ID, g)
	require.NoError(t, err)
	assert.True(t, p.Has(permissions.ItemsEdit))
	assert.False(t, p.Has(permissions.CollectionMembers), "member flag maps to User")
}

func TestRBAC_CreateCollectionNeedsGlobalPermission(t *testing.T) {
	e := newRBACEnv(t)
	user := e.user(t, ids(permissions.RoleIDUser), uuid.Nil, uuid.Nil)
	manager := e.user(t, ids(permissions.RoleIDManager), uuid.Nil, uuid.Nil)

	_, err := e.svc.Group.CreateGroup(user, "nope")
	requireStatus(t, err, http.StatusForbidden)

	g, err := e.svc.Group.CreateGroup(manager, "mine")
	require.NoError(t, err)
	p, err := e.svc.Authz.CollectionPermissions(e.ctx, manager.UID, g.ID)
	require.NoError(t, err)
	assert.True(t, p.Has(permissions.CollectionDelete, permissions.CollectionMembers), "creator manages the new collection")
}

func TestRBAC_CollectionEscalationGuards(t *testing.T) {
	e := newRBACEnv(t)
	g := e.group(t)

	// A custom "Coordinator" role may manage members but cannot change items:
	// it covers the Viewer role, not the User role.
	coord, err := e.repos.Roles.Create(e.ctx, repo.RoleCreate{Name: "Coordinator", Permissions: []string{
		string(permissions.CollectionView), string(permissions.CollectionMembers), string(permissions.ItemsView),
		string(permissions.LabelsPrint),
	}})
	require.NoError(t, err)

	manager := e.user(t, ids(permissions.RoleIDManager), g, permissions.RoleIDManager)
	coordinator := e.user(t, ids(permissions.RoleIDUser), g, coord.ID)
	member := e.user(t, ids(permissions.RoleIDUser), g, permissions.RoleIDViewer)
	outsider := e.user(t, ids(permissions.RoleIDUser), uuid.Nil, uuid.Nil)

	t.Run("cannot hand out a stronger role", func(t *testing.T) {
		requireStatus(t, e.svc.Group.SetMemberRole(coordinator, member.UID, permissions.RoleIDUser), http.StatusForbidden)
		requireStatus(t, e.svc.Group.AddMember(coordinator, outsider.UID, permissions.RoleIDManager), http.StatusForbidden)
		_, _, err := e.svc.Group.NewInvitation(coordinator, 1, time.Now().Add(time.Hour), permissions.RoleIDManager)
		requireStatus(t, err, http.StatusForbidden)
		_, err = e.svc.Group.AddGrant(coordinator, permissions.RoleIDUser)
		requireStatus(t, err, http.StatusForbidden)
	})

	t.Run("can hand out roles within reach", func(t *testing.T) {
		require.NoError(t, e.svc.Group.AddMember(coordinator, outsider.UID, permissions.RoleIDViewer))
		_, _, err := e.svc.Group.NewInvitation(coordinator, 1, time.Now().Add(time.Hour), permissions.RoleIDViewer)
		require.NoError(t, err)
	})

	t.Run("cannot demote or remove a stronger member", func(t *testing.T) {
		requireStatus(t, e.svc.Group.SetMemberRole(coordinator, manager.UID, permissions.RoleIDViewer), http.StatusForbidden)
		requireStatus(t, e.svc.Group.RemoveMember(coordinator, manager.UID), http.StatusForbidden)
	})

	t.Run("cannot change own role", func(t *testing.T) {
		requireStatus(t, e.svc.Group.SetMemberRole(coordinator, coordinator.UID, coord.ID), http.StatusForbidden)
	})

	t.Run("members without collection.members are refused", func(t *testing.T) {
		requireStatus(t, e.svc.Group.SetMemberRole(member, outsider.UID, permissions.RoleIDViewer), http.StatusForbidden)
		_, err := e.svc.Group.AddGrant(member, permissions.RoleIDViewer)
		requireStatus(t, err, http.StatusForbidden)
	})

	t.Run("last manager of a collection stays", func(t *testing.T) {
		g2 := e.group(t)
		solo := e.user(t, ids(permissions.RoleIDManager), g2, permissions.RoleIDManager)
		other := e.user(t, ids(permissions.RoleIDUser), g2, permissions.RoleIDUser)
		require.NoError(t, e.svc.Group.SetMemberRole(solo, other.UID, permissions.RoleIDViewer))
		err := requireOtherCollectionManager(e.ctx, e.repos, g2, solo.UID, permissions.RoleIDViewer)
		requireStatus(t, err, http.StatusConflict)
	})

	t.Run("invitation role is applied on accept", func(t *testing.T) {
		_, token, err := e.svc.Group.NewInvitation(manager, 1, time.Now().Add(time.Hour), permissions.RoleIDViewer)
		require.NoError(t, err)
		joiner := e.user(t, ids(permissions.RoleIDUser), uuid.Nil, uuid.Nil)
		_, err = e.svc.Group.AcceptInvitation(joiner, token)
		require.NoError(t, err)
		r, err := e.repos.Roles.MembershipRole(e.ctx, g, joiner.UID)
		require.NoError(t, err)
		assert.Equal(t, permissions.RoleIDViewer, r.ID)
		u, err := e.repos.Users.GetOneID(e.ctx, joiner.UID)
		require.NoError(t, err)
		assert.Equal(t, g, u.DefaultGroupID, "a user without collection lands in the joined one")
	})
}

func TestRBAC_AdminUserManagement(t *testing.T) {
	e := newRBACEnv(t)
	g := e.group(t)
	admin := e.user(t, ids(permissions.RoleIDAdmin), g, permissions.RoleIDManager)
	manager := e.user(t, ids(permissions.RoleIDManager), g, permissions.RoleIDManager)
	plain := e.user(t, ids(permissions.RoleIDUser), g, permissions.RoleIDUser)

	t.Run("users.view is required to list users", func(t *testing.T) {
		_, err := e.svc.Admin.ListUsers(plain)
		requireStatus(t, err, http.StatusForbidden)
		users, err := e.svc.Admin.ListUsers(manager)
		require.NoError(t, err)
		assert.Len(t, users, 3)
	})

	t.Run("users.manage is required to change users", func(t *testing.T) {
		_, err := e.svc.Admin.UpdateUser(manager, plain.UID, AdminUserUpdate{Disabled: new(true)})
		requireStatus(t, err, http.StatusForbidden)
		_, err = e.svc.Admin.InviteUser(manager, AdminUserInvite{Name: "x", Email: fk.Email()}, "https://hb.example")
		requireStatus(t, err, http.StatusForbidden)
	})

	t.Run("invite creates an account with roles, membership and link", func(t *testing.T) {
		out, err := e.svc.Admin.InviteUser(admin, AdminUserInvite{
			Name:        "Invited",
			Email:       "Invited@Example.com",
			RoleIDs:     ids(permissions.RoleIDViewer),
			Collections: []AdminMembership{{CollectionID: g, RoleID: permissions.RoleIDUser}},
		}, "https://hb.example")
		require.NoError(t, err)
		assert.Contains(t, out.InviteURL, "https://hb.example/reset-password?token=")
		assert.Equal(t, "invited@example.com", out.User.Email)
		require.Len(t, out.User.Roles, 1)
		assert.Equal(t, permissions.RoleIDViewer, out.User.Roles[0].ID)
		require.Len(t, out.User.Collections, 1)
		assert.Equal(t, permissions.RoleIDUser, out.User.Collections[0].Role.ID)
		assert.False(t, out.User.HasPassword)

		_, err = e.svc.Admin.InviteUser(admin, AdminUserInvite{Name: "dup", Email: "invited@example.com"}, "https://hb.example")
		requireStatus(t, err, http.StatusConflict)
	})

	t.Run("cannot modify yourself", func(t *testing.T) {
		_, err := e.svc.Admin.UpdateUser(admin, admin.UID, AdminUserUpdate{Disabled: new(true)})
		requireStatus(t, err, http.StatusForbidden)
		_, err = e.svc.Admin.UpdateUser(admin, admin.UID, AdminUserUpdate{RoleIDs: new(ids(permissions.RoleIDViewer))})
		requireStatus(t, err, http.StatusForbidden)
		requireStatus(t, e.svc.Admin.DeleteUser(admin, admin.UID), http.StatusForbidden)
		// The name is fine.
		_, err = e.svc.Admin.UpdateUser(admin, admin.UID, AdminUserUpdate{Name: new("Root")})
		require.NoError(t, err)
	})

	t.Run("a user manager below administrator cannot touch administrators", func(t *testing.T) {
		// Helpdesk manages ordinary users: it holds everything the User role
		// holds plus user administration, but not roles.manage.
		userRole, err := e.repos.Roles.Get(e.ctx, permissions.RoleIDUser)
		require.NoError(t, err)
		helpdesk, err := e.repos.Roles.Create(e.ctx, repo.RoleCreate{Name: "Helpdesk", Permissions: append([]string{
			string(permissions.UsersView), string(permissions.UsersManage),
		}, userRole.Permissions...)})
		require.NoError(t, err)
		hd := e.user(t, ids(helpdesk.ID), uuid.Nil, uuid.Nil)

		_, err = e.svc.Admin.UpdateUser(hd, admin.UID, AdminUserUpdate{Disabled: new(true)})
		requireStatus(t, err, http.StatusForbidden)
		requireStatus(t, e.svc.Admin.DeleteUser(hd, admin.UID), http.StatusForbidden)
		// ... nor give anyone a role stronger than their own.
		_, err = e.svc.Admin.UpdateUser(hd, plain.UID, AdminUserUpdate{RoleIDs: new(ids(permissions.RoleIDAdmin))})
		requireStatus(t, err, http.StatusForbidden)
		_, err = e.svc.Admin.InviteUser(hd, AdminUserInvite{Name: "x", Email: fk.Email(), RoleIDs: ids(permissions.RoleIDManager)}, "https://hb.example")
		requireStatus(t, err, http.StatusForbidden)
		// Users below them are fine.
		_, err = e.svc.Admin.UpdateUser(hd, plain.UID, AdminUserUpdate{Disabled: new(true)})
		require.NoError(t, err)
		_, err = e.svc.Admin.UpdateUser(hd, plain.UID, AdminUserUpdate{Disabled: new(false)})
		require.NoError(t, err)
	})

	t.Run("disabling revokes sessions and blocks sign-in", func(t *testing.T) {
		pw := "correct horse battery"
		out, err := e.svc.Admin.InviteUser(admin, AdminUserInvite{Name: "Temp", Email: fk.Email(), Password: pw}, "https://hb.example")
		require.NoError(t, err)
		tok, err := e.svc.User.Login(e.ctx, out.User.Email, pw, false)
		require.NoError(t, err)

		_, err = e.svc.Admin.UpdateUser(admin, out.User.ID, AdminUserUpdate{Disabled: new(true)})
		require.NoError(t, err)
		_, err = e.svc.User.GetSelf(e.ctx, tok.Raw)
		require.Error(t, err, "sessions are revoked")
		_, err = e.svc.User.Login(e.ctx, out.User.Email, pw, false)
		require.ErrorIs(t, err, ErrorInvalidLogin)
	})

	t.Run("collection memberships are managed through the user", func(t *testing.T) {
		g2 := e.group(t)
		_, err := e.svc.Admin.UpdateUser(admin, plain.UID, AdminUserUpdate{Collections: &[]AdminMembership{
			{CollectionID: g, RoleID: permissions.RoleIDViewer},
			{CollectionID: g2, RoleID: permissions.RoleIDUser},
		}})
		require.NoError(t, err)
		access, err := e.svc.Authz.AccessibleCollections(e.ctx, plain.UID)
		require.NoError(t, err)
		assert.False(t, access[g].Has(permissions.ItemsEdit))
		assert.True(t, access[g2].Has(permissions.ItemsEdit))

		// A manager of g cannot place users in g2 where they hold nothing.
		_, err = e.svc.Admin.UpdateUser(manager, plain.UID, AdminUserUpdate{Collections: &[]AdminMembership{{CollectionID: g2, RoleID: permissions.RoleIDUser}}})
		requireStatus(t, err, http.StatusForbidden)
	})
}

func TestRBAC_LastAdministratorIsProtected(t *testing.T) {
	e := newRBACEnv(t)
	admin := e.user(t, ids(permissions.RoleIDAdmin), uuid.Nil, uuid.Nil)
	second := e.user(t, ids(permissions.RoleIDAdmin), uuid.Nil, uuid.Nil)

	// With two administrators one may demote the other ...
	_, err := e.svc.Admin.UpdateUser(admin, second.UID, AdminUserUpdate{RoleIDs: new(ids(permissions.RoleIDUser))})
	require.NoError(t, err)

	// ... but the remaining one cannot delete their own account or lose the role.
	requireStatus(t, e.svc.User.DeleteSelf(e.ctx, admin.UID), http.StatusConflict)

	adminRole, err := e.repos.Roles.Get(e.ctx, permissions.RoleIDAdmin)
	require.NoError(t, err)
	out, err := e.svc.Admin.UpdateRole(admin, permissions.RoleIDAdmin, repo.RoleUpdate{Name: adminRole.Name, Permissions: []string{"items.view"}})
	require.NoError(t, err)
	assert.ElementsMatch(t, permissions.NewSet(permissions.All()...).Strings(), out.Permissions, "administrator permissions are fixed")

	// A custom admin-equivalent role cannot be weakened while it is the only path.
	custom, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "Root", Permissions: []string{"users.view", "users.manage", "roles.manage"}})
	require.NoError(t, err)
	third := e.user(t, ids(custom.ID), uuid.Nil, uuid.Nil)
	_, err = e.svc.Admin.UpdateUser(admin, admin.UID, AdminUserUpdate{})
	require.NoError(t, err)
	require.NoError(t, e.repos.Roles.SetUserRoles(e.ctx, admin.UID, ids(permissions.RoleIDUser)))
	_, err = e.svc.Admin.UpdateRole(Context{Context: e.ctx, UID: third.UID}, custom.ID, repo.RoleUpdate{Name: "Root", Permissions: []string{"users.view"}})
	requireStatus(t, err, http.StatusConflict)
}

func TestRBAC_RoleManagement(t *testing.T) {
	e := newRBACEnv(t)
	admin := e.user(t, ids(permissions.RoleIDAdmin), uuid.Nil, uuid.Nil)
	g := e.group(t)

	t.Run("unknown permissions are rejected", func(t *testing.T) {
		_, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "Bad", Permissions: []string{"items.view", "nuke.everything"}})
		requireStatus(t, err, http.StatusBadRequest)
	})

	t.Run("a role manager cannot grant what they lack", func(t *testing.T) {
		rm, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "RoleManager", Permissions: []string{"roles.manage", "items.view"}})
		require.NoError(t, err)
		actor := e.user(t, ids(rm.ID), uuid.Nil, uuid.Nil)
		_, err = e.svc.Admin.CreateRole(actor, repo.RoleCreate{Name: "Escalate", Permissions: []string{"users.manage"}})
		requireStatus(t, err, http.StatusForbidden)
		// Nor raise their own role.
		_, err = e.svc.Admin.UpdateRole(actor, rm.ID, repo.RoleUpdate{Name: "RoleManager", Permissions: []string{"roles.manage", "items.view", "collections.manage_all"}})
		requireStatus(t, err, http.StatusForbidden)
		// Nor edit a role above them.
		_, err = e.svc.Admin.UpdateRole(actor, permissions.RoleIDManager, repo.RoleUpdate{Name: "Manager", Permissions: []string{"items.view"}})
		requireStatus(t, err, http.StatusForbidden)
	})

	t.Run("built-in roles cannot be deleted, used roles neither", func(t *testing.T) {
		requireStatus(t, e.svc.Admin.DeleteRole(admin, permissions.RoleIDViewer), http.StatusBadRequest)

		r, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "Temp", Permissions: []string{"collection.view"}})
		require.NoError(t, err)
		e.user(t, nil, g, r.ID)
		requireStatus(t, e.svc.Admin.DeleteRole(admin, r.ID), http.StatusConflict)

		unused, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "Unused", Permissions: []string{"collection.view"}})
		require.NoError(t, err)
		_, err = e.repos.Roles.AddGrant(e.ctx, g, unused.ID)
		require.NoError(t, err)
		require.NoError(t, e.svc.Admin.DeleteRole(admin, unused.ID))
		grants, err := e.repos.Roles.Grants(e.ctx, g)
		require.NoError(t, err)
		assert.Empty(t, grants, "grants go with the role")
	})

	t.Run("names are unique", func(t *testing.T) {
		_, err := e.svc.Admin.CreateRole(admin, repo.RoleCreate{Name: "Viewer"})
		requireStatus(t, err, http.StatusConflict)
	})
}

func TestRBAC_Registration(t *testing.T) {
	e := newRBACEnv(t)

	first, err := e.svc.User.RegisterUser(e.ctx, UserRegistration{Name: "First", Email: fk.Email(), Password: "password123"})
	require.NoError(t, err)
	perms, err := e.svc.Authz.GlobalPermissions(e.ctx, first.ID)
	require.NoError(t, err)
	assert.True(t, perms.Has(permissions.All()...), "the first account administers the instance")
	assert.NotEqual(t, uuid.Nil, first.DefaultGroupID)

	second, err := e.svc.User.RegisterUser(e.ctx, UserRegistration{Name: "Second", Email: fk.Email(), Password: "password123"})
	require.NoError(t, err)
	assert.Equal(t, uuid.Nil, second.DefaultGroupID, "the default User role may not create collections")
	perms, err = e.svc.Authz.GlobalPermissions(e.ctx, second.ID)
	require.NoError(t, err)
	assert.False(t, perms.Has(permissions.CollectionsCreate))

	// Accounts without a collection can still sign in.
	_, err = e.svc.User.Login(e.ctx, second.Email, "password123", false)
	require.NoError(t, err)

	// Registering through an invitation joins with the invitation's role.
	ctx := Context{Context: e.ctx, UID: first.ID, GID: first.DefaultGroupID}
	_, token, err := e.svc.Group.NewInvitation(ctx, 1, time.Now().Add(time.Hour), permissions.RoleIDViewer)
	require.NoError(t, err)
	third, err := e.svc.User.RegisterUser(e.ctx, UserRegistration{Name: "Third", Email: fk.Email(), Password: "password123", GroupToken: token})
	require.NoError(t, err)
	r, err := e.repos.Roles.MembershipRole(e.ctx, first.DefaultGroupID, third.ID)
	require.NoError(t, err)
	assert.Equal(t, permissions.RoleIDViewer, r.ID)

	// A configured default role with collections.create restores self-service collections.
	e2 := newRBACEnv(t, WithDefaultRole(permissions.RoleKeyManager))
	_, err = e2.svc.User.RegisterUser(e2.ctx, UserRegistration{Name: "A", Email: fk.Email(), Password: "password123"})
	require.NoError(t, err)
	b, err := e2.svc.User.RegisterUser(e2.ctx, UserRegistration{Name: "B", Email: fk.Email(), Password: "password123"})
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, b.DefaultGroupID)
}

func TestRBAC_SoleAccountMayDeleteItself(t *testing.T) {
	e := newRBACEnv(t)
	only := e.user(t, ids(permissions.RoleIDAdmin), uuid.Nil, uuid.Nil)

	// Nobody is locked out when the only account goes away; the next
	// registration becomes administrator again.
	require.NoError(t, e.svc.User.DeleteSelf(e.ctx, only.UID))
}
