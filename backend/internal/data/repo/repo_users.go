package repo

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type UserRepository struct {
	db *ent.Client
}

// normalizeEmail canonicalizes an email address for storage and lookup. Emails are
// treated case-insensitively throughout the app (login uses a case-folding lookup),
// but the database UNIQUE constraint on users.email is case-sensitive. Storing a
// lowercased, trimmed form makes that constraint reject case-variant duplicates —
// without it an attacker could register USER@EXAMPLE.COM against an existing
// user@example.com, after which the case-insensitive login lookup matches >1 row
// and denies both accounts access.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

type (
	// UserCreate is the Data object contain the requirements of creating a user
	// in the database. It should to create users from an API unless the user has
	// rights to create SuperUsers. For regular user in data use the UserIn struct.
	UserCreate struct {
		Name           string    `json:"name"`
		Email          string    `json:"email"`
		Password       *string   `json:"password"`
		IsSuperuser    bool      `json:"isSuperUser"`
		DefaultGroupID uuid.UUID `json:"defaultGroupID"`
		// IsOwner controls the role on the membership row created for
		// (user, DefaultGroupID). It does not grant any cross-group privilege.
		IsOwner bool `json:"isOwner"`
		// MembershipRoleID is the role of the membership in DefaultGroupID;
		// zero picks Manager for owners and User otherwise.
		MembershipRoleID uuid.UUID `json:"-"`
		// RoleIDs are the user's global roles.
		RoleIDs []uuid.UUID `json:"-"`
	}

	UserUpdate struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}

	UserOut struct {
		ID             uuid.UUID   `json:"id"`
		Name           string      `json:"name"`
		Email          string      `json:"email"`
		IsSuperuser    bool        `json:"isSuperuser"`
		DefaultGroupID uuid.UUID   `json:"defaultGroupId"`
		GroupIDs       []uuid.UUID `json:"groupIds"`
		PasswordHash   string      `json:"-"`
		HasPassword    bool        `json:"hasPassword"`
		OidcIssuer     *string     `json:"oidcIssuer"`
		OidcSubject    *string     `json:"oidcSubject"`
		Disabled       bool        `json:"disabled"`
		// Permissions are the user's global permissions; set by /users/self.
		Permissions []string `json:"permissions"`
	}

	UserSummary struct {
		Name  string    `json:"name"`
		Email string    `json:"email"`
		ID    uuid.UUID `json:"id"`
	}
)

var (
	mapUserOutErr      = mapTErrFunc(mapUserOut)
	mapUsersOutErr     = mapTEachErrFunc(mapUserOut)
	mapUsersSummaryErr = mapTEachErrFunc(mapUserSummary)
)

func mapUserOut(user *ent.User) UserOut {
	return UserOut{
		ID:             user.ID,
		Name:           user.Name,
		Email:          user.Email,
		IsSuperuser:    user.IsSuperuser,
		DefaultGroupID: lo.FromPtrOr(user.DefaultGroupID, uuid.Nil),
		GroupIDs: lo.Map(user.Edges.Groups, func(g *ent.Group, _ int) uuid.UUID {
			return g.ID
		}),
		PasswordHash: lo.FromPtrOr(user.Password, ""),
		HasPassword:  lo.FromPtrOr(user.Password, "") != "",
		OidcIssuer:   user.OidcIssuer,
		OidcSubject:  user.OidcSubject,
		Disabled:     user.Disabled,
	}
}

func mapUserSummary(user *ent.User) UserSummary {
	return UserSummary{
		Name:  user.Name,
		Email: user.Email,
		ID:    user.ID,
	}
}

func userSpanAttrs(out UserOut) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("user.id", out.ID.String()),
		attribute.String("user.default_group_id", out.DefaultGroupID.String()),
		attribute.Int("user.groups.count", len(out.GroupIDs)),
		attribute.Bool("user.is_superuser", out.IsSuperuser),
		attribute.Bool("user.has_password_hash", out.PasswordHash != ""),
		attribute.Bool("user.has_oidc", out.OidcIssuer != nil && out.OidcSubject != nil),
	}
}

