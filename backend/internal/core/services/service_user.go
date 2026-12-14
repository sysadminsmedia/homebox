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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"github.com/sysadminsmedia/homebox/backend/pkgs/mailer"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var (
	oneWeek = time.Hour * 24 * 7
	// defaultAPIKeyTTL bounds the lifetime of an API key created without an
	// explicit expiry. A password change revokes sessions but deliberately
	// leaves API keys alone (matching how API credentials behave elsewhere),
	// so without a default TTL a leaked key would stay valid for the life of
	// the account. Callers that need a longer-lived key pass ExpiresAt.
	defaultAPIKeyTTL          = time.Hour * 24 * 30
	passwordResetTokenTTL     = time.Hour
	ErrorInvalidLogin         = errors.New("invalid username or password")
	ErrorInvalidToken         = errors.New("invalid token")
	ErrorMailerNotConfigured  = errors.New("password reset by email is unavailable: SMTP is not configured")
	ErrorPasswordResetInvalid = errors.New("password reset link is invalid or has expired")
	ErrorPasswordTooShort     = fmt.Errorf("password must be at least %d characters", PasswordMinLength)

	// ErrOIDCAccountExists is returned when an OIDC login presents an email that
	// belongs to an existing account not linked to that identity. The login is
	// refused rather than silently attaching the identity to the account.
	ErrOIDCAccountExists = errors.New("an account with this email already exists; sign in and link your SSO account from your profile")
	// ErrOIDCIdentityInUse is returned when linking an identity another account already holds.
	ErrOIDCIdentityInUse = errors.New("this SSO identity is already linked to another account")
	// ErrOIDCAlreadyLinked is returned when linking to an account that already has an identity.
	ErrOIDCAlreadyLinked = errors.New("this account is already linked to an SSO identity; unlink it first")
	// ErrOIDCNotLinked is returned when unlinking an account with no identity.
	ErrOIDCNotLinked = errors.New("this account is not linked to an SSO identity")
	// ErrOIDCPasswordRequired is returned when linking or unlinking an account that
	// has no password: the password confirms the change, and without one an
	// unlinked account could not sign in at all.
	ErrOIDCPasswordRequired = errors.New("a password is required to link or unlink an SSO identity")
)

// OIDCIdentity is the verified identity an OIDC provider returned for a login or link.
type OIDCIdentity struct {
	Issuer        string
	Subject       string
	Email         string
	Name          string
	EmailVerified bool
}

// PasswordMinLength is the minimum length enforced server-side for any flow
// that sets a user password (registration, reset, change). Matches the value
// already documented by the password reset handler's OpenAPI spec.
const PasswordMinLength = 6

type UserService struct {
	repos          *repo.AllRepos
	mailer         *mailer.Mailer
	authz          *AuthzService
	defaultRoleKey string
}

// ErrAccountDisabled is returned when a disabled account tries to sign in.
// Login responds with the generic invalid-login error instead so the state of
// an account is not disclosed to someone who does not know its password.
var ErrAccountDisabled = errors.New("this account is disabled")

// registrationRoles returns the global roles for a self-registered account
// and whether they allow creating a collection. The very first account of an
// instance becomes Administrator; everyone else gets the configured default
// role (HBOX_OPTIONS_DEFAULT_ROLE, built-in "user" if unset or unknown).
func (svc *UserService) registrationRoles(ctx context.Context) ([]uuid.UUID, bool, error) {
	n, err := svc.repos.Users.Count(ctx)
	if err != nil {
		return nil, false, err
	}
	if n == 0 {
		return []uuid.UUID{permissions.RoleIDAdmin}, true, nil
	}
	key := svc.defaultRoleKey
	if key == "" {
		key = permissions.RoleKeyUser
	}
	ro, err := svc.repos.Roles.GetByKey(ctx, key)
	if err != nil {
		if !ent.IsNotFound(err) {
			return nil, false, err
		}
		log.Warn().Str("role", key).Msg("default role not found, falling back to the built-in user role")
		ro, err = svc.repos.Roles.Get(ctx, permissions.RoleIDUser)
		if err != nil {
			return nil, false, err
		}
	}
	return []uuid.UUID{ro.ID}, permissions.FromStrings(ro.Permissions).Has(permissions.CollectionsCreate), nil
}

type (
	UserRegistration struct {
		GroupToken string `json:"token"`
		Name       string `json:"name"`
		Email      string `json:"email"`
		Password   string `json:"password"`
	}
	UserAuthTokenDetail struct {
		Raw             string    `json:"raw"`
		AttachmentToken string    `json:"attachmentToken"`
		ExpiresAt       time.Time `json:"expiresAt"`
	}
	LoginForm struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
)

// RegisterOption customizes RegisterUser behavior.
type RegisterOption func(*registerOptions)

type registerOptions struct {
	skipPasswordValidation bool
}

// SkipPasswordValidation bypasses the PasswordMinLength floor for this
// registration. Reserved for demo seeding, where the operator-supplied
// HBOX_DEMO_PASSWORD must be accepted as-is regardless of length.
func SkipPasswordValidation() RegisterOption {
	return func(o *registerOptions) { o.skipPasswordValidation = true }
}

