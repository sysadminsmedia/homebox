package services

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passkeychallenge"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var (
	ErrPasskeysDisabled   = errors.New("passkey authentication is disabled")
	ErrPasskeysUninit     = errors.New("passkey authentication is not configured; set HBOX_OPTIONS_HOSTNAME or HBOX_AUTH_PASSKEYS_RP_ID")
	ErrPasskeyAuthFailed  = errors.New("passkey verification failed")
	ErrPasskeyNameTooLong = errors.New("passkey name must be at most 255 characters")
)

const (
	defaultPasskeyName = "Passkey"
	maxPasskeyNameLen  = 255
)

type webauthnUser struct {
	user  repo.UserOut
	creds []webauthn.Credential
}

func (u webauthnUser) WebAuthnID() []byte {
	id := u.user.ID
	return id[:]
}

func (u webauthnUser) WebAuthnName() string {
	return u.user.Email
}

func (u webauthnUser) WebAuthnDisplayName() string {
	return u.user.Name
}

func (u webauthnUser) WebAuthnCredentials() []webauthn.Credential {
	return u.creds
}

type PasskeyService struct {
	repos      *repo.AllRepos
	userSvc    *UserService
	cfg        config.PasskeysConf
	options    config.Options
	oidcCfg    config.OIDCConf
	wa         *webauthn.WebAuthn
	rpID       string
	rpOrigins  []string
	maxPerUser int
	maxTotal   int
}

func NewPasskeyService(
	repos *repo.AllRepos,
	userSvc *UserService,
	cfg config.PasskeysConf,
	options config.Options,
	oidcCfg config.OIDCConf,
) *PasskeyService {
	if cfg.ChallengeTTL <= 0 {
		cfg.ChallengeTTL = 5 * time.Minute
	}
	svc := &PasskeyService{
		repos:      repos,
		userSvc:    userSvc,
		cfg:        cfg,
		options:    options,
		oidcCfg:    oidcCfg,
		maxPerUser: repo.DefaultMaxRegisterChallengesPerUser,
		maxTotal:   repo.DefaultMaxTotalChallenges,
	}

	if !cfg.Enabled {
		return svc
	}

	rpID, displayName, origins, ok := cfg.ResolveRP(options)
	if !ok {
		log.Warn().Msg("passkeys disabled: set HBOX_OPTIONS_HOSTNAME or HBOX_AUTH_PASSKEYS_RP_ID (and HBOX_AUTH_PASSKEYS_RP_ORIGINS if using non-default port or http://localhost)")
		return svc
	}

	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: displayName,
		RPOrigins:     origins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login: webauthn.TimeoutConfig{
				Enforce:    true,
				Timeout:    cfg.ChallengeTTL,
				TimeoutUVD: cfg.ChallengeTTL,
			},
			Registration: webauthn.TimeoutConfig{
				Enforce:    true,
				Timeout:    cfg.ChallengeTTL,
				TimeoutUVD: cfg.ChallengeTTL,
			},
		},
	})
	if err != nil {
		log.Error().Err(err).Msg("failed to initialize WebAuthn relying party")
		return svc
	}

	svc.wa = wa
	svc.rpID = rpID
	svc.rpOrigins = origins
	log.Info().Str("rp_id", rpID).Strs("rp_origins", origins).Msg("passkey authentication initialized")
	return svc
}

// Enabled reports whether passkey login and registration are enabled by policy.
func (s *PasskeyService) Enabled() bool {
	return s.cfg.Enabled && s.options.AllowLocalLogin
}

// Initialized reports whether a valid WebAuthn relying party is configured.
func (s *PasskeyService) Initialized() bool {
	return s.wa != nil
}

// ChallengeTTL returns the configured WebAuthn challenge lifetime.
func (s *PasskeyService) ChallengeTTL() time.Duration {
	return s.cfg.ChallengeTTL
}

// RPOrigins returns the configured WebAuthn RP origins (independent of app CSRF policy).
func (s *PasskeyService) RPOrigins() []string {
	out := make([]string, len(s.rpOrigins))
	copy(out, s.rpOrigins)
	return out
}

func (s *PasskeyService) ensureReady() error {
	if !s.Enabled() {
		return ErrPasskeysDisabled
	}
	if s.wa == nil {
		return ErrPasskeysUninit
	}
	return nil
}

func toWebAuthnCreds(records []repo.PasskeyCredentialRecord) []webauthn.Credential {
	creds := make([]webauthn.Credential, 0, len(records))
	for _, r := range records {
		creds = append(creds, r.ToWebAuthn())
	}
	return creds
}

