package v1

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

type (
	GroupInvitationCreate struct {
		Uses      int       `json:"uses"      validate:"required,min=1,max=100"`
		ExpiresAt time.Time `json:"expiresAt"`
		// RoleID is the membership role new members get (default: User).
		RoleID uuid.UUID `json:"roleId"`
	}

	GroupMemberAdd struct {
		UserID uuid.UUID `json:"userId" validate:"required"`
		RoleID uuid.UUID `json:"roleId" validate:"required"`
	}

	GroupMemberUpdate struct {
		RoleID uuid.UUID `json:"roleId" validate:"required"`
	}

	GroupRoleGrantCreate struct {
		RoleID uuid.UUID `json:"roleId" validate:"required"`
	}

	GroupInvitation struct {
		ID        uuid.UUID `json:"id"`
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expiresAt"`
		Uses      int       `json:"uses"`
	}

	GroupAcceptInvitationResponse struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}

	CreateRequest struct {
		Name string `json:"name" validate:"required"`
	}
)

// HandleGroupGet godoc
//
//	@Summary	Get Group
//	@Tags		Group
//	@Produce	json
//	@Success	200	{object}	repo.Group
//	@Router		/v1/groups [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupGet() errchain.HandlerFunc {
	fn := func(r *http.Request) (repo.Group, error) {
		auth := services.NewContext(r.Context())
		g, err := ctrl.repo.Groups.GroupByID(auth, auth.GID)
		if err != nil {
			return g, err
		}
		perms, err := ctrl.svc.Authz.CollectionPermissions(auth, auth.UID, auth.GID)
		if err != nil {
			return g, err
		}
		g.Permissions = perms.Strings()
		return g, nil
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupUpdate godoc
//
//	@Summary	Update Group
//	@Tags		Group
//	@Produce	json
//	@Param		payload	body		repo.GroupUpdate	true	"User Data"
//	@Success	200		{object}	repo.Group
//	@Router		/v1/groups [Put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, body repo.GroupUpdate) (repo.Group, error) {
		auth := services.NewContext(r.Context())

		ok := ctrl.svc.Currencies.IsSupported(body.Currency)
		if !ok {
			return repo.Group{}, validate.NewFieldErrors(
				validate.NewFieldError("currency", "currency '"+body.Currency+"' is not supported"),
			)
		}

		return ctrl.svc.Group.UpdateGroup(auth, body)
	}

	return adapters.Action(fn, http.StatusOK)
}

// HandleGroupInvitationsCreate godoc
//
//	@Summary	Create Group Invitation
//	@ID			groupInvitationCreate
//	@Tags		Group
//	@Produce	json
//	@Param		payload	body		GroupInvitationCreate	true	"User Data"
//	@Success	200		{object}	GroupInvitation
//	@Router		/v1/groups/invitations [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupInvitationsCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body GroupInvitationCreate) (GroupInvitation, error) {
		if body.ExpiresAt.IsZero() {
			body.ExpiresAt = time.Now().Add(time.Hour * 24)
		}

		auth := services.NewContext(r.Context())

		invitation, token, err := ctrl.svc.Group.NewInvitation(auth, body.Uses, body.ExpiresAt, body.RoleID)
		if err != nil {
			return GroupInvitation{}, err
		}

		return GroupInvitation{
			ID:        invitation.ID,
			Token:     token,
			ExpiresAt: invitation.ExpiresAt,
			Uses:      invitation.Uses,
		}, nil
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleGroupsGetAll godoc
//
//	@Summary	Get All Groups
//	@Description	Lists every collection the user may open (membership, role grant or
//	@Description	collections.manage_all) with the permissions held there.
//	@Tags		Group
//	@Produce	json
//	@Success	200	{object}	[]repo.Group
//	@Router		/v1/groups/all [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupsGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.Group, error) {
		auth := services.NewContext(r.Context())
		access, err := ctrl.svc.Authz.AccessibleCollections(auth, auth.UID)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, 0, len(access))
		for gid := range access {
			ids = append(ids, gid)
		}
		groups, err := ctrl.repo.Groups.GroupsByIDs(auth, ids)
		if err != nil {
			return nil, err
		}
		for i := range groups {
			groups[i].Permissions = access[groups[i].ID].Strings()
		}
		return groups, nil
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupCreate godoc
//
//	@Summary	Create Group
//	@Tags		Group
//	@Produce	json
//	@Param		payload	body		CreateRequest	true	"Create group request"
//	@Success	201		{object}	repo.Group
//	@Router		/v1/groups [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body CreateRequest) (repo.Group, error) {
		auth := services.NewContext(r.Context())
		return ctrl.svc.Group.CreateGroup(auth, body.Name)
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleGroupDelete godoc
//
//	@Summary	Delete Group
//	@Tags		Group
//	@Produce	json
//	@Success	204
//	@Router		/v1/groups [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupDelete() errchain.HandlerFunc {
	fn := func(r *http.Request) (any, error) {
		auth := services.NewContext(r.Context())

		// Get the current user to check their groups
		currentUser, err := ctrl.repo.Users.GetOneID(auth, auth.UID)
		if err != nil {
			return nil, err
		}

		// Safeguard: prevent deleting the only collection the user belongs to
		if len(currentUser.GroupIDs) <= 1 && slices.Contains(currentUser.GroupIDs, auth.GID) {
			return nil, validate.NewRequestError(errors.New("cannot delete the only group you are a member of"), http.StatusBadRequest)
		}

		// DeleteGroup reassigns every member's default group (the caller's
		// included) in the same transaction as the delete.
		err = ctrl.svc.Group.DeleteGroup(auth)
		return nil, err
	}

	return adapters.Command(fn, http.StatusNoContent)
}