// RegisterUser creates a new user and group in the data with the provided data. It also bootstraps the user's group
// with default Tags and Locations.
func (svc *UserService) RegisterUser(ctx context.Context, data UserRegistration, opts ...RegisterOption) (repo.UserOut, error) {
	options := registerOptions{}
	for _, o := range opts {
		o(&options)
	}

	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.RegisterUser",
		trace.WithAttributes(
			attribute.Int("user.name.length", len(data.Name)),
			attribute.Int("user.email.length", len(data.Email)),
			attribute.Int("user.password.length", len(data.Password)),
			attribute.Bool("registration.has_group_token", data.GroupToken != ""),
		))
	defer span.End()

	// Reject too-short (and empty) passwords before any DB work. The reset and
	// change-password flows enforce the same floor; registration was the gap.
	if !options.skipPasswordValidation && len(data.Password) < PasswordMinLength {
		span.SetAttributes(attribute.String("registration.outcome", "password_too_short"))
		return repo.UserOut{}, ErrorPasswordTooShort
	}

	// Don't log the raw invitation token — it's a single-use credential that
	// grants group membership and is replayable from log aggregators until it
	// expires. The boolean is enough for diagnostics.
	log.Debug().
		Str("name", data.Name).
		Str("email", data.Email).
		Bool("hasGroupToken", data.GroupToken != "").
		Msg("Registering new user")

	var (
		err   error
		group repo.Group
		token repo.GroupInvitation

		// creatingGroup is true if the user is creating a new group.
		creatingGroup = false
	)

	globalRoles, canCreateCollection, err := svc.registrationRoles(ctx)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.UserOut{}, err
	}

	switch {
	case data.GroupToken == "" && !canCreateCollection:
		// The account's roles do not allow creating a collection: it starts
		// without one and joins collections through invitations.
		log.Debug().Msg("registering user without collection")
	case data.GroupToken == "":
		groupCtx, groupSpan := entityServiceTracer().Start(ctx, "service.UserService.RegisterUser.createGroup")
		log.Debug().Msg("creating new group")
		creatingGroup = true
		group, err = svc.repos.Groups.GroupCreate(groupCtx, fmt.Sprintf("%s's Home", data.Name), uuid.Nil)
		if err != nil {
			recordServiceSpanError(groupSpan, err)
			groupSpan.End()
			recordServiceSpanError(span, err)
			log.Err(err).Msg("Failed to create group")
			return repo.UserOut{}, err
		}
		groupSpan.SetAttributes(attribute.String("group.id", group.ID.String()))
		groupSpan.End()
	default:
		joinCtx, joinSpan := entityServiceTracer().Start(ctx, "service.UserService.RegisterUser.joinGroup")
		log.Debug().Msg("joining existing group")
		token, err = svc.repos.Groups.InvitationGet(joinCtx, hasher.HashToken(data.GroupToken))
		if err != nil {
			recordServiceSpanError(joinSpan, err)
			joinSpan.End()
			recordServiceSpanError(span, err)
			log.Err(err).Msg("Failed to get invitation token")
			return repo.UserOut{}, err
		}

		if token.ExpiresAt.Before(time.Now()) {
			err := errors.New("invitation expired")
			joinSpan.SetAttributes(attribute.String("invitation.error", "expired"))
			recordServiceSpanError(joinSpan, err)
			joinSpan.End()
			recordServiceSpanError(span, err)
			return repo.UserOut{}, err
		}
		if token.Uses <= 0 {
			err := errors.New("invitation used up")
			joinSpan.SetAttributes(attribute.String("invitation.error", "used_up"))
			recordServiceSpanError(joinSpan, err)
			joinSpan.End()
			recordServiceSpanError(span, err)
			return repo.UserOut{}, err
		}

		group = token.Group
		joinSpan.SetAttributes(
			attribute.String("group.id", group.ID.String()),
			attribute.Int("invitation.uses_remaining", token.Uses),
		)
		joinSpan.End()
	}

	span.SetAttributes(
		attribute.String("group.id", group.ID.String()),
		attribute.Bool("registration.creating_group", creatingGroup),
	)

	hashed, err := hasher.HashPasswordCtx(ctx, data.Password)
	if err != nil {
		recordServiceSpanError(span, err)
		log.Err(err).Msg("Failed to hash password")
		return repo.UserOut{}, err
	}
	usrCreate := repo.UserCreate{
		Name:           data.Name,
		Email:          data.Email,
		Password:       &hashed,
		IsSuperuser:    false,
		DefaultGroupID: group.ID,
		IsOwner:        creatingGroup,
		RoleIDs:        globalRoles,
	}
	if token.Role != nil {
		usrCreate.MembershipRoleID = token.Role.ID
	}

	// Claim an invitation use before the user and membership are committed. The
	// guarded decrement is atomic, so concurrent registrations racing on the same
	// token can't all pass the Uses check above and oversubscribe it; losers fail
	// here without creating anything. The use is handed back if creation fails.
	if token.ID != uuid.Nil {
		decCtx, decSpan := entityServiceTracer().Start(ctx, "service.UserService.RegisterUser.decrementInvitation")
		log.Debug().Msg("decrementing invitation token")
		err = svc.repos.Groups.InvitationDecrement(decCtx, token.ID)
		if err != nil {
			recordServiceSpanError(decSpan, err)
			decSpan.End()
			recordServiceSpanError(span, err)
			log.Err(err).Msg("Failed to update invitation token")
			return repo.UserOut{}, err
		}
		decSpan.End()
	}

	usr, err := svc.repos.Users.Create(ctx, usrCreate)
	if err != nil {
		recordServiceSpanError(span, err)
		if token.ID != uuid.Nil {
			if refundErr := svc.repos.Groups.InvitationRefund(context.WithoutCancel(ctx), token.ID); refundErr != nil {
				log.Err(refundErr).Msg("Failed to refund invitation token use")
			}
		}
		return repo.UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", usr.ID.String()))
	log.Debug().Msg("user created")

	// Create the default tags and locations for the group.
	if creatingGroup {
		bootstrapCtx, bootstrapSpan := entityServiceTracer().Start(ctx, "service.UserService.RegisterUser.bootstrap")
		log.Debug().Msg("creating default tags")
		tagsCreated := 0
		for _, tag := range defaultTags() {
			_, err := svc.repos.Tags.Create(bootstrapCtx, usr.DefaultGroupID, tag)
			if err != nil {
				recordServiceSpanError(bootstrapSpan, err)
				bootstrapSpan.End()
				recordServiceSpanError(span, err)
				return repo.UserOut{}, err
			}
			tagsCreated++
		}

		log.Debug().Msg("creating default locations")
		locsCreated := 0
		for _, loc := range defaultLocations() {
			_, err := svc.repos.Entities.CreateContainer(bootstrapCtx, usr.DefaultGroupID, loc)
			if err != nil {
				recordServiceSpanError(bootstrapSpan, err)
				bootstrapSpan.End()
				recordServiceSpanError(span, err)
				return repo.UserOut{}, err
			}
			locsCreated++
		}

		// Seeding locations lazily creates the "Location" entity type, but the
		// "Item" type isn't created until the first item — leaving the new group
		// unable to create items via the UI. Ensure both exist up front.
		if err := ensureDefaultEntityTypes(bootstrapCtx, svc.repos, usr.DefaultGroupID); err != nil {
			recordServiceSpanError(bootstrapSpan, err)
			bootstrapSpan.End()
			recordServiceSpanError(span, err)
			return repo.UserOut{}, err
		}

		bootstrapSpan.SetAttributes(
			attribute.Int("tags.created.count", tagsCreated),
			attribute.Int("locations.created.count", locsCreated),
		)
		bootstrapSpan.End()
	}

	return usr, nil
}

