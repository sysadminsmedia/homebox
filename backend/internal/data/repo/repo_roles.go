package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/groupinvitationtoken"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/grouprolegrant"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/role"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

// ErrSystemRole is returned when an operation is not allowed on a built-in role.
var ErrSystemRole = errors.New("built-in roles cannot be deleted and the administrator's permissions are fixed")

// RoleRepository stores roles, global role assignments, membership roles and
// collection role grants, and resolves effective permissions from them.
type RoleRepository struct {
	db *ent.Client
}

func NewRoleRepository(db *ent.Client) *RoleRepository {
	return &RoleRepository{db: db}
}

type (
	RoleOut struct {
		ID          uuid.UUID `json:"id"`
		Key         string    `json:"key,omitempty"`
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Permissions []string  `json:"permissions"`
		IsSystem    bool      `json:"isSystem"`
		UserCount   int       `json:"userCount"`
		CreatedAt   time.Time `json:"createdAt"`
		UpdatedAt   time.Time `json:"updatedAt"`
	}

	RoleSummary struct {
		ID   uuid.UUID `json:"id"`
		Key  string    `json:"key,omitempty"`
		Name string    `json:"name"`
	}

	RoleCreate struct {
		Name        string   `json:"name"        validate:"required,min=1,max=100"`
		Description string   `json:"description" validate:"max=1000"`
		Permissions []string `json:"permissions"`
	}

	RoleUpdate = RoleCreate

	CollectionRoleGrant struct {
		ID        uuid.UUID   `json:"id"`
		Role      RoleSummary `json:"role"`
		CreatedAt time.Time   `json:"createdAt"`
	}

	// CollectionMember is a member of a collection with the role that applies.
	CollectionMember struct {
		ID       uuid.UUID    `json:"id"`
		Name     string       `json:"name"`
		Email    string       `json:"email"`
		Disabled bool         `json:"disabled"`
		Role     *RoleSummary `json:"role,omitempty"`
		IsOwner  bool         `json:"isOwner"`
	}
)

