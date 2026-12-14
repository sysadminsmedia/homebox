package services

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

// ErrNotGroupOwner is returned when a member of a collection attempts an action
// reserved for the collection's owner. Kept for API compatibility; permission
// checks now return ErrForbidden.
var ErrNotGroupOwner = errors.New("only the owner of this collection can perform this action")

type GroupService struct {
	repos *repo.AllRepos
	authz *AuthzService
}

// require asserts the acting user holds ps in the collection identified by
// ctx.GID. The route middleware is the first line of defense; this is the
// backstop, so an action wired onto weaker middleware can't silently
// reintroduce a bypass.
func (svc *GroupService) require(ctx Context, ps ...permissions.Permission) error {
	return svc.authz.RequireCollection(ctx, ps...)
}

func (svc *GroupService) UpdateGroup(ctx Context, data repo.GroupUpdate) (repo.Group, error) {
	if err := svc.require(ctx, permissions.CollectionEdit); err != nil {
		return repo.Group{}, err
	}

	if data.Name == "" {
		return repo.Group{}, errors.New("group name cannot be empty")
	}

	if data.Currency == "" {
		return repo.Group{}, errors.New("currency cannot be empty")
	}

	if data.LabelBaseURL != nil {
		v := strings.TrimSpace(*data.LabelBaseURL)
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
				return repo.Group{}, validate.NewRequestError(errors.New("label base URL must be an absolute http(s) URL without query or fragment"), http.StatusBadRequest)
			}
		}
	}

	return svc.repos.Groups.GroupUpdate(ctx.Context, ctx.GID, data)
}

func (svc *GroupService) CreateGroup(ctx Context, name string) (repo.Group, error) {
	if name == "" {
		return repo.Group{}, errors.New("group name cannot be empty")
	}

	if ctx.UID == uuid.Nil {
		return repo.Group{}, errors.New("user ID cannot be empty when creating a group")
	}

	if err := svc.authz.RequireGlobal(ctx, permissions.CollectionsCreate); err != nil {
		return repo.Group{}, err
	}

	group, err := svc.repos.Groups.GroupCreate(ctx.Context, name, ctx.UID)
	if err != nil {
		return repo.Group{}, err
	}

	// Unlike registration, this path doesn't seed default locations/tags, so
	// nothing would lazily create the entity types — leaving the collection
	// unable to create items or locations until a type was added by hand.
	if err := ensureDefaultEntityTypes(ctx.Context, svc.repos, group.ID); err != nil {
		return repo.Group{}, err
	}

	return group, nil
}

func (svc *GroupService) DeleteGroup(ctx Context) error {
	if err := svc.require(ctx, permissions.CollectionDelete); err != nil {
		return err
	}

	created, err := svc.repos.Groups.GroupDelete(ctx.Context, ctx.GID)
	if err != nil {
		return err
	}

	return svc.seedCreatedGroups(ctx, created)
}

// seedCreatedGroups gives collections created for orphaned members the same
// default entity types a user-created collection gets.
func (svc *GroupService) seedCreatedGroups(ctx Context, groupIDs []uuid.UUID) error {
	for _, gid := range groupIDs {
		if err := ensureDefaultEntityTypes(ctx.Context, svc.repos, gid); err != nil {
			return err
		}
	}

	return nil
}

// NewInvitation creates an invitation link. roleID is the membership role
// given on acceptance (Nil = built-in User role); the inviter must hold every
// collection permission of that role.
func (svc *GroupService) NewInvitation(ctx Context, uses int, expiresAt time.Time, roleID uuid.UUID) (repo.GroupInvitation, string, error) {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return repo.GroupInvitation{}, "", err
	}
	if roleID == uuid.Nil {
		roleID = permissions.RoleIDUser
	}
	if err := svc.checkGrantable(ctx, roleID); err != nil {
		return repo.GroupInvitation{}, "", err
	}

	token := hasher.GenerateToken()

	invitation, err := svc.repos.Groups.InvitationCreate(ctx, ctx.GID, repo.GroupInvitationCreate{
		Token:     token.Hash,
		Uses:      uses,
		ExpiresAt: expiresAt,
		RoleID:    &roleID,
	})
	if err != nil {
		return repo.GroupInvitation{}, "", err
	}

	return invitation, token.Raw, nil
}

// checkGrantable verifies the actor may hand out roleID in the tenant collection.
func (svc *GroupService) checkGrantable(ctx Context, roleID uuid.UUID) error {
	ro, err := svc.repos.Roles.Get(ctx, roleID)
	if err != nil {
		if ent.IsNotFound(err) {
			return validate.NewRequestError(errors.New("role not found"), http.StatusBadRequest)
		}
		return err
	}
	held, err := svc.authz.CollectionPermissions(ctx, ctx.UID, ctx.GID)
	if err != nil {
		return err
	}
	return requireCanGrantRole(held, ro, permissions.ScopeCollection)
}

// Members lists the members of the tenant collection with their roles.
func (svc *GroupService) Members(ctx Context) ([]repo.CollectionMember, error) {
	if err := svc.require(ctx, permissions.CollectionView); err != nil {
		return nil, err
	}
	return svc.repos.Roles.Members(ctx, ctx.GID)
}