// GetSelf returns the user that is currently logged in based of the token provided within
func (svc *UserService) GetSelf(ctx context.Context, requestToken string) (repo.UserOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.GetSelf",
		trace.WithAttributes(attribute.Int("token.length", len(requestToken))))
	defer span.End()

	hash := hasher.HashToken(requestToken)
	out, err := svc.repos.AuthTokens.GetUserFromToken(ctx, hash)
	if err != nil {
		span.SetAttributes(attribute.Bool("user.found", false))
		if !ent.IsNotFound(err) {
			recordServiceSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(
		attribute.Bool("user.found", true),
		attribute.String("user.id", out.ID.String()),
	)
	return out, nil
}

func (svc *UserService) UpdateSelf(ctx context.Context, id uuid.UUID, data repo.UserUpdate) (repo.UserOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.UpdateSelf",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	err := svc.repos.Users.Update(ctx, id, data)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.UserOut{}, err
	}

	out, err := svc.repos.Users.GetOneID(ctx, id)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

// ============================================================================
// User Authentication

func (svc *UserService) createSessionToken(ctx context.Context, userID uuid.UUID, extendedSession bool) (UserAuthTokenDetail, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.createSessionToken",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.Bool("session.extended", extendedSession),
		))
	defer span.End()

	// No session is ever issued to a disabled account, whatever the sign-in
	// path (password, OIDC, refresh).
	if usr, err := svc.repos.Users.GetOneID(ctx, userID); err != nil {
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, err
	} else if usr.Disabled {
		return UserAuthTokenDetail{}, validate.NewRequestError(ErrAccountDisabled, http.StatusForbidden)
	}

	attachmentToken := hasher.GenerateTokenCtx(ctx)

	expiresAt := time.Now().Add(oneWeek)
	if extendedSession {
		expiresAt = time.Now().Add(oneWeek * 4)
	}
	span.SetAttributes(attribute.String("session.expires_at", expiresAt.Format(time.RFC3339)))

	attachmentData := repo.UserAuthTokenCreate{
		UserID:    userID,
		TokenHash: attachmentToken.Hash,
		ExpiresAt: expiresAt,
	}

	attCtx, attSpan := entityServiceTracer().Start(ctx, "service.UserService.createSessionToken.attachmentToken")
	_, err := svc.repos.AuthTokens.CreateToken(attCtx, attachmentData, authroles.RoleAttachments)
	if err != nil {
		recordServiceSpanError(attSpan, err)
		attSpan.End()
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, err
	}
	attSpan.End()

	userToken := hasher.GenerateTokenCtx(ctx)
	data := repo.UserAuthTokenCreate{
		UserID:    userID,
		TokenHash: userToken.Hash,
		ExpiresAt: expiresAt,
	}

	userCtx, userSpan := entityServiceTracer().Start(ctx, "service.UserService.createSessionToken.userToken")
	created, err := svc.repos.AuthTokens.CreateToken(userCtx, data, authroles.RoleUser)
	if err != nil {
		recordServiceSpanError(userSpan, err)
		userSpan.End()
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, err
	}
	userSpan.End()

	return UserAuthTokenDetail{
		Raw:             userToken.Raw,
		ExpiresAt:       created.ExpiresAt,
		AttachmentToken: attachmentToken.Raw,
	}, nil
}

