package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"github.com/sysadminsmedia/homebox/backend/pkgs/mailer"
)

// Invitation links for accounts created by an administrator stay valid longer
// than self-service password resets.
const adminInviteTTL = 7 * 24 * time.Hour

var (
	ErrCannotModifySelf   = errors.New("you cannot change your own roles, disable or delete your own account here")
	ErrLastAdministrator  = errors.New("at least one active administrator must remain")
	ErrTargetOutranksYou  = errors.New("this user holds permissions you do not have")
	ErrRoleInUse          = errors.New("the role is still used by collection memberships; assign another role first")
	ErrEmailAlreadyExists = errors.New("an account with this email already exists")
)

// AdminService implements the administration area: users and roles.
type AdminService struct {
	repos  *repo.AllRepos
	authz  *AuthzService
	mailer *mailer.Mailer
}

type (
	// AdminMembership assigns a collection role to a user.
	AdminMembership struct {
		CollectionID uuid.UUID `json:"collectionId" validate:"required"`
		RoleID       uuid.UUID `json:"roleId"       validate:"required"`
	}

	// AdminUserInvite creates an account. Without a password the user sets
	// one through the returned invitation link.
	AdminUserInvite struct {
		Name        string            `json:"name"        validate:"required,min=1,max=255"`
		Email       string            `json:"email"       validate:"required,email,max=255"`
		Password    string            `json:"password"    validate:"omitempty,min=6,max=255"`
		RoleIDs     []uuid.UUID       `json:"roleIds"`
		Collections []AdminMembership `json:"collections"`
		SendEmail   bool              `json:"sendEmail"`
	}

	// AdminUserInviteOut is the created account and, when no password was
	// given, the one-time link to set one.
	AdminUserInviteOut struct {
		User      repo.AdminUserOut `json:"user"`
		InviteURL string            `json:"inviteUrl,omitempty"`
		EmailSent bool              `json:"emailSent"`
		ExpiresAt *time.Time        `json:"expiresAt,omitempty"`
	}

	// AdminUserUpdate changes an account. Nil fields stay unchanged.
	AdminUserUpdate struct {
		Name        *string            `json:"name,omitempty"        validate:"omitempty,min=1,max=255"`
		Email       *string            `json:"email,omitempty"       validate:"omitempty,email,max=255"`
		Disabled    *bool              `json:"disabled,omitempty"`
		RoleIDs     *[]uuid.UUID       `json:"roleIds,omitempty"`
		Collections *[]AdminMembership `json:"collections,omitempty"`
	}
)

// isAdministrator reports whether s is an administrator's permission set.
func isAdministrator(s permissions.Set) bool {
	return s.Has(permissions.UsersManage, permissions.RolesManage)
}

// ListUsers returns all accounts.
func (svc *AdminService) ListUsers(ctx Context) ([]repo.AdminUserOut, error) {
	if err := svc.authz.RequireGlobal(ctx, permissions.UsersView); err != nil {
		return nil, err
	}
	return svc.repos.Users.GetAllAdmin(ctx)
}

// GetUser returns one account.
func (svc *AdminService) GetUser(ctx Context, id uuid.UUID) (repo.AdminUserOut, error) {
	if err := svc.authz.RequireGlobal(ctx, permissions.UsersView); err != nil {
		return repo.AdminUserOut{}, err
	}
	return svc.repos.Users.GetOneAdmin(ctx, id)
}

// actorGlobal loads the acting user's global permissions and requires p.
func (svc *AdminService) actorGlobal(ctx Context, ps ...permissions.Permission) (permissions.Set, error) {
	if err := svc.authz.RequireGlobal(ctx, ps...); err != nil {
		return nil, err
	}
	return svc.authz.GlobalPermissions(ctx, ctx.UID)
}