// AddMember adds an existing account to the tenant collection.
func (svc *GroupService) AddMember(ctx Context, userID, roleID uuid.UUID) error {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return err
	}
	if userID == uuid.Nil || roleID == uuid.Nil {
		return validate.NewRequestError(errors.New("userId and roleId are required"), http.StatusBadRequest)
	}
	if userID == ctx.UID {
		return validate.NewRequestError(errors.New("you cannot change your own membership"), http.StatusForbidden)
	}
	if err := svc.checkGrantable(ctx, roleID); err != nil {
		return err
	}
	if _, err := svc.repos.Users.GetOneID(ctx, userID); err != nil {
		return err
	}
	if isMember, err := svc.repos.Groups.IsMember(ctx, ctx.GID, userID); err != nil {
		return err
	} else if isMember {
		return validate.NewRequestError(errors.New("user is already a member of this collection"), http.StatusConflict)
	}
	return svc.repos.Roles.AddMember(ctx, ctx.GID, userID, roleID)
}

// SetMemberRole changes a member's role in the tenant collection.
func (svc *GroupService) SetMemberRole(ctx Context, userID, roleID uuid.UUID) error {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return err
	}
	if userID == ctx.UID {
		return validate.NewRequestError(errors.New("you cannot change your own role"), http.StatusForbidden)
	}
	if err := svc.checkGrantable(ctx, roleID); err != nil {
		return err
	}
	// The member's current role must be within the actor's reach as well,
	// otherwise a lesser manager could demote a stronger one.
	cur, err := svc.repos.Roles.MembershipRole(ctx, ctx.GID, userID)
	if err != nil {
		return err
	}
	held, err := svc.authz.CollectionPermissions(ctx, ctx.UID, ctx.GID)
	if err != nil {
		return err
	}
	if err := requireCanGrantRole(held, cur, permissions.ScopeCollection); err != nil {
		return err
	}
	if err := requireOtherCollectionManager(ctx, svc.repos, ctx.GID, userID, roleID); err != nil {
		return err
	}
	return svc.repos.Roles.SetMembershipRole(ctx, ctx.GID, userID, roleID)
}

func (svc *GroupService) RemoveMember(ctx Context, userID uuid.UUID) error {
	// Leaving a collection needs no permission beyond membership; removing
	// someone else needs collection.members.
	need := permissions.CollectionMembers
	if userID == ctx.UID {
		need = permissions.CollectionView
	}
	if err := svc.require(ctx, need); err != nil {
		return err
	}

	if userID == uuid.Nil {
		return errors.New("user ID cannot be empty")
	}

	cur, err := svc.repos.Roles.MembershipRole(ctx, ctx.GID, userID)
	if err != nil {
		return err
	}
	held, err := svc.authz.CollectionPermissions(ctx, ctx.UID, ctx.GID)
	if err != nil {
		return err
	}
	if userID != ctx.UID {
		if err := requireCanGrantRole(held, cur, permissions.ScopeCollection); err != nil {
			return err
		}
	}
	if err := requireOtherCollectionManager(ctx, svc.repos, ctx.GID, userID, uuid.Nil); err != nil {
		return err
	}

	// The repository reassigns the removed user's default group in the same
	// transaction, creating a personal collection if this was their only one
	// and they may create collections.
	created, err := svc.repos.Groups.RemoveMember(ctx.Context, ctx.GID, userID)
	if err != nil {
		return err
	}

	return svc.seedCreatedGroups(ctx, created)
}

// Grants lists the roles granted access to the tenant collection.
func (svc *GroupService) Grants(ctx Context) ([]repo.CollectionRoleGrant, error) {
	if err := svc.require(ctx, permissions.CollectionView); err != nil {
		return nil, err
	}
	return svc.repos.Roles.Grants(ctx, ctx.GID)
}

// AddGrant gives every holder of roleID the role's collection permissions in
// the tenant collection.
func (svc *GroupService) AddGrant(ctx Context, roleID uuid.UUID) (repo.CollectionRoleGrant, error) {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return repo.CollectionRoleGrant{}, err
	}
	if err := svc.checkGrantable(ctx, roleID); err != nil {
		return repo.CollectionRoleGrant{}, err
	}
	return svc.repos.Roles.AddGrant(ctx, ctx.GID, roleID)
}

// DeleteGrant revokes a role grant.
func (svc *GroupService) DeleteGrant(ctx Context, id uuid.UUID) error {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return err
	}
	g, err := svc.repos.Roles.GetGrant(ctx, ctx.GID, id)
	if err != nil {
		return err
	}
	if err := svc.checkGrantable(ctx, g.Role.ID); err != nil {
		return err
	}
	return svc.repos.Roles.DeleteGrant(ctx, ctx.GID, id)
}

func (svc *GroupService) DeleteInvitation(ctx Context, id uuid.UUID) error {
	if err := svc.require(ctx, permissions.CollectionMembers); err != nil {
		return err
	}

	return svc.repos.Groups.InvitationDelete(ctx.Context, ctx.GID, id)
}

func (svc *GroupService) AcceptInvitation(ctx Context, token string) (repo.Group, error) {
	hashedToken := hasher.HashToken(token)
	return svc.repos.Groups.InvitationAccept(ctx.Context, hashedToken, ctx.UID)
}