// Login is the main local-credential login path. The span and its sub-spans capture
// every branch (user-not-found, OIDC-only user, password mismatch, password rehash)
// so an intermittent password rejection trace points directly at the failing step.
func (svc *UserService) Login(ctx context.Context, username, password string, extendedSession bool) (UserAuthTokenDetail, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.Login",
		trace.WithAttributes(
			attribute.Int("user.email.length", len(username)),
			attribute.Int("password.length", len(password)),
			attribute.Bool("session.extended", extendedSession),
		))
	defer span.End()

	usr, err := svc.repos.Users.GetOneEmail(ctx, username)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.String("login.outcome", "user_not_found"),
		)
		// Run a real argon2id comparison against a valid dummy hash so response
		// timing matches the "user found" path. Without this the absence of hashing
		// work would reveal that the account does not exist.
		_, dummySpan := entityServiceTracer().Start(ctx, "service.UserService.Login.timingDummy",
			trace.WithAttributes(attribute.String("reason", "user_not_found")))
		hasher.CheckDummyPasswordHashCtx(ctx)
		dummySpan.End()
		return UserAuthTokenDetail{}, ErrorInvalidLogin
	}
	span.SetAttributes(
		attribute.Bool("user.found", true),
		attribute.String("user.id", usr.ID.String()),
		attribute.Bool("user.has_password_hash", usr.PasswordHash != ""),
		attribute.Bool("user.has_oidc", usr.OidcIssuer != nil && usr.OidcSubject != nil),
	)

	// SECURITY: Deny login for users with null or empty password (OIDC users)
	// and for disabled accounts. Both run the dummy hash so neither state is
	// observable through timing.
	if usr.PasswordHash == "" || usr.Disabled {
		log.Warn().Str("email", username).Msg("Login attempt blocked for user with null password (likely OIDC user)")
		span.SetAttributes(attribute.String("login.outcome", "blocked_no_password_hash"))
		_, dummySpan := entityServiceTracer().Start(ctx, "service.UserService.Login.timingDummy",
			trace.WithAttributes(attribute.String("reason", "no_password_hash")))
		hasher.CheckDummyPasswordHashCtx(ctx)
		dummySpan.End()
		return UserAuthTokenDetail{}, ErrorInvalidLogin
	}

	check, rehash := hasher.CheckPasswordHashCtx(ctx, password, usr.PasswordHash)
	span.SetAttributes(
		attribute.Bool("password.match", check),
		attribute.Bool("password.rehash_needed", rehash),
	)

	if !check {
		span.SetAttributes(attribute.String("login.outcome", "password_mismatch"))
		return UserAuthTokenDetail{}, ErrorInvalidLogin
	}

	if rehash {
		rehashCtx, rehashSpan := entityServiceTracer().Start(ctx, "service.UserService.Login.rehash",
			trace.WithAttributes(attribute.String("user.id", usr.ID.String())))
		hash, err := hasher.HashPasswordCtx(rehashCtx, password)
		if err != nil {
			recordServiceSpanError(rehashSpan, err)
			rehashSpan.End()
			recordServiceSpanError(span, err)
			log.Err(err).Msg("Failed to hash password")
			return UserAuthTokenDetail{}, err
		}
		err = svc.repos.Users.ChangePassword(rehashCtx, usr.ID, hash)
		if err != nil {
			recordServiceSpanError(rehashSpan, err)
			rehashSpan.End()
			recordServiceSpanError(span, err)
			return UserAuthTokenDetail{}, err
		}
		rehashSpan.End()
	}

	span.SetAttributes(attribute.String("login.outcome", "success"))
	out, err := svc.createSessionToken(ctx, usr.ID, extendedSession)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

// LoginOIDC creates a session token for a user authenticated via OIDC.
//
// Accounts are matched only by issuer + subject. When no account holds that
// identity but one exists with the same email, the login is refused with
// ErrOIDCAccountExists: matching on email alone would hand the account to anyone
// able to put that address in an email claim. The user links the identity
// explicitly from their profile instead (see LinkOIDC).
//
// autoLinkVerifiedEmail is an operator opt-in for SSO-only deployments. With it,
// an existing account is linked on first login, but only when the provider
// marks the email verified and the account has no OIDC identity yet; an
// existing identity is never replaced.
//
// If no account matches at all, a new one is created.
func (svc *UserService) LoginOIDC(ctx context.Context, id OIDCIdentity, autoLinkVerifiedEmail bool) (UserAuthTokenDetail, error) {
	issuer := strings.TrimSpace(id.Issuer)
	subject := strings.TrimSpace(id.Subject)
	email := strings.ToLower(strings.TrimSpace(id.Email))
	name := strings.TrimSpace(id.Name)

	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.LoginOIDC",
		trace.WithAttributes(
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
			attribute.Int("oidc.email.length", len(email)),
			attribute.Int("oidc.name.length", len(name)),
			attribute.Bool("oidc.email_verified", id.EmailVerified),
			attribute.Bool("oidc.auto_link_verified_email", autoLinkVerifiedEmail),
		))
	defer span.End()

	if issuer == "" || subject == "" {
		log.Warn().Str("issuer", issuer).Str("subject", subject).Msg("OIDC login missing issuer or subject")
		span.SetAttributes(attribute.String("oidc.outcome", "missing_issuer_or_subject"))
		return UserAuthTokenDetail{}, ErrorInvalidLogin
	}

	usr, err := svc.repos.Users.GetOneOIDC(ctx, issuer, subject)
	switch {
	case err == nil:
		span.SetAttributes(attribute.String("oidc.outcome", "existing_user"))
	case !ent.IsNotFound(err):
		recordServiceSpanError(span, err)
		log.Err(err).Str("issuer", issuer).Str("subject", subject).Msg("failed to lookup user by OIDC identity")
		return UserAuthTokenDetail{}, err
	default:
		usr, err = svc.resolveUnlinkedOIDCLogin(ctx, issuer, subject, email, name, id.EmailVerified, autoLinkVerifiedEmail)
		if err != nil {
			recordServiceSpanError(span, err)
			return UserAuthTokenDetail{}, err
		}
	}

	span.SetAttributes(attribute.String("user.id", usr.ID.String()))
	out, err := svc.createSessionToken(ctx, usr.ID, true)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