func (r *UserRepository) GetOneID(ctx context.Context, id uuid.UUID) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneID",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.ID(id)).
		WithGroups().
		Only(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetOneEmail(ctx context.Context, email string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneEmail",
		trace.WithAttributes(attribute.Int("user.email.length", len(email))))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.EmailEqualFold(normalizeEmail(email))).
		WithGroups().
		Only(ctx),
	)
	if err != nil {
		// "not found" is expected on bad logins; record on the span but don't mark
		// it as an error status so dashboards aren't flooded with red.
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.String("user.lookup.error", err.Error()),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetOneEmailNoEdges(ctx context.Context, email string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneEmailNoEdges",
		trace.WithAttributes(attribute.Int("user.email.length", len(email))))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.EmailEqualFold(normalizeEmail(email))).
		Only(ctx),
	)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetAll(ctx context.Context) ([]UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetAll")
	defer span.End()

	out, err := mapUsersOutErr(r.db.User.Query().WithGroups().All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("users.count", len(out)))
	return out, nil
}

// membershipRole returns the per-membership role to assign for a UserCreate.
func membershipRole(isOwner bool) usergroup.Role {
	if isOwner {
		return usergroup.RoleOwner
	}
	return usergroup.RoleUser
}

// createUserWithMembership inserts the user row, its global roles and the
// (user, default_group) membership in a single transaction so the user always
// has exactly one membership row when Create returns. A zero DefaultGroupID
// creates an account without a collection.
func (r *UserRepository) createUserWithMembership(
	ctx context.Context,
	usr UserCreate,
	configure func(*ent.UserCreate) *ent.UserCreate,
) (uuid.UUID, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	q := tx.User.
		Create().
		SetName(usr.Name).
		SetEmail(normalizeEmail(usr.Email)).
		SetIsSuperuser(usr.IsSuperuser)
	if usr.DefaultGroupID != uuid.Nil {
		q = q.SetDefaultGroupID(usr.DefaultGroupID)
	}
	if ids := dedupNonNil(usr.RoleIDs); len(ids) > 0 {
		q = q.AddRoleIDs(ids...)
	}

	if usr.Password != nil {
		q = q.SetPassword(*usr.Password)
	}
	if configure != nil {
		q = configure(q)
	}

	entUser, err := q.Save(ctx)
	if err != nil {
		_ = tx.Rollback()
		return uuid.Nil, err
	}

	if usr.DefaultGroupID != uuid.Nil {
		memberRole := usr.MembershipRoleID
		if memberRole == uuid.Nil {
			memberRole = permissions.RoleIDUser
			if usr.IsOwner {
				memberRole = permissions.RoleIDManager
			}
		}
		if _, err := tx.UserGroup.Create().
			SetUserID(entUser.ID).
			SetGroupID(usr.DefaultGroupID).
			SetRole(membershipRole(usr.IsOwner)).
			SetRoleID(memberRole).
			Save(ctx); err != nil {
			_ = tx.Rollback()
			return uuid.Nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return entUser.ID, nil
}

func (r *UserRepository) Create(ctx context.Context, usr UserCreate) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Create",
		trace.WithAttributes(
			attribute.String("user.default_group_id", usr.DefaultGroupID.String()),
			attribute.Bool("user.is_superuser", usr.IsSuperuser),
			attribute.Bool("user.is_owner", usr.IsOwner),
			attribute.Bool("user.has_password", usr.Password != nil),
		))
	defer span.End()

	id, err := r.createUserWithMembership(ctx, usr, nil)
	if err != nil {
		recordSpanError(span, err)
		return UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", id.String()))

	out, err := r.GetOneID(ctx, id)
	if err != nil {
		recordSpanError(span, err)
	}
	return out, err
}

func (r *UserRepository) CreateWithOIDC(ctx context.Context, usr UserCreate, issuer, subject string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.CreateWithOIDC",
		trace.WithAttributes(
			attribute.String("user.default_group_id", usr.DefaultGroupID.String()),
			attribute.Bool("user.is_superuser", usr.IsSuperuser),
			attribute.Bool("user.is_owner", usr.IsOwner),
			attribute.Bool("user.has_password", usr.Password != nil),
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	id, err := r.createUserWithMembership(ctx, usr, func(uc *ent.UserCreate) *ent.UserCreate {
		return uc.SetOidcIssuer(issuer).SetOidcSubject(subject)
	})
	if err != nil {
		recordSpanError(span, err)
		return UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", id.String()))

	out, err := r.GetOneID(ctx, id)
	if err != nil {
		recordSpanError(span, err)
	}
	return out, err
}

func (r *UserRepository) Update(ctx context.Context, id uuid.UUID, data UserUpdate) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Update",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	q := r.db.User.Update().
		Where(user.ID(id)).
		SetName(data.Name).
		SetEmail(normalizeEmail(data.Email))

	_, err := q.Save(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) UpdateDefaultGroup(ctx context.Context, id uuid.UUID, groupID uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.UpdateDefaultGroup",
		trace.WithAttributes(
			attribute.String("user.id", id.String()),
			attribute.String("group.id", groupID.String()),
		))
	defer span.End()

	err := r.db.User.UpdateOneID(id).SetDefaultGroupID(groupID).Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Delete",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	_, err := r.db.User.Delete().Where(user.ID(id)).Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) DeleteAll(ctx context.Context) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.DeleteAll")
	defer span.End()

	_, err := r.db.User.Delete().Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetSuperusers(ctx context.Context) ([]*ent.User, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetSuperusers")
	defer span.End()

	users, err := r.db.User.Query().Where(user.IsSuperuser(true)).All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("users.count", len(users)))
	return users, nil
}

func (r *UserRepository) ChangePassword(ctx context.Context, uid uuid.UUID, pw string) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.ChangePassword",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.Int("password.hash.length", len(pw)),
		))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).SetPassword(pw).Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) SetSettings(ctx context.Context, uid uuid.UUID, settings map[string]interface{}) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.SetSettings",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.Int("settings.keys.count", len(settings)),
		))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).SetSettings(settings).Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetSettings(ctx context.Context, uid uuid.UUID) (map[string]interface{}, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetSettings",
		trace.WithAttributes(attribute.String("user.id", uid.String())))
	defer span.End()

	usr, err := r.db.User.Get(ctx, uid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("settings.keys.count", len(usr.Settings)))
	return usr.Settings, nil
}