// BeginRegistration starts a WebAuthn registration ceremony for userID and
// returns an opaque challengeId plus the unwrapped PublicKeyCredentialCreationOptions.
func (s *PasskeyService) BeginRegistration(ctx context.Context, userID uuid.UUID) (string, protocol.PublicKeyCredentialCreationOptions, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.PasskeyService.BeginRegistration",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	if err := s.ensureReady(); err != nil {
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}

	usr, err := s.repos.Users.GetOneID(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}
	records, err := s.repos.Passkeys.ListRecordsByUser(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}

	wu := webauthnUser{user: usr, creds: toWebAuthnCreds(records)}
	exclude := make([]protocol.CredentialDescriptor, 0, len(wu.creds))
	for _, c := range wu.creds {
		exclude = append(exclude, c.Descriptor())
	}

	creation, sessionData, err := s.wa.BeginRegistration(
		wu,
		webauthn.WithExclusions(exclude),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		}),
	)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}

	sdBytes, err := repo.MarshalSessionData(sessionData)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}

	tok := hasher.GenerateTokenCtx(ctx)
	expiresAt := time.Now().Add(s.cfg.ChallengeTTL)
	if err := s.repos.Passkeys.CreateChallenge(
		ctx,
		tok.Hash,
		passkeychallenge.PurposeRegister,
		&userID,
		nil,
		sdBytes,
		expiresAt,
		s.maxPerUser,
		s.maxTotal,
	); err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialCreationOptions{}, err
	}

	return tok.Raw, creation.Response, nil
}

// FinishRegistration atomically claims the challenge, validates the attestation
// response (requiring user verification), and persists the new credential.
func (s *PasskeyService) FinishRegistration(
	ctx context.Context,
	userID uuid.UUID,
	challengeID, name string,
	parsedResp *protocol.ParsedCredentialCreationData,
) (repo.PasskeyOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.PasskeyService.FinishRegistration",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	if err := s.ensureReady(); err != nil {
		return repo.PasskeyOut{}, err
	}
	if strings.TrimSpace(challengeID) == "" {
		return repo.PasskeyOut{}, repo.ErrPasskeyChallengeInvalid
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = defaultPasskeyName
	}
	if len(trimmedName) > maxPasskeyNameLen {
		return repo.PasskeyOut{}, ErrPasskeyNameTooLong
	}

	sdBytes, _, err := s.repos.Passkeys.ClaimChallenge(
		ctx,
		hasher.HashToken(challengeID),
		passkeychallenge.PurposeRegister,
		&userID,
		time.Now(),
	)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.PasskeyOut{}, err
	}

	sessionData, err := repo.UnmarshalSessionData(sdBytes)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.PasskeyOut{}, repo.ErrPasskeyChallengeInvalid
	}

	usr, err := s.repos.Users.GetOneID(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.PasskeyOut{}, err
	}
	records, err := s.repos.Passkeys.ListRecordsByUser(ctx, userID)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.PasskeyOut{}, err
	}

	wu := webauthnUser{user: usr, creds: toWebAuthnCreds(records)}
	cred, err := s.wa.CreateCredential(wu, sessionData, parsedResp)
	if err != nil {
		recordServiceSpanError(span, err)
		log.Warn().Err(err).Str("user_id", userID.String()).Msg("passkey registration verification failed")
		return repo.PasskeyOut{}, fmt.Errorf("%w: %v", ErrPasskeyAuthFailed, err)
	}

	out, err := s.repos.Passkeys.CreateCredential(ctx, userID, trimmedName, *cred)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.PasskeyOut{}, err
	}
	span.SetAttributes(attribute.String("passkey.id", out.ID.String()))
	return out, nil
}

// BeginLogin starts a discoverable passkey login ceremony bound to bindingHash.
func (s *PasskeyService) BeginLogin(ctx context.Context, bindingHash []byte) (string, protocol.PublicKeyCredentialRequestOptions, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.PasskeyService.BeginLogin")
	defer span.End()

	if err := s.ensureReady(); err != nil {
		return "", protocol.PublicKeyCredentialRequestOptions{}, err
	}
	if len(bindingHash) == 0 {
		return "", protocol.PublicKeyCredentialRequestOptions{}, ErrPasskeyAuthFailed
	}

	assertion, sessionData, err := s.wa.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationRequired),
	)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialRequestOptions{}, err
	}

	sdBytes, err := repo.MarshalSessionData(sessionData)
	if err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialRequestOptions{}, err
	}

	tok := hasher.GenerateTokenCtx(ctx)
	expiresAt := time.Now().Add(s.cfg.ChallengeTTL)
	if err := s.repos.Passkeys.CreateChallenge(
		ctx,
		tok.Hash,
		passkeychallenge.PurposeLogin,
		nil,
		bindingHash,
		sdBytes,
		expiresAt,
		s.maxPerUser,
		s.maxTotal,
	); err != nil {
		recordServiceSpanError(span, err)
		return "", protocol.PublicKeyCredentialRequestOptions{}, err
	}

	return tok.Raw, assertion.Response, nil
}

