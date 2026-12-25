package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passkeychallenge"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passkeycredential"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const (
	// DefaultMaxTotalChallenges bounds total retained rows in passkey_challenges
	// even if auth rate limiting is disabled.
	DefaultMaxTotalChallenges = 10_000
	// DefaultMaxRegisterChallengesPerUser bounds active registration challenges
	// held simultaneously by a single authenticated user.
	DefaultMaxRegisterChallengesPerUser = 10
)

var (
	// ErrPasskeyLastSignInMethod is returned when deleting a passkey would leave
	// the account with no usable sign-in method while local login is enabled.
	ErrPasskeyLastSignInMethod = errors.New("cannot delete your last sign-in method")
	// ErrPasskeyChallengeCapacityExceeded is returned when passkey_challenges is
	// at its hard retained-row or per-user limit.
	ErrPasskeyChallengeCapacityExceeded = errors.New("passkey challenge capacity exceeded")
	// ErrPasskeyChallengeInvalid is returned when a challenge token is missing,
	// expired, mismatched on purpose/ownership, or already claimed.
	ErrPasskeyChallengeInvalid = errors.New("passkey challenge is invalid or expired")
)

type PasskeyRepository struct {
	db       *ent.Client
	sqliteMu sync.Mutex
	mapper   MapFunc[*ent.PasskeyCredential, PasskeyOut]
}

func NewPasskeyRepository(db *ent.Client) *PasskeyRepository {
	return &PasskeyRepository{
		db: db,
		mapper: func(c *ent.PasskeyCredential) PasskeyOut {
			return PasskeyOut{
				ID:             c.ID,
				UserID:         c.UserID,
				Name:           c.Name,
				BackupEligible: c.BackupEligible,
				BackupState:    c.BackupState,
				CloneWarning:   c.CloneWarning,
				Attachment:     c.Attachment,
				CreatedAt:      c.CreatedAt,
				LastUsedAt:     c.LastUsedAt,
			}
		},
	}
}

type (
	// PasskeyOut is the safe user-facing metadata for a registered passkey.
	// Public key bytes and raw credential IDs are never exposed.
	PasskeyOut struct {
		ID             uuid.UUID  `json:"id"`
		UserID         uuid.UUID  `json:"userId"`
		Name           string     `json:"name"`
		BackupEligible bool       `json:"backupEligible"`
		BackupState    bool       `json:"backupState"`
		CloneWarning   bool       `json:"cloneWarning"`
		Attachment     string     `json:"attachment"`
		CreatedAt      time.Time  `json:"createdAt"`
		LastUsedAt     *time.Time `json:"lastUsedAt"     extensions:"x-nullable"`
	}

	// PasskeyCredentialRecord contains the full cryptographic record needed to
	// construct a webauthn.Credential for verification ceremonies.
	PasskeyCredentialRecord struct {
		ID              uuid.UUID
		UserID          uuid.UUID
		Name            string
		CredentialID    []byte
		PublicKey       []byte
		AttestationType string
		Transports      []string
		AAGUID          []byte
		SignCount       uint32
		CloneWarning    bool
		UserPresent     bool
		UserVerified    bool
		BackupEligible  bool
		BackupState     bool
		Attachment      string
	}
)

// ToWebAuthn converts the stored record into a webauthn.Credential.
func (rec PasskeyCredentialRecord) ToWebAuthn() webauthn.Credential {
	transports := make([]protocol.AuthenticatorTransport, 0, len(rec.Transports))
	for _, t := range rec.Transports {
		transports = append(transports, protocol.AuthenticatorTransport(t))
	}
	return webauthn.Credential{
		ID:              rec.CredentialID,
		PublicKey:       rec.PublicKey,
		AttestationType: rec.AttestationType,
		Transport:       transports,
		Flags: webauthn.CredentialFlags{
			UserPresent:    rec.UserPresent,
			UserVerified:   rec.UserVerified,
			BackupEligible: rec.BackupEligible,
			BackupState:    rec.BackupState,
		},
		Authenticator: webauthn.Authenticator{
			AAGUID:       rec.AAGUID,
			SignCount:    rec.SignCount,
			CloneWarning: rec.CloneWarning,
			Attachment:   protocol.AuthenticatorAttachment(rec.Attachment),
		},
	}
}

func (r *PasskeyRepository) isPostgres() bool {
	return r.db.Dialect() == dialect.Postgres
}