// checkRoleAssignment verifies the actor may assign each global role.
func (svc *AdminService) checkRoleAssignment(ctx context.Context, actor permissions.Set, roleIDs []uuid.UUID) error {
	for _, id := range roleIDs {
		ro, err := svc.repos.Roles.Get(ctx, id)
		if err != nil {
			if ent.IsNotFound(err) {
				return validate.NewRequestError(fmt.Errorf("role %s not found", id), http.StatusBadRequest)
			}
			return err
		}
		if err := requireCanGrantRole(actor, ro, ""); err != nil {
			return err
		}
	}
	return nil
}

// checkMemberships verifies the actor may manage each collection and grant
// the role there.
func (svc *AdminService) checkMemberships(ctx Context, ms []AdminMembership) error {
	for _, m := range ms {
		held, err := svc.authz.CollectionPermissions(ctx, ctx.UID, m.CollectionID)
		if err != nil {
			return err
		}
		if !held.Has(permissions.CollectionMembers) {
			return validate.NewRequestError(fmt.Errorf("%w: you cannot manage the members of collection %s", ErrForbidden, m.CollectionID), http.StatusForbidden)
		}
		ro, err := svc.repos.Roles.Get(ctx, m.RoleID)
		if err != nil {
			if ent.IsNotFound(err) {
				return validate.NewRequestError(fmt.Errorf("role %s not found", m.RoleID), http.StatusBadRequest)
			}
			return err
		}
		if err := requireCanGrantRole(held, ro, permissions.ScopeCollection); err != nil {
			return err
		}
	}
	return nil
}

// InviteUser creates an account with roles and collection memberships.
func (svc *AdminService) InviteUser(ctx Context, in AdminUserInvite, baseURL string) (AdminUserInviteOut, error) {
	actor, err := svc.actorGlobal(ctx, permissions.UsersManage)
	if err != nil {
		return AdminUserInviteOut{}, err
	}
	if len(in.RoleIDs) == 0 {
		in.RoleIDs = []uuid.UUID{permissions.RoleIDUser}
	}
	if err := svc.checkRoleAssignment(ctx, actor, in.RoleIDs); err != nil {
		return AdminUserInviteOut{}, err
	}
	if err := svc.checkMemberships(ctx, in.Collections); err != nil {
		return AdminUserInviteOut{}, err
	}
	if _, err := svc.repos.Users.GetOneEmailNoEdges(ctx, in.Email); err == nil {
		return AdminUserInviteOut{}, validate.NewRequestError(ErrEmailAlreadyExists, http.StatusConflict)
	}

	create := repo.UserCreate{
		Name:    strings.TrimSpace(in.Name),
		Email:   in.Email,
		RoleIDs: in.RoleIDs,
	}
	if in.Password != "" {
		hashed, err := hasher.HashPasswordCtx(ctx, in.Password)
		if err != nil {
			return AdminUserInviteOut{}, err
		}
		create.Password = &hashed
	}
	if len(in.Collections) > 0 {
		create.DefaultGroupID = in.Collections[0].CollectionID
		create.MembershipRoleID = in.Collections[0].RoleID
	}
	usr, err := svc.repos.Users.Create(ctx, create)
	if err != nil {
		if ent.IsConstraintError(err) {
			return AdminUserInviteOut{}, validate.NewRequestError(ErrEmailAlreadyExists, http.StatusConflict)
		}
		return AdminUserInviteOut{}, err
	}
	if len(in.Collections) > 0 {
		// Keep the legacy owner flag consistent for the first membership.
		if err := svc.repos.Roles.SetMembershipRole(ctx, in.Collections[0].CollectionID, usr.ID, in.Collections[0].RoleID); err != nil {
			return AdminUserInviteOut{}, err
		}
		for _, m := range in.Collections[1:] {
			if err := svc.repos.Roles.AddMember(ctx, m.CollectionID, usr.ID, m.RoleID); err != nil {
				return AdminUserInviteOut{}, err
			}
		}
	}

	out := AdminUserInviteOut{}
	if in.Password == "" {
		tok := hasher.GenerateTokenCtx(ctx)
		expires := time.Now().Add(adminInviteTTL)
		if _, err := svc.repos.PasswordResetTokens.Create(ctx, usr.ID, tok.Hash, expires); err != nil {
			return AdminUserInviteOut{}, err
		}
		out.InviteURL = buildResetLink(baseURL, tok.Raw)
		out.ExpiresAt = &expires
		if in.SendEmail && svc.mailer != nil && svc.mailer.Ready() {
			if err := svc.sendInviteEmail(usr, out.InviteURL); err != nil {
				log.Err(err).Str("user.id", usr.ID.String()).Msg("failed to send invitation email")
			} else {
				out.EmailSent = true
			}
		}
	}
	out.User, err = svc.repos.Users.GetOneAdmin(ctx, usr.ID)
	return out, err
}