// HandleGroupInvitationsGetAll godoc
//
//	@Summary	Get All Group Invitations
//	@Tags		Group
//	@Produce	json
//	@Success	200	{object}	[]repo.GroupInvitation
//	@Router		/v1/groups/invitations [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupInvitationsGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.GroupInvitation, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Groups.InvitationGetAll(auth, auth.GID)
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupMembersGetAll godoc
//
//	@Summary	Get All Group Members
//	@Tags		Group
//	@Produce	json
//	@Success	200	{object}	[]repo.CollectionMember
//	@Router		/v1/groups/members [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupMembersGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.CollectionMember, error) {
		auth := services.NewContext(r.Context())
		return ctrl.svc.Group.Members(auth)
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupMemberRemove godoc
//
//	@Summary	Remove User from Group
//	@Tags		Group
//	@Produce	json
//	@Param		user_id	path	string	true	"User ID"
//	@Success	204
//	@Router		/v1/groups/members/{user_id} [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupMemberRemove() errchain.HandlerFunc {
	fn := func(r *http.Request, userID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())

		// Removing yourself means leaving the collection; the service still
		// refuses when you are its last manager.
		// Safeguard: prevent removing the last member
		members, err := ctrl.repo.Users.GetUsersByGroupID(auth, auth.GID)
		if err != nil {
			return nil, err
		}
		if len(members) <= 1 {
			return nil, validate.NewRequestError(errors.New("cannot remove the last member from the group"), http.StatusBadRequest)
		}

		err = ctrl.svc.Group.RemoveMember(auth, userID)
		return nil, err
	}

	return adapters.CommandID("user_id", fn, http.StatusNoContent)
}

// HandleGroupInvitationsDelete godoc
//
//	@Summary	Delete Group Invitation
//	@Tags		Group
//	@Produce	json
//	@Param		id	path	string	true	"Invitation ID"
//	@Success	204
//	@Router		/v1/groups/invitations/{id} [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupInvitationsDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		err := ctrl.svc.Group.DeleteInvitation(auth, id)
		return nil, err
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleGroupInvitationsAccept godoc
//
//	@Summary	Accept Group Invitation
//	@ID			groupInvitationAccept
//	@Tags		Group
//	@Produce	json
//	@Param		id	path		string	true	"Invitation Token"
//	@Success	200	{object}	GroupAcceptInvitationResponse
//	@Router		/v1/groups/invitations/{id} [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupInvitationsAccept() errchain.HandlerFunc {
	fn := func(r *http.Request) (GroupAcceptInvitationResponse, error) {
		token := chi.URLParam(r, "id")
		if token == "" {
			return GroupAcceptInvitationResponse{}, validate.NewRequestError(errors.New("token is required"), http.StatusBadRequest)
		}

		auth := services.NewContext(r.Context())
		group, err := ctrl.svc.Group.AcceptInvitation(auth, token)
		if err != nil {
			if errors.Is(err, errors.New("user already a member of this group")) {
				return GroupAcceptInvitationResponse{}, validate.NewRequestError(err, http.StatusBadRequest)
			}
			return GroupAcceptInvitationResponse{}, err
		}

		return GroupAcceptInvitationResponse{ID: group.ID, Name: group.Name}, nil
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupMemberAdd godoc
//
//	@Summary	Add an existing user to the collection
//	@Tags		Group
//	@Produce	json
//	@Param		payload	body	GroupMemberAdd	true	"Member"
//	@Success	204
//	@Router		/v1/groups/members [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupMemberAdd() errchain.HandlerFunc {
	fn := func(r *http.Request, body GroupMemberAdd) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, ctrl.svc.Group.AddMember(auth, body.UserID, body.RoleID)
	}

	return adapters.Action(fn, http.StatusNoContent)
}

// HandleGroupMemberUpdate godoc
//
//	@Summary	Change a member's role in the collection
//	@Tags		Group
//	@Produce	json
//	@Param		user_id	path	string				true	"User ID"
//	@Param		payload	body	GroupMemberUpdate	true	"Role"
//	@Success	204
//	@Router		/v1/groups/members/{user_id} [Put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupMemberUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, userID uuid.UUID, body GroupMemberUpdate) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, ctrl.svc.Group.SetMemberRole(auth, userID, body.RoleID)
	}

	return adapters.ActionID("user_id", fn, http.StatusNoContent)
}

// HandleGroupRoleGrantsGetAll godoc
//
//	@Summary	List roles granted access to the collection
//	@Tags		Group
//	@Produce	json
//	@Success	200	{object}	[]repo.CollectionRoleGrant
//	@Router		/v1/groups/role-grants [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupRoleGrantsGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.CollectionRoleGrant, error) {
		return ctrl.svc.Group.Grants(services.NewContext(r.Context()))
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGroupRoleGrantCreate godoc
//
//	@Summary	Grant a role access to the collection
//	@Description	Every user holding the role globally gets the role's collection permissions here.
//	@Tags		Group
//	@Produce	json
//	@Param		payload	body		GroupRoleGrantCreate	true	"Role"
//	@Success	201		{object}	repo.CollectionRoleGrant
//	@Router		/v1/groups/role-grants [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupRoleGrantCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body GroupRoleGrantCreate) (repo.CollectionRoleGrant, error) {
		return ctrl.svc.Group.AddGrant(services.NewContext(r.Context()), body.RoleID)
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleGroupRoleGrantDelete godoc
//
//	@Summary	Revoke a role grant
//	@Tags		Group
//	@Produce	json
//	@Param		id	path	string	true	"Grant ID"
//	@Success	204
//	@Router		/v1/groups/role-grants/{id} [Delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGroupRoleGrantDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID) (any, error) {
		return nil, ctrl.svc.Group.DeleteGrant(services.NewContext(r.Context()), id)
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}