// resolveUnlinkedOIDCLogin handles an OIDC login whose identity no account holds:
// it refuses or auto-links when the email belongs to an existing account, and
// otherwise registers a new user.
func (svc *UserService) resolveUnlinkedOIDCLogin(ctx context.Context, issuer, subject, email, name string, emailVerified, autoLink bool) (repo.UserOut, error) {
	span := trace.SpanFromContext(ctx)

	if email != "" {
		existing, err := svc.repos.Users.GetOneEmail(ctx, email)
		switch {
		case err == nil:
			return svc.autoLinkExistingOIDCUser(ctx, existing, issuer, subject, emailVerified, autoLink)
		case !ent.IsNotFound(err):
			log.Err(err).Msg("failed to look up user by email during OIDC login")
			return repo.UserOut{}, err
		}
	}

	log.Debug().Str("issuer", issuer).Str("subject", subject).Msg("OIDC user not found, creating new user")
	span.SetAttributes(attribute.String("oidc.outcome", "creating_user"))
	usr, err := svc.registerOIDCUser(ctx, issuer, subject, email, name)
	if err == nil {
		return usr, nil
	}
	if !ent.IsConstraintError(err) {
		log.Err(err).Str("issuer", issuer).Str("subject", subject).Msg("failed to create OIDC user")
		return repo.UserOut{}, err
	}

	// A concurrent login for the same identity may have created the user first.
	usr, gerr := svc.repos.Users.GetOneOIDC(ctx, issuer, subject)
	if gerr != nil {
		// Not the same identity: the email was taken concurrently by another account.
		log.Warn().Str("issuer", issuer).Str("subject", subject).Msg("OIDC user creation hit a constraint and no account holds the identity")
		return repo.UserOut{}, ErrOIDCAccountExists
	}
	span.SetAttributes(attribute.String("oidc.outcome", "concurrent_create_resolved"))
	return usr, nil
}

// autoLinkExistingOIDCUser decides whether an OIDC identity may attach to an
// existing account that has the same email. It refuses unless the operator
// enabled auto-linking, the provider verified the email, and the account has no
// identity linked yet.
func (svc *UserService) autoLinkExistingOIDCUser(ctx context.Context, existing repo.UserOut, issuer, subject string, emailVerified, autoLink bool) (repo.UserOut, error) {
	span := trace.SpanFromContext(ctx)
	refuse := func(reason string) (repo.UserOut, error) {
		span.SetAttributes(attribute.String("oidc.outcome", "account_exists"), attribute.String("oidc.refused_reason", reason))
		log.Warn().
			Str("user_id", existing.ID.String()).
			Str("issuer", issuer).
			Str("reason", reason).
			Msg("refused OIDC login: email belongs to an existing account not linked to this identity")
		return repo.UserOut{}, ErrOIDCAccountExists
	}

	if !autoLink {
		return refuse("auto_link_disabled")
	}
	if !emailVerified {
		return refuse("email_not_verified")
	}

	linked, err := svc.repos.Users.SetOIDCIdentityIfUnset(ctx, existing.ID, issuer, subject)
	if err != nil {
		if ent.IsConstraintError(err) {
			return refuse("identity_in_use")
		}
		return repo.UserOut{}, err
	}
	if !linked {
		return refuse("account_has_other_identity")
	}

	span.SetAttributes(attribute.String("oidc.outcome", "auto_linked"))
	log.Info().
		Str("user_id", existing.ID.String()).
		Str("issuer", issuer).
		Msg("auto-linked OIDC identity to existing account by verified email")

	return svc.repos.Users.GetOneOIDC(ctx, issuer, subject)
}

// CheckOIDCLinkAllowed verifies the current user may start linking an OIDC
// identity: the account must have a password, the password must match, and no
// identity may be linked yet. Re-entering the password means a stolen session
// alone cannot attach an attacker's SSO identity to the account.
func (svc *UserService) CheckOIDCLinkAllowed(ctx Context, password string) error {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.UserService.CheckOIDCLinkAllowed",
		trace.WithAttributes(attribute.String("user.id", ctx.UID.String())))
	defer span.End()

	usr, err := svc.verifyOIDCChangePassword(spanCtx, ctx.UID, password)
	if err != nil {
		recordServiceSpanError(span, err)
		return err
	}
	if usr.OidcSubject != nil {
		return ErrOIDCAlreadyLinked
	}
	return nil
}

// LinkOIDC attaches a verified OIDC identity to the given user. The caller must
// have confirmed the user started the link (CheckOIDCLinkAllowed) and that the
// session completing it belongs to that user. An identity held by another
// account is refused, and an existing identity is never replaced.
func (svc *UserService) LinkOIDC(ctx context.Context, uid uuid.UUID, id OIDCIdentity) error {
	issuer := strings.TrimSpace(id.Issuer)
	subject := strings.TrimSpace(id.Subject)

	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.LinkOIDC",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.String("oidc.issuer", issuer),
		))
	defer span.End()

	if issuer == "" || subject == "" {
		return ErrorInvalidLogin
	}

	holder, err := svc.repos.Users.GetOneOIDC(ctx, issuer, subject)
	switch {
	case err == nil && holder.ID == uid:
		return nil
	case err == nil:
		span.SetAttributes(attribute.String("oidc.link.outcome", "identity_in_use"))
		return ErrOIDCIdentityInUse
	case !ent.IsNotFound(err):
		recordServiceSpanError(span, err)
		return err
	}

	linked, err := svc.repos.Users.SetOIDCIdentityIfUnset(ctx, uid, issuer, subject)
	if err != nil {
		if ent.IsConstraintError(err) {
			return ErrOIDCIdentityInUse
		}
		recordServiceSpanError(span, err)
		return err
	}
	if !linked {
		span.SetAttributes(attribute.String("oidc.link.outcome", "already_linked"))
		return ErrOIDCAlreadyLinked
	}

	span.SetAttributes(attribute.String("oidc.link.outcome", "linked"))
	log.Info().Str("user_id", uid.String()).Str("issuer", issuer).Msg("linked OIDC identity to account")
	return nil
}