// SetOIDCIdentityIfUnset links issuer+subject to the user only when the user has
// no OIDC identity yet, in a single conditional update. It reports whether the
// identity was set; false means the user already had an identity, which is left
// untouched. A unique-constraint error means another user already holds it.
func (r *UserRepository) SetOIDCIdentityIfUnset(ctx context.Context, uid uuid.UUID, issuer, subject string) (bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.SetOIDCIdentityIfUnset",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	n, err := r.db.User.Update().
		Where(
			user.ID(uid),
			user.OidcIssuerIsNil(),
			user.OidcSubjectIsNil(),
		).
		SetOidcIssuer(issuer).
		SetOidcSubject(subject).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return false, err
	}
	span.SetAttributes(attribute.Bool("oidc.identity.set", n == 1))
	return n == 1, nil
}

// ClearOIDCIdentity removes the user's linked OIDC identity.
func (r *UserRepository) ClearOIDCIdentity(ctx context.Context, uid uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.ClearOIDCIdentity",
		trace.WithAttributes(attribute.String("user.id", uid.String())))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).ClearOidcIssuer().ClearOidcSubject().Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetOneOIDC(ctx context.Context, issuer, subject string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneOIDC",
		trace.WithAttributes(
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.OidcIssuerEQ(issuer), user.OidcSubjectEQ(subject)).
		WithGroups().
		Only(ctx))
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetUsersByGroupID(ctx context.Context, gid uuid.UUID) ([]UserSummary, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetUsersByGroupID",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	out, err := mapUsersSummaryErr(r.db.User.Query().
		Where(user.HasGroupsWith(group.ID(gid))).
		All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("users.count", len(out)))
	return out, nil
}