// CreateCredential persists a newly registered WebAuthn credential.
func (r *PasskeyRepository) CreateCredential(ctx context.Context, userID uuid.UUID, name string, cred webauthn.Credential) (PasskeyOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.CreateCredential",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}

	row, err := r.db.PasskeyCredential.Create().
		SetUserID(userID).
		SetName(name).
		SetCredentialID(cred.ID).
		SetPublicKey(cred.PublicKey).
		SetAttestationType(cred.AttestationType).
		SetTransports(transports).
		SetAaguid(cred.Authenticator.AAGUID).
		SetSignCount(cred.Authenticator.SignCount).
		SetCloneWarning(cred.Authenticator.CloneWarning).
		SetUserPresent(cred.Flags.UserPresent).
		SetUserVerified(cred.Flags.UserVerified).
		SetBackupEligible(cred.Flags.BackupEligible).
		SetBackupState(cred.Flags.BackupState).
		SetAttachment(string(cred.Authenticator.Attachment)).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return PasskeyOut{}, err
	}
	span.SetAttributes(attribute.String("passkey.id", row.ID.String()))
	return r.mapper.Map(row), nil
}

// ListByUser returns user-facing passkey metadata ordered newest-first.
func (r *PasskeyRepository) ListByUser(ctx context.Context, userID uuid.UUID) ([]PasskeyOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.ListByUser",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	rows, err := r.db.PasskeyCredential.Query().
		Where(passkeycredential.UserID(userID)).
		Order(ent.Desc(passkeycredential.FieldCreatedAt)).
		All(ctx)
	out, err := r.mapper.MapEachErr(rows, err)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	return out, nil
}

// ListRecordsByUser returns full credential records for WebAuthn verification.
func (r *PasskeyRepository) ListRecordsByUser(ctx context.Context, userID uuid.UUID) ([]PasskeyCredentialRecord, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.ListRecordsByUser",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	rows, err := r.db.PasskeyCredential.Query().
		Where(passkeycredential.UserID(userID)).
		All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	out := make([]PasskeyCredentialRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, PasskeyCredentialRecord{
			ID:              row.ID,
			UserID:          row.UserID,
			Name:            row.Name,
			CredentialID:    row.CredentialID,
			PublicKey:       row.PublicKey,
			AttestationType: row.AttestationType,
			Transports:      row.Transports,
			AAGUID:          row.Aaguid,
			SignCount:       row.SignCount,
			CloneWarning:    row.CloneWarning,
			UserPresent:     row.UserPresent,
			UserVerified:    row.UserVerified,
			BackupEligible:  row.BackupEligible,
			BackupState:     row.BackupState,
			Attachment:      row.Attachment,
		})
	}
	return out, nil
}