func (svc *AdminService) sendInviteEmail(usr repo.UserOut, link string) error {
	body := fmt.Sprintf(
		"<p>Hello %s,</p><p>an account has been created for you on Homebox. Set your password here (valid for 7 days):</p><p><a href=\"%s\">%s</a></p>",
		htmlEscape(usr.Name), htmlEscape(link), htmlEscape(link),
	)
	msg := mailer.NewMessageBuilder().
		SetTo(usr.Name, usr.Email).
		SetFrom("Homebox", svc.mailer.From).
		SetSubject("You have been invited to Homebox").
		SetBody(body).
		Build()
	return svc.mailer.Send(msg)
}

// guardTarget applies the rules every modification of another account obeys.
func (svc *AdminService) guardTarget(ctx Context, actor permissions.Set, target uuid.UUID) (permissions.Set, error) {
	if target == ctx.UID {
		return nil, validate.NewRequestError(ErrCannotModifySelf, http.StatusForbidden)
	}
	targetPerms, err := svc.repos.Roles.GlobalPermissions(ctx, target)
	if err != nil {
		return nil, err
	}
	if !actor.Contains(targetPerms) {
		return nil, validate.NewRequestError(ErrTargetOutranksYou, http.StatusForbidden)
	}
	return targetPerms, nil
}

// requireAnotherAdministrator fails if removing target's administrator
// status would leave no active administrator.
func (svc *AdminService) requireAnotherAdministrator(ctx context.Context, target uuid.UUID) error {
	return requireAnotherAdministrator(ctx, svc.repos, target)
}

func requireAnotherAdministrator(ctx context.Context, repos *repo.AllRepos, target uuid.UUID) error {
	managers, err := repos.Roles.UsersWithPermission(ctx, permissions.UsersManage)
	if err != nil {
		return err
	}
	for _, uid := range managers {
		if uid == target {
			continue
		}
		s, err := repos.Roles.GlobalPermissions(ctx, uid)
		if err != nil {
			return err
		}
		if isAdministrator(s) {
			return nil
		}
	}
	return validate.NewRequestError(ErrLastAdministrator, http.StatusConflict)
}