// Count returns the number of accounts.
func (r *UserRepository) Count(ctx context.Context) (int, error) {
	return r.db.User.Query().Count(ctx)
}

// SetDisabled enables or disables an account. Disabling also revokes every
// session so the account is signed out immediately; API keys and federated
// credentials are refused at authentication time while disabled.
func (r *UserRepository) SetDisabled(ctx context.Context, uid uuid.UUID, disabled bool) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.User.UpdateOneID(uid).SetDisabled(disabled).Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if disabled {
		if _, err := tx.AuthTokens.Delete().Where(authtokens.HasUserWith(user.ID(uid))).Exec(ctx); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

type (
	// AdminUserCollection is a collection membership as shown to administrators.
	AdminUserCollection struct {
		ID   uuid.UUID    `json:"id"`
		Name string       `json:"name"`
		Role *RoleSummary `json:"role,omitempty"`
	}

	// AdminUserOut is a user as shown in the administration area.
	AdminUserOut struct {
		ID          uuid.UUID             `json:"id"`
		Name        string                `json:"name"`
		Email       string                `json:"email"`
		Disabled    bool                  `json:"disabled"`
		HasPassword bool                  `json:"hasPassword"`
		IsOIDC      bool                  `json:"isOidc"`
		CreatedAt   time.Time             `json:"createdAt"`
		Roles       []RoleSummary         `json:"roles"`
		Collections []AdminUserCollection `json:"collections"`
	}
)

// GetAllAdmin lists every account with roles and memberships.
func (r *UserRepository) GetAllAdmin(ctx context.Context) ([]AdminUserOut, error) {
	return r.queryAdmin(ctx)
}

// GetOneAdmin returns one account with roles and memberships.
func (r *UserRepository) GetOneAdmin(ctx context.Context, id uuid.UUID) (AdminUserOut, error) {
	out, err := r.queryAdmin(ctx, id)
	if err != nil {
		return AdminUserOut{}, err
	}
	if len(out) == 0 {
		return AdminUserOut{}, &ent.NotFoundError{}
	}
	return out[0], nil
}

func (r *UserRepository) queryAdmin(ctx context.Context, ids ...uuid.UUID) ([]AdminUserOut, error) {
	q := r.db.User.Query().
		WithRoles().
		WithUserGroups(func(q *ent.UserGroupQuery) { q.WithGroup() }).
		Order(ent.Asc(user.FieldName))
	if len(ids) > 0 {
		q = q.Where(user.IDIn(ids...))
	}
	users, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := r.db.Role.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	roleByID := make(map[uuid.UUID]*ent.Role, len(roles))
	for _, ro := range roles {
		roleByID[ro.ID] = ro
	}

	out := make([]AdminUserOut, 0, len(users))
	for _, u := range users {
		a := AdminUserOut{
			ID:          u.ID,
			Name:        u.Name,
			Email:       u.Email,
			Disabled:    u.Disabled,
			HasPassword: lo.FromPtrOr(u.Password, "") != "",
			IsOIDC:      u.OidcIssuer != nil && u.OidcSubject != nil,
			CreatedAt:   u.CreatedAt,
			Roles:       make([]RoleSummary, 0, len(u.Edges.Roles)),
			Collections: make([]AdminUserCollection, 0, len(u.Edges.UserGroups)),
		}
		for _, ro := range u.Edges.Roles {
			a.Roles = append(a.Roles, mapRoleSummary(ro))
		}
		for _, ug := range u.Edges.UserGroups {
			if ug.Edges.Group == nil {
				continue
			}
			c := AdminUserCollection{ID: ug.GroupID, Name: ug.Edges.Group.Name}
			if ro, ok := roleByID[legacyMembershipRole(ug)]; ok {
				rs := mapRoleSummary(ro)
				c.Role = &rs
			}
			a.Collections = append(a.Collections, c)
		}
		out = append(out, a)
	}
	return out, nil
}