// UpdateAfterLogin monotonically advances sign_count (never regressing on
// concurrent logins), ORs clone_warning, updates backup/verification flags and
// last_used_at. Returns ent.NotFoundError if the credential was deleted.
func (r *PasskeyRepository) UpdateAfterLogin(
	ctx context.Context,
	id uuid.UUID,
	signCount uint32,
	backupEligible, backupState, cloneWarning, userPresent, userVerified bool,
	at time.Time,
) error {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.UpdateAfterLogin",
		trace.WithAttributes(attribute.String("passkey.id", id.String())))
	defer span.End()

	var q string
	if r.isPostgres() {
		q = `UPDATE passkey_credentials
			SET sign_count = CASE WHEN $1 > sign_count THEN $1 ELSE sign_count END,
				backup_eligible = $2,
				backup_state = $3,
				clone_warning = (clone_warning OR $4),
				user_present = $5,
				user_verified = $6,
				last_used_at = $7,
				updated_at = $7
			WHERE id = $8`
	} else {
		q = `UPDATE passkey_credentials
			SET sign_count = CASE WHEN ? > sign_count THEN ? ELSE sign_count END,
				backup_eligible = ?,
				backup_state = ?,
				clone_warning = (clone_warning OR ?),
				user_present = ?,
				user_verified = ?,
				last_used_at = ?,
				updated_at = ?
			WHERE id = ?`
	}

	at = at.UTC()
	var res sql.Result
	var err error
	if r.isPostgres() {
		res, err = r.db.Sql().ExecContext(ctx, q, int64(signCount), backupEligible, backupState, cloneWarning, userPresent, userVerified, at, id)
	} else {
		res, err = r.db.Sql().ExecContext(ctx, q, int64(signCount), int64(signCount), backupEligible, backupState, cloneWarning, userPresent, userVerified, at, at, id.String())
	}
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if affected == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// DeleteIfHasOtherMethod atomically locks the user row, reads the user's live
// authentication fields and remaining passkey count inside the same
// transaction, and deletes the passkey only when another usable sign-in method
// remains (or when allowLocalLogin is false, so admins disabling local login
// never block credential cleanup).
func (r *PasskeyRepository) DeleteIfHasOtherMethod(
	ctx context.Context,
	userID, passkeyID uuid.UUID,
	allowLocalLogin, oidcAvailable bool,
	oidcIssuer string,
) error {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.DeleteIfHasOtherMethod",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.String("passkey.id", passkeyID.String()),
		))
	defer span.End()

	sqlDB := r.db.Sql()
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Acquire a per-user lock before reading auth fields or passkey counts so
	// concurrent deletions of the final two credentials cannot both commit.
	var (
		pwNull   sql.NullString
		issNull  sql.NullString
		subNull  sql.NullString
		count    int
		targetID string
	)

	if r.isPostgres() {
		err = tx.QueryRowContext(ctx,
			`SELECT password, oidc_issuer, oidc_subject FROM users WHERE id = $1 FOR UPDATE`,
			userID,
		).Scan(&pwNull, &issNull, &subNull)
		if errors.Is(err, sql.ErrNoRows) {
			return &ent.NotFoundError{}
		}
		if err != nil {
			recordSpanError(span, err)
			return err
		}

		err = tx.QueryRowContext(ctx,
			`SELECT id::text FROM passkey_credentials WHERE user_id = $1 AND id = $2`,
			userID, passkeyID,
		).Scan(&targetID)
		if errors.Is(err, sql.ErrNoRows) {
			return &ent.NotFoundError{}
		}
		if err != nil {
			recordSpanError(span, err)
			return err
		}

		if err = tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM passkey_credentials WHERE user_id = $1`,
			userID,
		).Scan(&count); err != nil {
			recordSpanError(span, err)
			return err
		}
	} else {
		// Upgrade SQLite transaction to a write lock immediately.
		if _, err = tx.ExecContext(ctx,
			`UPDATE users SET updated_at = updated_at WHERE id = ?`,
			userID.String(),
		); err != nil {
			recordSpanError(span, err)
			return err
		}

		err = tx.QueryRowContext(ctx,
			`SELECT password, oidc_issuer, oidc_subject FROM users WHERE id = ?`,
			userID.String(),
		).Scan(&pwNull, &issNull, &subNull)
		if errors.Is(err, sql.ErrNoRows) {
			return &ent.NotFoundError{}
		}
		if err != nil {
			recordSpanError(span, err)
			return err
		}

		err = tx.QueryRowContext(ctx,
			`SELECT id FROM passkey_credentials WHERE user_id = ? AND id = ?`,
			userID.String(), passkeyID.String(),
		).Scan(&targetID)
		if errors.Is(err, sql.ErrNoRows) {
			return &ent.NotFoundError{}
		}
		if err != nil {
			recordSpanError(span, err)
			return err
		}

		if err = tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM passkey_credentials WHERE user_id = ?`,
			userID.String(),
		).Scan(&count); err != nil {
			recordSpanError(span, err)
			return err
		}
	}

	if allowLocalLogin {
		hasUsablePassword := pwNull.Valid && pwNull.String != ""
		hasUsableOIDC := oidcAvailable &&
			oidcIssuer != "" &&
			issNull.Valid && subNull.Valid &&
			issNull.String == oidcIssuer && subNull.String != ""
		if !hasUsablePassword && !hasUsableOIDC && count <= 1 {
			return ErrPasskeyLastSignInMethod
		}
	}

	var res sql.Result
	if r.isPostgres() {
		res, err = tx.ExecContext(ctx,
			`DELETE FROM passkey_credentials WHERE user_id = $1 AND id = $2`,
			userID, passkeyID,
		)
	} else {
		res, err = tx.ExecContext(ctx,
			`DELETE FROM passkey_credentials WHERE user_id = ? AND id = ?`,
			userID.String(), passkeyID.String(),
		)
	}
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if affected == 0 {
		return &ent.NotFoundError{}
	}

	if err := tx.Commit(); err != nil {
		recordSpanError(span, err)
		return err
	}
	return nil
}