// UpdateUser changes an account.
func (svc *AdminService) UpdateUser(ctx Context, id uuid.UUID, in AdminUserUpdate) (repo.AdminUserOut, error) {
	actor, err := svc.actorGlobal(ctx, permissions.UsersManage)
	if err != nil {
		return repo.AdminUserOut{}, err
	}
	current, err := svc.repos.Users.GetOneAdmin(ctx, id)
	if err != nil {
		return repo.AdminUserOut{}, err
	}

	touchesAccess := in.Disabled != nil || in.RoleIDs != nil || in.Collections != nil
	var targetPerms permissions.Set
	if id == ctx.UID {
		// Administrators may fix their own name and email here, nothing else.
		if touchesAccess {
			return repo.AdminUserOut{}, validate.NewRequestError(ErrCannotModifySelf, http.StatusForbidden)
		}
	} else if targetPerms, err = svc.guardTarget(ctx, actor, id); err != nil {
		return repo.AdminUserOut{}, err
	}

	if in.RoleIDs != nil {
		if err := svc.checkRoleAssignment(ctx, actor, *in.RoleIDs); err != nil {
			return repo.AdminUserOut{}, err
		}
		if isAdministrator(targetPerms) {
			newPerms := permissions.Set{}
			for _, rid := range *in.RoleIDs {
				ro, err := svc.repos.Roles.Get(ctx, rid)
				if err != nil {
					return repo.AdminUserOut{}, err
				}
				newPerms.Add(permissions.FromStrings(ro.Permissions))
			}
			if !isAdministrator(newPerms) {
				if err := svc.requireAnotherAdministrator(ctx, id); err != nil {
					return repo.AdminUserOut{}, err
				}
			}
		}
	}
	if in.Disabled != nil && *in.Disabled && isAdministrator(targetPerms) {
		if err := svc.requireAnotherAdministrator(ctx, id); err != nil {
			return repo.AdminUserOut{}, err
		}
	}

	var addMembers, changeMembers []AdminMembership
	var removeMembers []uuid.UUID
	if in.Collections != nil {
		existing := map[uuid.UUID]uuid.UUID{}
		for _, c := range current.Collections {
			rid := uuid.Nil
			if c.Role != nil {
				rid = c.Role.ID
			}
			existing[c.ID] = rid
		}
		wanted := map[uuid.UUID]struct{}{}
		for _, m := range *in.Collections {
			wanted[m.CollectionID] = struct{}{}
			if rid, ok := existing[m.CollectionID]; !ok {
				addMembers = append(addMembers, m)
			} else if rid != m.RoleID {
				changeMembers = append(changeMembers, m)
			}
		}
		for gid := range existing {
			if _, ok := wanted[gid]; !ok {
				removeMembers = append(removeMembers, gid)
			}
		}
		if err := svc.checkMemberships(ctx, append(append([]AdminMembership{}, addMembers...), changeMembers...)); err != nil {
			return repo.AdminUserOut{}, err
		}
		for _, gid := range removeMembers {
			held, err := svc.authz.CollectionPermissions(ctx, ctx.UID, gid)
			if err != nil {
				return repo.AdminUserOut{}, err
			}
			if !held.Has(permissions.CollectionMembers) {
				return repo.AdminUserOut{}, Forbidden(permissions.CollectionMembers)
			}
		}
		for _, m := range changeMembers {
			if err := svc.requireOtherCollectionManager(ctx, m.CollectionID, id, m.RoleID); err != nil {
				return repo.AdminUserOut{}, err
			}
		}
		for _, gid := range removeMembers {
			if err := svc.requireOtherCollectionManager(ctx, gid, id, uuid.Nil); err != nil {
				return repo.AdminUserOut{}, err
			}
		}
	}

	// Apply.
	if in.Name != nil || in.Email != nil {
		upd := repo.UserUpdate{Name: current.Name, Email: current.Email}
		if in.Name != nil {
			upd.Name = strings.TrimSpace(*in.Name)
		}
		if in.Email != nil {
			upd.Email = *in.Email
		}
		if err := svc.repos.Users.Update(ctx, id, upd); err != nil {
			if ent.IsConstraintError(err) {
				return repo.AdminUserOut{}, validate.NewRequestError(ErrEmailAlreadyExists, http.StatusConflict)
			}
			return repo.AdminUserOut{}, err
		}
	}
	if in.RoleIDs != nil {
		if err := svc.repos.Roles.SetUserRoles(ctx, id, *in.RoleIDs); err != nil {
			return repo.AdminUserOut{}, err
		}
	}
	for _, m := range addMembers {
		if err := svc.repos.Roles.AddMember(ctx, m.CollectionID, id, m.RoleID); err != nil {
			return repo.AdminUserOut{}, err
		}
	}
	for _, m := range changeMembers {
		if err := svc.repos.Roles.SetMembershipRole(ctx, m.CollectionID, id, m.RoleID); err != nil {
			return repo.AdminUserOut{}, err
		}
	}
	for _, gid := range removeMembers {
		if _, err := svc.repos.Groups.RemoveMember(ctx, gid, id); err != nil {
			return repo.AdminUserOut{}, err
		}
	}
	if in.Disabled != nil {
		if err := svc.repos.Users.SetDisabled(ctx, id, *in.Disabled); err != nil {
			return repo.AdminUserOut{}, err
		}
	}
	return svc.repos.Users.GetOneAdmin(ctx, id)
}