// UnlinkOIDC removes the current user's OIDC identity after confirming their
// password. Accounts without a password cannot unlink, or they could no longer sign in.
func (svc *UserService) UnlinkOIDC(ctx Context, password string) error {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.UserService.UnlinkOIDC",
		trace.WithAttributes(attribute.String("user.id", ctx.UID.String())))
	defer span.End()

	usr, err := svc.verifyOIDCChangePassword(spanCtx, ctx.UID, password)
	if err != nil {
		recordServiceSpanError(span, err)
		return err
	}
	if usr.OidcSubject == nil {
		return ErrOIDCNotLinked
	}

	if err := svc.repos.Users.ClearOIDCIdentity(spanCtx, ctx.UID); err != nil {
		recordServiceSpanError(span, err)
		return err
	}
	log.Info().Str("user_id", ctx.UID.String()).Msg("unlinked OIDC identity from account")
	return nil
}

// verifyOIDCChangePassword loads the user and checks password, the confirmation
// required before an OIDC identity is linked or unlinked.
func (svc *UserService) verifyOIDCChangePassword(ctx context.Context, uid uuid.UUID, password string) (repo.UserOut, error) {
	usr, err := svc.repos.Users.GetOneID(ctx, uid)
	if err != nil {
		return repo.UserOut{}, err
	}
	if usr.PasswordHash == "" {
		return repo.UserOut{}, ErrOIDCPasswordRequired
	}
	if match, _ := hasher.CheckPasswordHashCtx(ctx, password, usr.PasswordHash); !match {
		return repo.UserOut{}, ErrorInvalidLogin
	}
	return usr, nil
}

// registerOIDCUser creates a new user for OIDC authentication with issuer+subject identity.
func (svc *UserService) registerOIDCUser(ctx context.Context, issuer, subject, email, name string) (repo.UserOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.registerOIDCUser",
		trace.WithAttributes(
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	globalRoles, canCreateCollection, err := svc.registrationRoles(ctx)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.UserOut{}, err
	}

	usrCreate := repo.UserCreate{
		Name:        name,
		Email:       email,
		Password:    nil,
		IsSuperuser: false,
		IsOwner:     true,
		RoleIDs:     globalRoles,
	}

	if !canCreateCollection {
		// Without collections.create the account starts empty and waits for
		// an invitation or an administrator.
		usrCreate.IsOwner = false
		entUser, err := svc.repos.Users.CreateWithOIDC(ctx, usrCreate, issuer, subject)
		if err != nil {
			recordServiceSpanError(span, err)
		}
		return entUser, err
	}

	group, err := svc.repos.Groups.GroupCreate(ctx, "Home", uuid.Nil)
	if err != nil {
		recordServiceSpanError(span, err)
		log.Err(err).Msg("Failed to create group for OIDC user")
		return repo.UserOut{}, err
	}
	span.SetAttributes(attribute.String("group.id", group.ID.String()))
	usrCreate.DefaultGroupID = group.ID

	entUser, err := svc.repos.Users.CreateWithOIDC(ctx, usrCreate, issuer, subject)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", entUser.ID.String()))

	bootstrapCtx, bootstrapSpan := entityServiceTracer().Start(ctx, "service.UserService.registerOIDCUser.bootstrap")
	log.Debug().Str("issuer", issuer).Str("subject", subject).Msg("creating default tags for OIDC user")
	tagsCreated := 0
	for _, tag := range defaultTags() {
		_, err := svc.repos.Tags.Create(bootstrapCtx, group.ID, tag)
		if err != nil {
			recordServiceSpanError(bootstrapSpan, err)
			log.Err(err).Msg("Failed to create default tag")
			continue
		}
		tagsCreated++
	}

	log.Debug().Str("issuer", issuer).Str("subject", subject).Msg("creating default locations for OIDC user")
	locsCreated := 0
	for _, loc := range defaultLocations() {
		_, err := svc.repos.Entities.CreateContainer(bootstrapCtx, group.ID, loc)
		if err != nil {
			recordServiceSpanError(bootstrapSpan, err)
			log.Err(err).Msg("Failed to create default location")
			continue
		}
		locsCreated++
	}

	// Ensure both default entity types exist (see RegisterUser): seeding
	// locations only creates the "Location" type, not "Item".
	if err := ensureDefaultEntityTypes(bootstrapCtx, svc.repos, group.ID); err != nil {
		recordServiceSpanError(bootstrapSpan, err)
		bootstrapSpan.End()
		recordServiceSpanError(span, err)
		log.Err(err).Msg("Failed to ensure default entity types")
		return repo.UserOut{}, err
	}

	bootstrapSpan.SetAttributes(
		attribute.Int("tags.created.count", tagsCreated),
		attribute.Int("locations.created.count", locsCreated),
	)
	bootstrapSpan.End()

	return entUser, nil
}