// CreateChallenge stores a single-use WebAuthn challenge inside a DB-serialized
// admission check enforcing both a hard total retained-row cap and (for
// registration) a per-user cap.
func (r *PasskeyRepository) CreateChallenge(
	ctx context.Context,
	tokenHash []byte,
	purpose passkeychallenge.Purpose,
	userID *uuid.UUID,
	bindingHash, sessionData []byte,
	expiresAt time.Time,
	maxPerUser, maxTotal int,
) error {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.CreateChallenge",
		trace.WithAttributes(attribute.String("passkey.purpose", string(purpose))))
	defer span.End()

	if maxTotal <= 0 {
		maxTotal = DefaultMaxTotalChallenges
	}
	if maxPerUser <= 0 {
		maxPerUser = DefaultMaxRegisterChallengesPerUser
	}

	now := time.Now().UTC()
	expiresAt = expiresAt.UTC()

	// Use a dedicated execer abstraction so SQLite can run BEGIN IMMEDIATE on a
	// pinned *sql.Conn while Postgres uses BeginTx + pg_advisory_xact_lock.
	type sqlExecQuerier interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	var dbq sqlExecQuerier
	var commit func() error
	var rollback func()

	if r.isPostgres() {
		tx, err := r.db.Sql().BeginTx(ctx, nil)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('homebox_passkey_challenge'))`); err != nil {
			_ = tx.Rollback()
			recordSpanError(span, err)
			return err
		}
		dbq = tx
		commit = tx.Commit
		rollback = func() { _ = tx.Rollback() }
	} else {
		r.sqliteMu.Lock()
		defer r.sqliteMu.Unlock()
		conn, err := r.db.Sql().Conn(ctx)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		if _, err = conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
			_ = conn.Close()
			recordSpanError(span, err)
			return err
		}
		dbq = conn
		committed := false
		commit = func() error {
			_, cErr := conn.ExecContext(ctx, `COMMIT`)
			if cErr == nil {
				committed = true
			}
			_ = conn.Close()
			return cErr
		}
		rollback = func() {
			if !committed {
				_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
				_ = conn.Close()
			}
		}
	}
	defer rollback()

	var total int
	var err error
	if err = dbq.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkey_challenges`).Scan(&total); err != nil {
		recordSpanError(span, err)
		return err
	}
	if total >= maxTotal {
		if r.isPostgres() {
			if _, err = dbq.ExecContext(ctx,
				`DELETE FROM passkey_challenges WHERE id IN (SELECT id FROM passkey_challenges WHERE expires_at <= $1 LIMIT 500)`,
				now,
			); err != nil {
				recordSpanError(span, err)
				return err
			}
		} else {
			if _, err = dbq.ExecContext(ctx,
				`DELETE FROM passkey_challenges WHERE id IN (SELECT id FROM passkey_challenges WHERE expires_at <= ? LIMIT 500)`,
				now,
			); err != nil {
				recordSpanError(span, err)
				return err
			}
		}
		if err = dbq.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkey_challenges`).Scan(&total); err != nil {
			recordSpanError(span, err)
			return err
		}
		if total >= maxTotal {
			return ErrPasskeyChallengeCapacityExceeded
		}
	}

	if purpose == passkeychallenge.PurposeRegister && userID != nil {
		var userCount int
		if r.isPostgres() {
			err = dbq.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM passkey_challenges WHERE user_id = $1 AND purpose = $2 AND expires_at > $3`,
				*userID, string(purpose), now,
			).Scan(&userCount)
		} else {
			err = dbq.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM passkey_challenges WHERE user_id = ? AND purpose = ? AND expires_at > ?`,
				userID.String(), string(purpose), now,
			).Scan(&userCount)
		}
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		if userCount >= maxPerUser {
			return ErrPasskeyChallengeCapacityExceeded
		}
	}

	id := uuid.New()
	var userArg any
	if userID != nil {
		if r.isPostgres() {
			userArg = *userID
		} else {
			userArg = userID.String()
		}
	}

	if r.isPostgres() {
		_, err = dbq.ExecContext(ctx,
			`INSERT INTO passkey_challenges (id, created_at, updated_at, token, purpose, user_id, binding_hash, session_data, expires_at)
			 VALUES ($1, $2, $2, $3, $4, $5, $6, $7, $8)`,
			id, now, tokenHash, string(purpose), userArg, bindingHash, sessionData, expiresAt,
		)
	} else {
		_, err = dbq.ExecContext(ctx,
			`INSERT INTO passkey_challenges (id, created_at, updated_at, token, purpose, user_id, binding_hash, session_data, expires_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id.String(), now, now, tokenHash, string(purpose), userArg, bindingHash, sessionData, expiresAt,
		)
	}
	if err != nil {
		recordSpanError(span, err)
		return err
	}

	if err := commit(); err != nil {
		recordSpanError(span, err)
		return err
	}
	return nil
}

