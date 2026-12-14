package v1

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// adminBaseURL is the base of links handed to administrators (invitation
// links). It prefers the operator-configured hostname and includes the app's
// sub-path.
func (ctrl *V1Controller) adminBaseURL(r *http.Request) string {
	base := SecureBaseURL(r, &ctrl.config.Options)
	if base == "" {
		base = GetHBURL(r, &ctrl.config.Options, ctrl.url)
	}
	base = strings.TrimRight(base, "/")
	if sub := strings.TrimRight(ctrl.config.Web.AppBase, "/"); sub != "" && !strings.HasSuffix(base, sub) {
		base += sub
	}
	return base
}

// HandleAdminPermissions godoc
//
//	@Summary	List all permissions
//	@Tags		Admin
//	@Produce	json
//	@Success	200	{object}	[]permissions.Definition
//	@Router		/v1/admin/permissions [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminPermissions() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]permissions.Definition, error) {
		return ctrl.svc.Admin.Permissions(), nil
	}
	return adapters.Command(fn, http.StatusOK)
}

// HandleAdminUsersGetAll godoc
//
//	@Summary	List users
//	@Tags		Admin
//	@Produce	json
//	@Success	200	{object}	[]repo.AdminUserOut
//	@Router		/v1/admin/users [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminUsersGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.AdminUserOut, error) {
		return ctrl.svc.Admin.ListUsers(services.NewContext(r.Context()))
	}
	return adapters.Command(fn, http.StatusOK)
}

// HandleAdminUserGet godoc
//
//	@Summary	Get a user
//	@Tags		Admin
//	@Produce	json
//	@Param		id	path		string	true	"User ID"
//	@Success	200	{object}	repo.AdminUserOut
//	@Router		/v1/admin/users/{id} [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminUserGet() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (repo.AdminUserOut, error) {
		return ctrl.svc.Admin.GetUser(services.NewContext(r.Context()), id)
	}
	return adapters.CommandID("id", fn, http.StatusOK)
}

// HandleAdminUserInvite godoc
//
//	@Summary	Invite (create) a user
//	@Description	Creates an account with global roles and collection memberships. Without
//	@Description	a password the response carries a one-time link (7 days) to set one.
//	@Tags		Admin
//	@Produce	json
//	@Param		payload	body		services.AdminUserInvite	true	"User"
//	@Success	201		{object}	services.AdminUserInviteOut
//	@Router		/v1/admin/users [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminUserInvite() errchain.HandlerFunc {
	fn := func(r *http.Request, body services.AdminUserInvite) (services.AdminUserInviteOut, error) {
		return ctrl.svc.Admin.InviteUser(services.NewContext(r.Context()), body, ctrl.adminBaseURL(r))
	}
	return adapters.Action(fn, http.StatusCreated)
}

// HandleAdminUserUpdate godoc
//
//	@Summary	Update a user
//	@Description	Changes name, email, global roles, collection memberships or the
//	@Description	disabled flag. Omitted fields stay unchanged.
//	@Tags		Admin
//	@Produce	json
//	@Param		id		path		string						true	"User ID"
//	@Param		payload	body		services.AdminUserUpdate	true	"Changes"
//	@Success	200		{object}	repo.AdminUserOut
//	@Router		/v1/admin/users/{id} [Put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminUserUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID, body services.AdminUserUpdate) (repo.AdminUserOut, error) {
		return ctrl.svc.Admin.UpdateUser(services.NewContext(r.Context()), id, body)
	}
	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleAdminUserDelete godoc
//
//	@Summary	Delete a user
//	@Tags		Admin
//	@Produce	json
//	@Param		id	path	string	true	"User ID"
//	@Success	204
//	@Router		/v1/admin/users/{id} [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdminUserDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (any, error) {
		return nil, ctrl.svc.Admin.DeleteUser(services.NewContext(r.Context()), id)
	}
	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleRolesGetAll godoc
//
//	@Summary	List roles
//	@Tags		Admin
//	@Produce	json
//	@Success	200	{object}	[]repo.RoleOut
//	@Router		/v1/roles [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRolesGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.RoleOut, error) {
		return ctrl.svc.Admin.ListRoles(services.NewContext(r.Context()))
	}
	return adapters.Command(fn, http.StatusOK)
}

// HandleRoleCreate godoc
//
//	@Summary	Create a role
//	@Tags		Admin
//	@Produce	json
//	@Param		payload	body		repo.RoleCreate	true	"Role"
//	@Success	201		{object}	repo.RoleOut
//	@Router		/v1/admin/roles [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRoleCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body repo.RoleCreate) (repo.RoleOut, error) {
		return ctrl.svc.Admin.CreateRole(services.NewContext(r.Context()), body)
	}
	return adapters.Action(fn, http.StatusCreated)
}

// HandleRoleUpdate godoc
//
//	@Summary	Update a role
//	@Tags		Admin
//	@Produce	json
//	@Param		id		path		string			true	"Role ID"
//	@Param		payload	body		repo.RoleUpdate	true	"Role"
//	@Success	200		{object}	repo.RoleOut
//	@Router		/v1/admin/roles/{id} [Put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRoleUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID, body repo.RoleUpdate) (repo.RoleOut, error) {
		return ctrl.svc.Admin.UpdateRole(services.NewContext(r.Context()), id, body)
	}
	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleRoleDelete godoc
//
//	@Summary	Delete a role
//	@Tags		Admin
//	@Produce	json
//	@Param		id	path	string	true	"Role ID"
//	@Success	204
//	@Router		/v1/admin/roles/{id} [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRoleDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (any, error) {
		return nil, ctrl.svc.Admin.DeleteRole(services.NewContext(r.Context()), id)
	}
	return adapters.CommandID("id", fn, http.StatusNoContent)
}