func (svc *UserService) Logout(ctx context.Context, token string) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.Logout",
		trace.WithAttributes(attribute.Int("token.length", len(token))))
	defer span.End()

	hash := hasher.HashToken(token)
	err := svc.repos.AuthTokens.DeleteToken(ctx, hash)
	recordServiceSpanError(span, err)
	return err
}

// LogoutAll revokes every session token for the user, signing them out on all
// devices including the one making the request. It gives a user a way to
// unilaterally invalidate sessions they no longer trust — e.g. after a token is
// leaked or a device is lost — without waiting for the token TTL to elapse.
//
// API keys are deliberate long-lived credentials stored in a separate table and
// are intentionally left untouched; they are managed from the API keys page.
// Returns the number of session tokens revoked.
func (svc *UserService) LogoutAll(ctx context.Context, userID uuid.UUID) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.LogoutAll",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	revoked, err := svc.repos.AuthTokens.DeleteAllByUser(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("logout_all.sessions_revoked", revoked))
	return revoked, nil
}

func (svc *UserService) RenewToken(ctx context.Context, token string) (UserAuthTokenDetail, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.RenewToken",
		trace.WithAttributes(attribute.Int("token.length", len(token))))
	defer span.End()

	hash := hasher.HashToken(token)

	dbToken, err := svc.repos.AuthTokens.GetUserFromToken(ctx, hash)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.String("renew.outcome", "invalid_token"),
		)
		if !ent.IsNotFound(err) {
			recordServiceSpanError(span, err)
		}
		return UserAuthTokenDetail{}, ErrorInvalidToken
	}
	span.SetAttributes(
		attribute.Bool("user.found", true),
		attribute.String("user.id", dbToken.ID.String()),
	)

	out, err := svc.createSessionToken(ctx, dbToken.ID, false)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}

	// Invalidate the just-rotated token so a leaked refresh request can't
	// continue to authenticate alongside the freshly issued one. Done after
	// createSessionToken succeeds — order matters: if the delete ran first and
	// the new-token issuance failed, the caller would be logged out instead of
	// just missing a refresh. Delete failures are non-fatal: the new token is
	// already valid, and the old hash will expire on its own.
	if delErr := svc.repos.AuthTokens.DeleteToken(ctx, hash); delErr != nil {
		recordServiceSpanError(span, delErr)
		log.Warn().Err(delErr).Msg("RenewToken: failed to delete prior session token")
	}
	return out, nil
}

// DeleteSelf deletes the user that is currently logged based of the provided UUID
// There is _NO_ protection against deleting the wrong user, as such this should only
// be used when the identify of the user has been confirmed.
func (svc *UserService) DeleteSelf(ctx context.Context, id uuid.UUID) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.DeleteSelf",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	// The last administrator cannot delete their account while other
	// accounts exist: nobody could manage the instance afterwards. When it is
	// the only account, the next registration becomes administrator again.
	perms, err := svc.repos.Roles.GlobalPermissions(ctx, id)
	if err != nil {
		recordServiceSpanError(span, err)
		return err
	}
	total, err := svc.repos.Users.Count(ctx)
	if err != nil {
		recordServiceSpanError(span, err)
		return err
	}
	if isAdministrator(perms) && total > 1 {
		if err := requireAnotherAdministrator(ctx, svc.repos, id); err != nil {
			return err
		}
	}

	err = svc.repos.Users.Delete(ctx, id)
	recordServiceSpanError(span, err)
	return err
}

func (svc *UserService) ChangePassword(ctx Context, current string, new string) (ok bool) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.UserService.ChangePassword",
		trace.WithAttributes(
			attribute.String("user.id", ctx.UID.String()),
			attribute.Int("password.current.length", len(current)),
			attribute.Int("password.new.length", len(new)),
		))
	defer span.End()
	ctx.Context = spanCtx

	usr, err := svc.repos.Users.GetOneID(ctx, ctx.UID)
	if err != nil {
		recordServiceSpanError(span, err)
		span.SetAttributes(attribute.String("change_password.outcome", "user_not_found"))
		return false
	}

	match, _ := hasher.CheckPasswordHashCtx(spanCtx, current, usr.PasswordHash)
	span.SetAttributes(attribute.Bool("password.current.match", match))
	if !match {
		span.SetAttributes(attribute.String("change_password.outcome", "current_password_incorrect"))
		log.Err(errors.New("current password is incorrect")).Msg("Failed to change password")
		return false
	}

	hashed, err := hasher.HashPasswordCtx(spanCtx, new)
	if err != nil {
		recordServiceSpanError(span, err)
		span.SetAttributes(attribute.String("change_password.outcome", "hash_failed"))
		log.Err(err).Msg("Failed to hash password")
		return false
	}

	err = svc.repos.Users.ChangePassword(ctx.Context, ctx.UID, hashed)
	if err != nil {
		recordServiceSpanError(span, err)
		span.SetAttributes(attribute.String("change_password.outcome", "persist_failed"))
		log.Err(err).Msg("Failed to change password")
		return false
	}

	// Revoke every other session for this user. The current request's token
	// is preserved so the caller stays logged in; every other device, browser,
	// or stolen cookie is invalidated atomically with the password change.
	// If the request was authed via API key (no session token in context),
	// fall back to a full revoke — there's nothing to preserve.
	currentRaw := UseTokenCtx(ctx.Context)
	var revokeErr error
	var revoked int
	if currentRaw != "" {
		revoked, revokeErr = svc.repos.AuthTokens.DeleteAllByUserExceptToken(ctx.Context, ctx.UID, hasher.HashToken(currentRaw))
	} else {
		revoked, revokeErr = svc.repos.AuthTokens.DeleteAllByUser(ctx.Context, ctx.UID)
	}
	if revokeErr != nil {
		// The password is already changed — surface the partial-success state
		// in telemetry but still return success to the caller. The caller's
		// password is updated; other sessions will expire on their own.
		recordServiceSpanError(span, revokeErr)
		span.SetAttributes(attribute.String("change_password.outcome", "revoke_failed"))
		log.Warn().Err(revokeErr).Msg("password changed but failed to revoke other sessions")
	}
	span.SetAttributes(attribute.Int("change_password.sessions_revoked", revoked))

	span.SetAttributes(attribute.String("change_password.outcome", "success"))
	return true
}