// ClaimChallenge atomically deletes the matching unexpired challenge row and
// returns its session_data and optional binding_hash. Because the row is
// deleted on claim, replay always fails and retained rows stay bounded.
func (r *PasskeyRepository) ClaimChallenge(
	ctx context.Context,
	tokenHash []byte,
	purpose passkeychallenge.Purpose,
	expectedUserID *uuid.UUID,
	now time.Time,
) (sessionData []byte, bindingHash []byte, err error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.ClaimChallenge",
		trace.WithAttributes(attribute.String("passkey.purpose", string(purpose))))
	defer span.End()

	now = now.UTC()
	var row *sql.Row
	if r.isPostgres() {
		if purpose == passkeychallenge.PurposeRegister {
			if expectedUserID == nil {
				return nil, nil, ErrPasskeyChallengeInvalid
			}
			row = r.db.Sql().QueryRowContext(ctx,
				`DELETE FROM passkey_challenges
				 WHERE token = $1 AND purpose = $2 AND user_id = $3 AND expires_at > $4
				 RETURNING session_data, binding_hash`,
				tokenHash, string(purpose), *expectedUserID, now,
			)
		} else {
			row = r.db.Sql().QueryRowContext(ctx,
				`DELETE FROM passkey_challenges
				 WHERE token = $1 AND purpose = $2 AND user_id IS NULL AND expires_at > $3
				 RETURNING session_data, binding_hash`,
				tokenHash, string(purpose), now,
			)
		}
	} else {
		if purpose == passkeychallenge.PurposeRegister {
			if expectedUserID == nil {
				return nil, nil, ErrPasskeyChallengeInvalid
			}
			row = r.db.Sql().QueryRowContext(ctx,
				`DELETE FROM passkey_challenges
				 WHERE token = ? AND purpose = ? AND user_id = ? AND expires_at > ?
				 RETURNING session_data, binding_hash`,
				tokenHash, string(purpose), expectedUserID.String(), now,
			)
		} else {
			row = r.db.Sql().QueryRowContext(ctx,
				`DELETE FROM passkey_challenges
				 WHERE token = ? AND purpose = ? AND user_id IS NULL AND expires_at > ?
				 RETURNING session_data, binding_hash`,
				tokenHash, string(purpose), now,
			)
		}
	}

	if err = row.Scan(&sessionData, &bindingHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrPasskeyChallengeInvalid
		}
		recordSpanError(span, err)
		return nil, nil, err
	}
	return sessionData, bindingHash, nil
}

// PurgeExpiredChallenges deletes abandoned expired challenges in bounded
// batches (up to batchLimit * maxBatches rows per invocation).
func (r *PasskeyRepository) PurgeExpiredChallenges(ctx context.Context, batchLimit, maxBatches int) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasskeyRepository.PurgeExpiredChallenges")
	defer span.End()

	if batchLimit <= 0 {
		batchLimit = 500
	}
	if maxBatches <= 0 {
		maxBatches = 20
	}

	now := time.Now().UTC()
	total := 0
	var q string
	if r.isPostgres() {
		q = `DELETE FROM passkey_challenges WHERE id IN (SELECT id FROM passkey_challenges WHERE expires_at <= $1 LIMIT $2)`
	} else {
		q = `DELETE FROM passkey_challenges WHERE id IN (SELECT id FROM passkey_challenges WHERE expires_at <= ? LIMIT ?)`
	}

	for range maxBatches {
		res, err := r.db.Sql().ExecContext(ctx, q, now, batchLimit)
		if err != nil {
			recordSpanError(span, err)
			return total, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			recordSpanError(span, err)
			return total, err
		}
		total += int(affected)
		if int(affected) < batchLimit {
			break
		}
	}
	span.SetAttributes(attribute.Int("passkey_challenges.purged.count", total))
	return total, nil
}

// MarshalSessionData encodes webauthn.SessionData for storage.
func MarshalSessionData(sd *webauthn.SessionData) ([]byte, error) {
	return json.Marshal(sd)
}

// UnmarshalSessionData decodes stored webauthn.SessionData bytes.
func UnmarshalSessionData(raw []byte) (webauthn.SessionData, error) {
	var sd webauthn.SessionData
	err := json.Unmarshal(raw, &sd)
	return sd, err
}