// FinishLogin atomically claims and deletes the login challenge, verifies the
// browser binding cookie hash, validates the discoverable assertion (requiring
// user verification), updates credential metadata monotonically, and issues
// Homebox session cookies/tokens.
func (s *PasskeyService) FinishLogin(
	ctx context.Context,
	challengeID string,
	bindingHash []byte,
	stayLoggedIn bool,
	parsedResp *protocol.ParsedCredentialAssertionData,
) (UserAuthTokenDetail, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.PasskeyService.FinishLogin",
		trace.WithAttributes(attribute.Bool("session.extended", stayLoggedIn)))
	defer span.End()

	if err := s.ensureReady(); err != nil {
		return UserAuthTokenDetail{}, err
	}
	if strings.TrimSpace(challengeID) == "" || len(bindingHash) == 0 {
		return UserAuthTokenDetail{}, ErrPasskeyAuthFailed
	}

	sdBytes, storedBindHash, err := s.repos.Passkeys.ClaimChallenge(
		ctx,
		hasher.HashToken(challengeID),
		passkeychallenge.PurposeLogin,
		nil,
		time.Now(),
	)
	if err != nil {
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, err
	}

	if len(storedBindHash) == 0 || !hmac.Equal(storedBindHash, bindingHash) {
		span.SetAttributes(attribute.String("passkey.outcome", "binding_mismatch"))
		return UserAuthTokenDetail{}, ErrPasskeyAuthFailed
	}

	sessionData, err := repo.UnmarshalSessionData(sdBytes)
	if err != nil {
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, repo.ErrPasskeyChallengeInvalid
	}

	var matchedRecord *repo.PasskeyCredentialRecord
	var matchedUserID uuid.UUID

	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		uid, parseErr := uuid.FromBytes(userHandle)
		if parseErr != nil {
			return nil, ErrPasskeyAuthFailed
		}
		usr, uErr := s.repos.Users.GetOneID(ctx, uid)
		if uErr != nil {
			return nil, ErrPasskeyAuthFailed
		}
		records, rErr := s.repos.Passkeys.ListRecordsByUser(ctx, uid)
		if rErr != nil {
			return nil, ErrPasskeyAuthFailed
		}
		for i := range records {
			if hmac.Equal(records[i].CredentialID, rawID) {
				rec := records[i]
				matchedRecord = &rec
				matchedUserID = uid
				break
			}
		}
		if matchedRecord == nil {
			return nil, ErrPasskeyAuthFailed
		}
		return webauthnUser{user: usr, creds: toWebAuthnCreds(records)}, nil
	}

	_, cred, err := s.wa.ValidatePasskeyLogin(handler, sessionData, parsedResp)
	if err != nil || matchedRecord == nil {
		if err != nil {
			recordServiceSpanError(span, err)
		}
		span.SetAttributes(attribute.String("passkey.outcome", "verify_failed"))
		log.Warn().Err(err).Msg("passkey login verification failed")
		return UserAuthTokenDetail{}, ErrPasskeyAuthFailed
	}

	if cred.Authenticator.CloneWarning {
		log.Warn().
			Str("user_id", matchedUserID.String()).
			Str("passkey_id", matchedRecord.ID.String()).
			Uint32("stored_sign_count", matchedRecord.SignCount).
			Uint32("received_sign_count", cred.Authenticator.SignCount).
			Msg("passkey sign count anomaly detected (possible cloned authenticator)")
	}

	if err := s.repos.Passkeys.UpdateAfterLogin(
		ctx,
		matchedRecord.ID,
		cred.Authenticator.SignCount,
		cred.Flags.BackupEligible,
		cred.Flags.BackupState,
		cred.Authenticator.CloneWarning,
		cred.Flags.UserPresent,
		cred.Flags.UserVerified,
		time.Now(),
	); err != nil {
		recordServiceSpanError(span, err)
		return UserAuthTokenDetail{}, ErrPasskeyAuthFailed
	}

	span.SetAttributes(
		attribute.String("passkey.outcome", "success"),
		attribute.String("user.id", matchedUserID.String()),
		attribute.String("passkey.id", matchedRecord.ID.String()),
	)
	return s.userSvc.createSessionToken(ctx, matchedUserID, stayLoggedIn)
}

func (s *PasskeyService) List(ctx context.Context, userID uuid.UUID) ([]repo.PasskeyOut, error) {
	return s.repos.Passkeys.ListByUser(ctx, userID)
}

// Delete removes a passkey inside a DB-serialized check against live auth
// fields and remaining credentials.
func (s *PasskeyService) Delete(ctx context.Context, userID, passkeyID uuid.UUID, oidcInitialized bool) error {
	return s.repos.Passkeys.DeleteIfHasOtherMethod(
		ctx,
		userID,
		passkeyID,
		s.options.AllowLocalLogin,
		s.oidcCfg.Enabled && oidcInitialized,
		s.oidcCfg.IssuerURL,
	)
}