func (svc *UserService) GetSettings(ctx context.Context, uid uuid.UUID) (map[string]interface{}, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.GetSettings",
		trace.WithAttributes(attribute.String("user.id", uid.String())))
	defer span.End()

	out, err := svc.repos.Users.GetSettings(ctx, uid)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("settings.keys.count", len(out)))
	return out, nil
}

func (svc *UserService) SetSettings(ctx context.Context, uid uuid.UUID, settings map[string]interface{}) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.SetSettings",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.Int("settings.keys.count", len(settings)),
		))
	defer span.End()

	err := svc.repos.Users.SetSettings(ctx, uid, settings)
	recordServiceSpanError(span, err)
	return err
}

// EnsureUserPassword ensures that the user with the given email has the specified password. If the password does not match, it updates the user's password to the new value.
// WARNING: This method bypasses normal checks, it should only be used for demos and/or superuser level administrative processes.
func (svc *UserService) EnsureUserPassword(ctx context.Context, email, password string) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.EnsureUserPassword",
		trace.WithAttributes(
			attribute.Int("user.email.length", len(email)),
			attribute.Int("password.length", len(password)),
		))
	defer span.End()

	usr, err := svc.repos.Users.GetOneEmailNoEdges(ctx, email)
	if err != nil {
		if !ent.IsNotFound(err) {
			recordServiceSpanError(span, err)
		}
		span.SetAttributes(attribute.String("ensure.outcome", "user_not_found"))
		return err
	}
	span.SetAttributes(attribute.String("user.id", usr.ID.String()))

	match := false
	if usr.PasswordHash != "" {
		match, _ = hasher.CheckPasswordHashCtx(ctx, password, usr.PasswordHash)
	}
	span.SetAttributes(attribute.Bool("password.match", match))
	if !match {
		hash, herr := hasher.HashPasswordCtx(ctx, password)
		if herr != nil {
			recordServiceSpanError(span, herr)
			span.SetAttributes(attribute.String("ensure.outcome", "hash_failed"))
			return herr
		}
		if cerr := svc.repos.Users.ChangePassword(ctx, usr.ID, hash); cerr != nil {
			recordServiceSpanError(span, cerr)
			span.SetAttributes(attribute.String("ensure.outcome", "persist_failed"))
			return cerr
		}
		span.SetAttributes(attribute.String("ensure.outcome", "rehashed"))
		return nil
	}
	span.SetAttributes(attribute.String("ensure.outcome", "noop_match"))
	return nil
}

// ============================================================================
// User API Keys

// CreateAPIKey generates a new static API key for the user. The raw token is
// returned exactly once and must be displayed to the user immediately — only
// the hash is persisted.
func (svc *UserService) CreateAPIKey(ctx context.Context, userID uuid.UUID, in repo.APIKeyCreate) (repo.APIKeyCreatedOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.CreateAPIKey",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.Int("api_key.name.length", len(in.Name)),
			attribute.Bool("api_key.has_expiration", in.ExpiresAt != nil),
		))
	defer span.End()

	expiresAt := in.ExpiresAt
	if expiresAt == nil {
		defaulted := time.Now().Add(defaultAPIKeyTTL)
		expiresAt = &defaulted
	}
	span.SetAttributes(
		attribute.Bool("api_key.expiration.defaulted", in.ExpiresAt == nil),
		attribute.String("api_key.expires_at", expiresAt.Format(time.RFC3339)),
	)

	token := hasher.GenerateAPIKeyCtx(ctx)
	out, err := svc.repos.APIKeys.Create(ctx, userID, in.Name, token.Hash, expiresAt)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.APIKeyCreatedOut{}, err
	}

	span.SetAttributes(attribute.String("api_key.id", out.ID.String()))
	return repo.APIKeyCreatedOut{
		APIKeyOut: out,
		Token:     token.Raw,
	}, nil
}

func (svc *UserService) ListAPIKeys(ctx context.Context, userID uuid.UUID) ([]repo.APIKeyOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.ListAPIKeys",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	out, err := svc.repos.APIKeys.GetByUser(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("api_keys.count", len(out)))
	return out, nil
}

func (svc *UserService) DeleteAPIKey(ctx context.Context, userID, id uuid.UUID) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.DeleteAPIKey",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.String("api_key.id", id.String()),
		))
	defer span.End()

	err := svc.repos.APIKeys.Delete(ctx, userID, id)
	if err != nil && !ent.IsNotFound(err) {
		recordServiceSpanError(span, err)
	}
	return err
}

// ExistsByEmail returns true if a user with the given email exists.
func (svc *UserService) ExistsByEmail(ctx context.Context, email string) bool {
	ctx, span := entityServiceTracer().Start(ctx, "service.UserService.ExistsByEmail",
		trace.WithAttributes(attribute.Int("user.email.length", len(email))))
	defer span.End()

	_, err := svc.repos.Users.GetOneEmailNoEdges(ctx, email)
	exists := err == nil
	span.SetAttributes(attribute.Bool("user.exists", exists))
	return exists
}