// requireOtherCollectionManager keeps at least one member able to manage the
// collection when user's membership changes to newRole (Nil = removed).
func (svc *AdminService) requireOtherCollectionManager(ctx context.Context, gid, uid, newRole uuid.UUID) error {
	return requireOtherCollectionManager(ctx, svc.repos, gid, uid, newRole)
}

func requireOtherCollectionManager(ctx context.Context, repos *repo.AllRepos, gid, uid, newRole uuid.UUID) error {
	if newRole != uuid.Nil {
		ro, err := repos.Roles.Get(ctx, newRole)
		if err != nil {
			return err
		}
		if permissions.FromStrings(ro.Permissions).Has(permissions.CollectionMembers) {
			return nil
		}
	}
	cur, err := repos.Roles.MembershipRole(ctx, gid, uid)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil
		}
		return err
	}
	if !permissions.FromStrings(cur.Permissions).Has(permissions.CollectionMembers) {
		return nil
	}
	others, err := repos.Roles.MemberCountWithPermission(ctx, gid, permissions.CollectionMembers, uid)
	if err != nil {
		return err
	}
	if others == 0 {
		return validate.NewRequestError(errors.New("a collection needs at least one active member who can manage its members"), http.StatusConflict)
	}
	return nil
}

// DeleteUser removes an account and everything it owns. Collections the user
// was the only member of are deleted with the account's memberships left
// intact for other members.
func (svc *AdminService) DeleteUser(ctx Context, id uuid.UUID) error {
	actor, err := svc.actorGlobal(ctx, permissions.UsersManage)
	if err != nil {
		return err
	}
	targetPerms, err := svc.guardTarget(ctx, actor, id)
	if err != nil {
		return err
	}
	if isAdministrator(targetPerms) {
		if err := svc.requireAnotherAdministrator(ctx, id); err != nil {
			return err
		}
	}
	usr, err := svc.repos.Users.GetOneID(ctx, id)
	if err != nil {
		return err
	}
	for _, gid := range usr.GroupIDs {
		if err := requireOtherCollectionManager(ctx, svc.repos, gid, id, uuid.Nil); err != nil {
			members, merr := svc.repos.Roles.Members(ctx, gid)
			if merr != nil {
				return merr
			}
			// The only member: the collection goes with the account.
			if len(members) <= 1 {
				if _, derr := svc.repos.Groups.GroupDelete(ctx, gid); derr != nil {
					return derr
				}
				continue
			}
			return err
		}
	}
	return svc.repos.Users.Delete(ctx, id)
}

// ---------------------------------------------------------------------------
// Roles

// Permissions returns the catalogue.
func (svc *AdminService) Permissions() []permissions.Definition {
	return permissions.Catalogue
}

// ListRoles returns every role. Anyone who may assign roles somewhere (user
// administrators and collection managers) may read them.
func (svc *AdminService) ListRoles(ctx Context) ([]repo.RoleOut, error) {
	return svc.repos.Roles.GetAll(ctx)
}

func (svc *AdminService) checkRolePermissions(actor permissions.Set, perms []string) error {
	valid, unknown := permissions.Normalize(perms)
	if len(unknown) > 0 {
		return validate.NewRequestError(fmt.Errorf("unknown permissions: %s", strings.Join(unknown, ", ")), http.StatusBadRequest)
	}
	if missing := actor.Missing(permissions.FromStrings(valid)); len(missing) > 0 {
		return validate.NewRequestError(
			fmt.Errorf("%w: you cannot grant permissions you do not hold yourself (%s)", ErrForbidden, strings.Join(missing, ", ")),
			http.StatusForbidden,
		)
	}
	return nil
}