func mapRoleOut(r *ent.Role) RoleOut {
	out := RoleOut{
		ID:          r.ID,
		Name:        r.Name,
		Description: r.Description,
		Permissions: r.Permissions,
		IsSystem:    r.IsSystem,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
	if r.Key != nil {
		out.Key = *r.Key
	}
	if out.Permissions == nil {
		out.Permissions = []string{}
	}
	return out
}

func mapRoleSummary(r *ent.Role) RoleSummary {
	s := RoleSummary{ID: r.ID, Name: r.Name}
	if r.Key != nil {
		s.Key = *r.Key
	}
	return s
}

// EnsureSystemRoles creates missing built-in roles and keeps the
// Administrator's permission list complete. Safe to run on every start.
func (r *RoleRepository) EnsureSystemRoles(ctx context.Context) error {
	for _, sr := range permissions.SystemRoles {
		perms := permissions.NewSet(sr.Permissions...).Strings()
		existing, err := r.db.Role.Get(ctx, sr.ID)
		switch {
		case ent.IsNotFound(err):
			name := sr.Name
			if taken, _ := r.db.Role.Query().Where(role.Name(name)).Exist(ctx); taken {
				name = fmt.Sprintf("%s (built-in)", sr.Name)
			}
			if err := r.db.Role.Create().
				SetID(sr.ID).
				SetKey(sr.Key).
				SetName(name).
				SetDescription(sr.Description).
				SetPermissions(perms).
				SetIsSystem(true).
				Exec(ctx); err != nil && !ent.IsConstraintError(err) {
				return err
			}
		case err != nil:
			return err
		case sr.Key == permissions.RoleKeyAdmin && !permissions.FromStrings(existing.Permissions).Contains(permissions.NewSet(sr.Permissions...)):
			if err := r.db.Role.UpdateOneID(sr.ID).SetPermissions(perms).Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetAll returns every role with the number of users holding it globally.
func (r *RoleRepository) GetAll(ctx context.Context) ([]RoleOut, error) {
	roles, err := r.db.Role.Query().
		WithUsers(func(q *ent.UserQuery) { q.Select(user.FieldID) }).
		Order(ent.Desc(role.FieldIsSystem), ent.Asc(role.FieldName)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RoleOut, len(roles))
	for i, ro := range roles {
		out[i] = mapRoleOut(ro)
		out[i].UserCount = len(ro.Edges.Users)
	}
	return out, nil
}

func (r *RoleRepository) Get(ctx context.Context, id uuid.UUID) (RoleOut, error) {
	ro, err := r.db.Role.Get(ctx, id)
	if err != nil {
		return RoleOut{}, err
	}
	return mapRoleOut(ro), nil
}

// GetByKey returns a built-in role by key.
func (r *RoleRepository) GetByKey(ctx context.Context, key string) (RoleOut, error) {
	ro, err := r.db.Role.Query().Where(role.Key(key)).Only(ctx)
	if err != nil {
		return RoleOut{}, err
	}
	return mapRoleOut(ro), nil
}

func (r *RoleRepository) Create(ctx context.Context, data RoleCreate) (RoleOut, error) {
	perms, unknown := permissions.Normalize(data.Permissions)
	if len(unknown) > 0 {
		return RoleOut{}, fmt.Errorf("unknown permissions: %v", unknown)
	}
	ro, err := r.db.Role.Create().
		SetName(data.Name).
		SetDescription(data.Description).
		SetPermissions(perms).
		Save(ctx)
	if err != nil {
		return RoleOut{}, err
	}
	return mapRoleOut(ro), nil
}

// Update changes a role. Built-in roles can be renamed and, except for the
// Administrator, given other permissions.
func (r *RoleRepository) Update(ctx context.Context, id uuid.UUID, data RoleUpdate) (RoleOut, error) {
	existing, err := r.db.Role.Get(ctx, id)
	if err != nil {
		return RoleOut{}, err
	}
	perms, unknown := permissions.Normalize(data.Permissions)
	if len(unknown) > 0 {
		return RoleOut{}, fmt.Errorf("unknown permissions: %v", unknown)
	}
	if existing.Key != nil && *existing.Key == permissions.RoleKeyAdmin {
		perms = permissions.NewSet(permissions.All()...).Strings()
	}
	ro, err := r.db.Role.UpdateOneID(id).
		SetName(data.Name).
		SetDescription(data.Description).
		SetPermissions(perms).
		Save(ctx)
	if err != nil {
		return RoleOut{}, err
	}
	return mapRoleOut(ro), nil
}

// Delete removes a custom role. Memberships and invitations that used it fall
// back to having no role (no permissions) — callers decide whether that is
// acceptable before deleting.
func (r *RoleRepository) Delete(ctx context.Context, id uuid.UUID) error {
	existing, err := r.db.Role.Get(ctx, id)
	if err != nil {
		return err
	}
	if existing.IsSystem {
		return ErrSystemRole
	}
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	if _, err := tx.UserGroup.Update().Where(usergroup.RoleID(id)).ClearRoleID().Save(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.GroupInvitationToken.Update().Where(groupinvitationtoken.RoleID(id)).ClearRoleID().Save(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.GroupRoleGrant.Delete().Where(grouprolegrant.RoleID(id)).Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Role.DeleteOneID(id).Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// MembershipCount returns how many collection memberships use the role.
func (r *RoleRepository) MembershipCount(ctx context.Context, id uuid.UUID) (int, error) {
	return r.db.UserGroup.Query().Where(usergroup.RoleID(id)).Count(ctx)
}

// UserRoles returns the global roles of a user.
func (r *RoleRepository) UserRoles(ctx context.Context, uid uuid.UUID) ([]RoleOut, error) {
	roles, err := r.db.Role.Query().
		Where(role.HasUsersWith(user.ID(uid))).
		Order(ent.Asc(role.FieldName)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RoleOut, len(roles))
	for i, ro := range roles {
		out[i] = mapRoleOut(ro)
	}
	return out, nil
}

// SetUserRoles replaces the global roles of a user.
func (r *RoleRepository) SetUserRoles(ctx context.Context, uid uuid.UUID, roleIDs []uuid.UUID) error {
	ids := dedupNonNil(roleIDs)
	if n, err := r.db.Role.Query().Where(role.IDIn(ids...)).Count(ctx); err != nil {
		return err
	} else if n != len(ids) {
		return &ent.NotFoundError{}
	}
	return r.db.User.UpdateOneID(uid).ClearRoles().AddRoleIDs(ids...).Exec(ctx)
}

// UsersWithPermission returns the IDs of enabled users holding p globally.
func (r *RoleRepository) UsersWithPermission(ctx context.Context, p permissions.Permission) ([]uuid.UUID, error) {
	roles, err := r.db.Role.Query().
		WithUsers(func(q *ent.UserQuery) { q.Where(user.Disabled(false)).Select(user.FieldID) }).
		All(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[uuid.UUID]struct{}{}
	var out []uuid.UUID
	for _, ro := range roles {
		if !permissions.FromStrings(ro.Permissions).Has(p) {
			continue
		}
		for _, u := range ro.Edges.Users {
			if _, ok := seen[u.ID]; !ok {
				seen[u.ID] = struct{}{}
				out = append(out, u.ID)
			}
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Permission resolution

// GlobalPermissions returns the union of all permissions of the user's
// global roles (both scopes). Disabled users have none.
func (r *RoleRepository) GlobalPermissions(ctx context.Context, uid uuid.UUID) (permissions.Set, error) {
	roles, err := r.db.Role.Query().
		Where(role.HasUsersWith(user.ID(uid), user.Disabled(false))).
		All(ctx)
	if err != nil {
		return nil, err
	}
	set := permissions.Set{}
	for _, ro := range roles {
		set.Add(permissions.FromStrings(ro.Permissions))
	}
	return set, nil
}

// legacyMembershipRole maps a membership without role_id onto a built-in role.
func legacyMembershipRole(ug *ent.UserGroup) uuid.UUID {
	if ug.RoleID != nil {
		return *ug.RoleID
	}
	if ug.Role == usergroup.RoleOwner {
		return permissions.RoleIDManager
	}
	return permissions.RoleIDUser
}

// CollectionPermissionsAll resolves the collection permissions of a user in
// every collection they can reach. gids, when given, restricts the result.
// Collections where the user holds no permission are omitted.
func (r *RoleRepository) CollectionPermissionsAll(ctx context.Context, uid uuid.UUID, gids ...uuid.UUID) (map[uuid.UUID]permissions.Set, error) {
	u, err := r.db.User.Query().
		Where(user.ID(uid)).
		WithRoles().
		Only(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]permissions.Set{}
	if u.Disabled {
		return out, nil
	}

	global := permissions.Set{}
	userRoleIDs := make([]uuid.UUID, 0, len(u.Edges.Roles))
	for _, ro := range u.Edges.Roles {
		global.Add(permissions.FromStrings(ro.Permissions))
		userRoleIDs = append(userRoleIDs, ro.ID)
	}

	add := func(gid uuid.UUID, s permissions.Set) {
		cur, ok := out[gid]
		if !ok {
			cur = permissions.Set{}
			out[gid] = cur
		}
		cur.Add(s.Filter(permissions.ScopeCollection))
	}

	if global.Has(permissions.CollectionsManageAll) {
		q := r.db.Group.Query()
		if len(gids) > 0 {
			q = q.Where(group.IDIn(gids...))
		}
		all, err := q.IDs(ctx)
		if err != nil {
			return nil, err
		}
		full := permissions.NewSet(permissions.AllCollection()...)
		for _, gid := range all {
			add(gid, full)
		}
		return out, nil
	}

	// Membership roles.
	mq := r.db.UserGroup.Query().Where(usergroup.UserID(uid))
	if len(gids) > 0 {
		mq = mq.Where(usergroup.GroupIDIn(gids...))
	}
	memberships, err := mq.All(ctx)
	if err != nil {
		return nil, err
	}
	roleCache := map[uuid.UUID]permissions.Set{}
	rolePerms := func(id uuid.UUID) (permissions.Set, error) {
		if s, ok := roleCache[id]; ok {
			return s, nil
		}
		ro, err := r.db.Role.Get(ctx, id)
		if ent.IsNotFound(err) {
			roleCache[id] = permissions.Set{}
			return roleCache[id], nil
		}
		if err != nil {
			return nil, err
		}
		roleCache[id] = permissions.FromStrings(ro.Permissions)
		return roleCache[id], nil
	}
	for _, ug := range memberships {
		s, err := rolePerms(legacyMembershipRole(ug))
		if err != nil {
			return nil, err
		}
		add(ug.GroupID, s)
	}

	// Role grants.
	if len(userRoleIDs) > 0 {
		gq := r.db.GroupRoleGrant.Query().
			Where(grouprolegrant.RoleIDIn(userRoleIDs...)).
			WithRole()
		if len(gids) > 0 {
			gq = gq.Where(grouprolegrant.GroupIDIn(gids...))
		}
		grants, err := gq.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range grants {
			if g.Edges.Role != nil {
				add(g.GroupID, permissions.FromStrings(g.Edges.Role.Permissions))
			}
		}
	}

	for gid, s := range out {
		if len(s) == 0 {
			delete(out, gid)
		}
	}
	return out, nil
}

// CollectionPermissions resolves the user's permissions in one collection.
func (r *RoleRepository) CollectionPermissions(ctx context.Context, uid, gid uuid.UUID) (permissions.Set, error) {
	all, err := r.CollectionPermissionsAll(ctx, uid, gid)
	if err != nil {
		return nil, err
	}
	if s, ok := all[gid]; ok {
		return s, nil
	}
	return permissions.Set{}, nil
}

// ---------------------------------------------------------------------------
// Membership roles

// legacyRoleFor keeps user_groups.role in sync: members who can manage the
// collection are "owner" for code and clients that still read the flag.
func (r *RoleRepository) legacyRoleFor(ctx context.Context, roleID uuid.UUID) (usergroup.Role, error) {
	ro, err := r.db.Role.Get(ctx, roleID)
	if err != nil {
		return usergroup.RoleUser, err
	}
	if permissions.CanManageCollection(permissions.FromStrings(ro.Permissions)) {
		return usergroup.RoleOwner, nil
	}
	return usergroup.RoleUser, nil
}

// MembershipRole returns the role a member holds in a collection.
func (r *RoleRepository) MembershipRole(ctx context.Context, gid, uid uuid.UUID) (RoleOut, error) {
	ug, err := r.db.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(uid)).Only(ctx)
	if err != nil {
		return RoleOut{}, err
	}
	return r.Get(ctx, legacyMembershipRole(ug))
}

// SetMembershipRole changes the role of an existing member.
func (r *RoleRepository) SetMembershipRole(ctx context.Context, gid, uid, roleID uuid.UUID) error {
	legacy, err := r.legacyRoleFor(ctx, roleID)
	if err != nil {
		return err
	}
	n, err := r.db.UserGroup.Update().
		Where(usergroup.GroupID(gid), usergroup.UserID(uid)).
		SetRoleID(roleID).
		SetRole(legacy).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// AddMember adds a user to a collection with a role. A user without a
// default collection gets this one.
func (r *RoleRepository) AddMember(ctx context.Context, gid, uid, roleID uuid.UUID) error {
	legacy, err := r.legacyRoleFor(ctx, roleID)
	if err != nil {
		return err
	}
	exists, err := r.db.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(uid)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return r.SetMembershipRole(ctx, gid, uid, roleID)
	}
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.UserGroup.Create().
		SetGroupID(gid).
		SetUserID(uid).
		SetRoleID(roleID).
		SetRole(legacy).
		Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.User.Update().
		Where(user.ID(uid), user.DefaultGroupIDIsNil()).
		SetDefaultGroupID(gid).
		Save(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Members lists a collection's members with their roles.
func (r *RoleRepository) Members(ctx context.Context, gid uuid.UUID) ([]CollectionMember, error) {
	ugs, err := r.db.UserGroup.Query().
		Where(usergroup.GroupID(gid)).
		WithUser().
		All(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := r.db.Role.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*ent.Role, len(roles))
	for _, ro := range roles {
		byID[ro.ID] = ro
	}
	out := make([]CollectionMember, 0, len(ugs))
	for _, ug := range ugs {
		u := ug.Edges.User
		if u == nil {
			continue
		}
		m := CollectionMember{
			ID:       u.ID,
			Name:     u.Name,
			Email:    u.Email,
			Disabled: u.Disabled,
			IsOwner:  ug.Role == usergroup.RoleOwner,
		}
		if ro, ok := byID[legacyMembershipRole(ug)]; ok {
			s := mapRoleSummary(ro)
			m.Role = &s
		}
		out = append(out, m)
	}
	return out, nil
}

// MemberCountWithPermission counts enabled members whose membership role
// holds p in the collection.
func (r *RoleRepository) MemberCountWithPermission(ctx context.Context, gid uuid.UUID, p permissions.Permission, excludeUser uuid.UUID) (int, error) {
	ugs, err := r.db.UserGroup.Query().
		Where(usergroup.GroupID(gid), usergroup.UserIDNEQ(excludeUser), usergroup.HasUserWith(user.Disabled(false))).
		All(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	cache := map[uuid.UUID]bool{}
	for _, ug := range ugs {
		id := legacyMembershipRole(ug)
		ok, seen := cache[id]
		if !seen {
			ro, err := r.db.Role.Get(ctx, id)
			if err != nil && !ent.IsNotFound(err) {
				return 0, err
			}
			ok = err == nil && permissions.FromStrings(ro.Permissions).Has(p)
			cache[id] = ok
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// ---------------------------------------------------------------------------
// Collection role grants

func (r *RoleRepository) Grants(ctx context.Context, gid uuid.UUID) ([]CollectionRoleGrant, error) {
	gs, err := r.db.GroupRoleGrant.Query().
		Where(grouprolegrant.GroupID(gid)).
		WithRole().
		Order(ent.Asc(grouprolegrant.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CollectionRoleGrant, 0, len(gs))
	for _, g := range gs {
		if g.Edges.Role == nil {
			continue
		}
		out = append(out, CollectionRoleGrant{ID: g.ID, Role: mapRoleSummary(g.Edges.Role), CreatedAt: g.CreatedAt})
	}
	return out, nil
}

func (r *RoleRepository) AddGrant(ctx context.Context, gid, roleID uuid.UUID) (CollectionRoleGrant, error) {
	ro, err := r.db.Role.Get(ctx, roleID)
	if err != nil {
		return CollectionRoleGrant{}, err
	}
	existing, err := r.db.GroupRoleGrant.Query().
		Where(grouprolegrant.GroupID(gid), grouprolegrant.RoleID(roleID)).
		Only(ctx)
	if err == nil {
		return CollectionRoleGrant{ID: existing.ID, Role: mapRoleSummary(ro), CreatedAt: existing.CreatedAt}, nil
	}
	if !ent.IsNotFound(err) {
		return CollectionRoleGrant{}, err
	}
	g, err := r.db.GroupRoleGrant.Create().SetGroupID(gid).SetRoleID(roleID).Save(ctx)
	if err != nil {
		return CollectionRoleGrant{}, err
	}
	return CollectionRoleGrant{ID: g.ID, Role: mapRoleSummary(ro), CreatedAt: g.CreatedAt}, nil
}

// GetGrant returns a grant inside gid.
func (r *RoleRepository) GetGrant(ctx context.Context, gid, id uuid.UUID) (CollectionRoleGrant, error) {
	g, err := r.db.GroupRoleGrant.Query().
		Where(grouprolegrant.ID(id), grouprolegrant.GroupID(gid)).
		WithRole().
		Only(ctx)
	if err != nil {
		return CollectionRoleGrant{}, err
	}
	return CollectionRoleGrant{ID: g.ID, Role: mapRoleSummary(g.Edges.Role), CreatedAt: g.CreatedAt}, nil
}

func (r *RoleRepository) DeleteGrant(ctx context.Context, gid, id uuid.UUID) error {
	n, err := r.db.GroupRoleGrant.Delete().
		Where(grouprolegrant.ID(id), grouprolegrant.GroupID(gid)).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}