func (svc *AdminService) CreateRole(ctx Context, in repo.RoleCreate) (repo.RoleOut, error) {
	actor, err := svc.actorGlobal(ctx, permissions.RolesManage)
	if err != nil {
		return repo.RoleOut{}, err
	}
	if err := svc.checkRolePermissions(actor, in.Permissions); err != nil {
		return repo.RoleOut{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	out, err := svc.repos.Roles.Create(ctx, in)
	if ent.IsConstraintError(err) {
		return out, validate.NewRequestError(errors.New("a role with this name already exists"), http.StatusConflict)
	}
	return out, err
}

func (svc *AdminService) UpdateRole(ctx Context, id uuid.UUID, in repo.RoleUpdate) (repo.RoleOut, error) {
	actor, err := svc.actorGlobal(ctx, permissions.RolesManage)
	if err != nil {
		return repo.RoleOut{}, err
	}
	existing, err := svc.repos.Roles.Get(ctx, id)
	if err != nil {
		return repo.RoleOut{}, err
	}
	// Both the old and the new permission set must be within the actor's
	// reach: nobody may weaken or strengthen a role above their own level.
	if err := svc.checkRolePermissions(actor, existing.Permissions); err != nil {
		return repo.RoleOut{}, err
	}
	if err := svc.checkRolePermissions(actor, in.Permissions); err != nil {
		return repo.RoleOut{}, err
	}
	// Removing administrator permissions from a role must leave another
	// active administrator.
	if isAdministrator(permissions.FromStrings(existing.Permissions)) &&
		!isAdministrator(permissions.FromStrings(in.Permissions)) &&
		existing.Key != permissions.RoleKeyAdmin {
		if err := svc.requireAnotherAdministratorExcludingRole(ctx, id); err != nil {
			return repo.RoleOut{}, err
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	out, err := svc.repos.Roles.Update(ctx, id, in)
	if ent.IsConstraintError(err) {
		return out, validate.NewRequestError(errors.New("a role with this name already exists"), http.StatusConflict)
	}
	return out, err
}

// requireAnotherAdministratorExcludingRole checks that some active user is an
// administrator without counting roleID.
func (svc *AdminService) requireAnotherAdministratorExcludingRole(ctx context.Context, roleID uuid.UUID) error {
	users, err := svc.repos.Users.GetAllAdmin(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.Disabled {
			continue
		}
		s := permissions.Set{}
		for _, r := range u.Roles {
			if r.ID == roleID {
				continue
			}
			ro, err := svc.repos.Roles.Get(ctx, r.ID)
			if err != nil {
				return err
			}
			s.Add(permissions.FromStrings(ro.Permissions))
		}
		if isAdministrator(s) {
			return nil
		}
	}
	return validate.NewRequestError(ErrLastAdministrator, http.StatusConflict)
}

func (svc *AdminService) DeleteRole(ctx Context, id uuid.UUID) error {
	actor, err := svc.actorGlobal(ctx, permissions.RolesManage)
	if err != nil {
		return err
	}
	existing, err := svc.repos.Roles.Get(ctx, id)
	if err != nil {
		return err
	}
	if existing.IsSystem {
		return validate.NewRequestError(repo.ErrSystemRole, http.StatusBadRequest)
	}
	if err := svc.checkRolePermissions(actor, existing.Permissions); err != nil {
		return err
	}
	n, err := svc.repos.Roles.MembershipCount(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return validate.NewRequestError(ErrRoleInUse, http.StatusConflict)
	}
	if isAdministrator(permissions.FromStrings(existing.Permissions)) {
		if err := svc.requireAnotherAdministratorExcludingRole(ctx, id); err != nil {
			return err
		}
	}
	return svc.repos.Roles.Delete(ctx, id)
}
