package repo

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passkeychallenge"
)

func openConcurrentPasskeyTestDB(t *testing.T) (*ent.Client, *PasskeyRepository, *UserRepository, uuid.UUID) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "passkeys.db")
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite", dbPath)
	client, err := ent.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(context.Background()))

	grp, err := client.Group.Create().SetName("Test").Save(context.Background())
	require.NoError(t, err)

	return client, NewPasskeyRepository(client), &UserRepository{db: client}, grp.ID
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func TestPasskeyChallenge_AtomicDeleteOnClaimAndGuards(t *testing.T) {
	ctx := context.Background()
	_, pr, ur, gid := openConcurrentPasskeyTestDB(t)

	alice, err := ur.Create(ctx, UserCreate{Name: "Alice", Email: "alice-pk@example.com", DefaultGroupID: gid})
	require.NoError(t, err)
	bob, err := ur.Create(ctx, UserCreate{Name: "Bob", Email: "bob-pk@example.com", DefaultGroupID: gid})
	require.NoError(t, err)

	// Registration challenge bound to Alice cannot be claimed by Bob or as login.
	regTok := randomBytes(t, 32)
	require.NoError(t, pr.CreateChallenge(ctx, regTok, passkeychallenge.PurposeRegister, &alice.ID, nil, []byte(`{"r":1}`), time.Now().Add(time.Minute), 10, 100))

	_, _, err = pr.ClaimChallenge(ctx, regTok, passkeychallenge.PurposeRegister, &bob.ID, time.Now())
	require.ErrorIs(t, err, ErrPasskeyChallengeInvalid)
	_, _, err = pr.ClaimChallenge(ctx, regTok, passkeychallenge.PurposeLogin, nil, time.Now())
	require.ErrorIs(t, err, ErrPasskeyChallengeInvalid)

	// Concurrent claim by Alice: exactly one succeeds.
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sd, _, cErr := pr.ClaimChallenge(ctx, regTok, passkeychallenge.PurposeRegister, &alice.ID, time.Now())
			if cErr == nil && string(sd) == `{"r":1}` {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())

	// Second claim (replay) fails because row was deleted on claim.
	_, _, err = pr.ClaimChallenge(ctx, regTok, passkeychallenge.PurposeRegister, &alice.ID, time.Now())
	require.ErrorIs(t, err, ErrPasskeyChallengeInvalid)

	// Anonymous login challenge (user_id NULL) returns binding hash.
	loginTok := randomBytes(t, 32)
	bindHash := randomBytes(t, 32)
	require.NoError(t, pr.CreateChallenge(ctx, loginTok, passkeychallenge.PurposeLogin, nil, bindHash, []byte(`{"l":1}`), time.Now().Add(time.Minute), 10, 100))
	_, gotBind, err := pr.ClaimChallenge(ctx, loginTok, passkeychallenge.PurposeLogin, nil, time.Now())
	require.NoError(t, err)
	assert.Equal(t, bindHash, gotBind)

	// Expired challenge fails claim.
	expTok := randomBytes(t, 32)
	require.NoError(t, pr.CreateChallenge(ctx, expTok, passkeychallenge.PurposeLogin, nil, bindHash, []byte(`{}`), time.Now().Add(-time.Second), 10, 100))
	_, _, err = pr.ClaimChallenge(ctx, expTok, passkeychallenge.PurposeLogin, nil, time.Now())
	require.ErrorIs(t, err, ErrPasskeyChallengeInvalid)
}

func TestPasskeyChallenge_HardCapConcurrentAdmissionAndPurge(t *testing.T) {
	ctx := context.Background()
	client, pr, ur, gid := openConcurrentPasskeyTestDB(t)

	usr, err := ur.Create(ctx, UserCreate{Name: "Cap User", Email: "cap-pk@example.com", DefaultGroupID: gid})
	require.NoError(t, err)

	// Concurrent admission against hard total retained-row cap of 5.
	var admitted, capExceeded, otherErr atomic.Int32
	var wg sync.WaitGroup
	tokens := make([][]byte, 20)
	binds := make([][]byte, 20)
	for i := range tokens {
		tokens[i] = randomBytes(t, 32)
		binds[i] = randomBytes(t, 32)
	}
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := pr.CreateChallenge(ctx, tokens[idx], passkeychallenge.PurposeLogin, nil, binds[idx], []byte(`{}`), time.Now().Add(time.Minute), 10, 5)
			switch {
			case err == nil:
				admitted.Add(1)
			case errors.Is(err, ErrPasskeyChallengeCapacityExceeded):
				capExceeded.Add(1)
			default:
				otherErr.Add(1)
			}
		}(i)
	}
	wg.Wait()
	assert.EqualValues(t, 5, admitted.Load())
	assert.EqualValues(t, 15, capExceeded.Load())
	assert.EqualValues(t, 0, otherErr.Load())

	// Concurrent admissions below maxTotal must all succeed without SQLITE_BUSY.
	var belowOK atomic.Int32
	belowTokens := make([][]byte, 10)
	belowBinds := make([][]byte, 10)
	for i := range belowTokens {
		belowTokens[i] = randomBytes(t, 32)
		belowBinds[i] = randomBytes(t, 32)
	}
	for i := range 10 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := pr.CreateChallenge(ctx, belowTokens[idx], passkeychallenge.PurposeLogin, nil, belowBinds[idx], []byte(`{}`), time.Now().Add(time.Minute), 10, 100); err == nil {
				belowOK.Add(1)
			}
		}(i)
	}
	wg.Wait()
	assert.EqualValues(t, 10, belowOK.Load())

	count, err := client.PasskeyChallenge.Query().Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 15, count)

	// Per-user cap blocks excess registration challenges.
	for range 2 {
		require.NoError(t, pr.CreateChallenge(ctx, randomBytes(t, 32), passkeychallenge.PurposeRegister, &usr.ID, nil, []byte(`{}`), time.Now().Add(time.Minute), 2, 100))
	}
	err = pr.CreateChallenge(ctx, randomBytes(t, 32), passkeychallenge.PurposeRegister, &usr.ID, nil, []byte(`{}`), time.Now().Add(time.Minute), 2, 100)
	require.ErrorIs(t, err, ErrPasskeyChallengeCapacityExceeded)

	// Sustained begin+claim stays bounded because claim deletes the row.
	for range 25 {
		tok := randomBytes(t, 32)
		require.NoError(t, pr.CreateChallenge(ctx, tok, passkeychallenge.PurposeLogin, nil, randomBytes(t, 32), []byte(`{}`), time.Now().Add(time.Minute), 2, 20))
		_, _, err = pr.ClaimChallenge(ctx, tok, passkeychallenge.PurposeLogin, nil, time.Now())
		require.NoError(t, err)
	}

	// Backlog multi-batch purge drains expired rows cleanly.
	for range 12 {
		require.NoError(t, pr.CreateChallenge(ctx, randomBytes(t, 32), passkeychallenge.PurposeLogin, nil, randomBytes(t, 32), []byte(`{}`), time.Now().Add(-time.Minute), 10, 100))
	}
	purged, err := pr.PurgeExpiredChallenges(ctx, 5, 10)
	require.NoError(t, err)
	assert.Equal(t, 12, purged)
}

func TestPasskeyCredential_MonotonicCounterAndDeletionDuringLogin(t *testing.T) {
	ctx := context.Background()
	_, pr, ur, gid := openConcurrentPasskeyTestDB(t)

	usr, err := ur.Create(ctx, UserCreate{Name: "Mono", Email: "mono-pk@example.com", DefaultGroupID: gid})
	require.NoError(t, err)

	out, err := pr.CreateCredential(ctx, usr.ID, "Key", webauthn.Credential{
		ID:            randomBytes(t, 16),
		PublicKey:     randomBytes(t, 32),
		Authenticator: webauthn.Authenticator{SignCount: 5},
	})
	require.NoError(t, err)

	// Lower sign count must not regress stored sign_count; clone_warning sticks.
	require.NoError(t, pr.UpdateAfterLogin(ctx, out.ID, 2, true, true, true, true, true, time.Now()))
	recs, err := pr.ListRecordsByUser(ctx, usr.ID)
	require.NoError(t, err)
	require.Len(t, recs, 1)
	assert.Equal(t, uint32(5), recs[0].SignCount)
	assert.True(t, recs[0].CloneWarning)
	assert.True(t, recs[0].BackupState)

	// Higher sign count advances; false clone_warning does not clear true.
	require.NoError(t, pr.UpdateAfterLogin(ctx, out.ID, 9, true, true, false, true, true, time.Now()))
	recs, err = pr.ListRecordsByUser(ctx, usr.ID)
	require.NoError(t, err)
	assert.Equal(t, uint32(9), recs[0].SignCount)
	assert.True(t, recs[0].CloneWarning)

	// Deleting the credential causes UpdateAfterLogin to return NotFoundError.
	require.NoError(t, pr.DeleteIfHasOtherMethod(ctx, usr.ID, out.ID, false, false, ""))
	err = pr.UpdateAfterLogin(ctx, out.ID, 10, true, true, false, true, true, time.Now())
	assert.True(t, ent.IsNotFound(err))
}

func TestPasskeyCredential_DeleteIfHasOtherMethod_ConcurrentAndOIDC(t *testing.T) {
	ctx := context.Background()
	client, pr, ur, gid := openConcurrentPasskeyTestDB(t)

	// Passkey-only account (no password, no OIDC) with two passkeys.
	usr, err := ur.Create(ctx, UserCreate{Name: "OnlyPK", Email: "onlypk@example.com", DefaultGroupID: gid})
	require.NoError(t, err)
	c1, err := pr.CreateCredential(ctx, usr.ID, "Key 1", webauthn.Credential{ID: randomBytes(t, 16), PublicKey: randomBytes(t, 32)})
	require.NoError(t, err)
	c2, err := pr.CreateCredential(ctx, usr.ID, "Key 2", webauthn.Credential{ID: randomBytes(t, 16), PublicKey: randomBytes(t, 32)})
	require.NoError(t, err)

	// Concurrent deletion of the final two credentials: exactly one must succeed.
	var okCount, lastMethodCount atomic.Int32
	var wg sync.WaitGroup
	for _, cid := range []uuid.UUID{c1.ID, c2.ID} {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			dErr := pr.DeleteIfHasOtherMethod(ctx, usr.ID, id, true, false, "")
			switch {
			case dErr == nil:
				okCount.Add(1)
			case errors.Is(dErr, ErrPasskeyLastSignInMethod):
				lastMethodCount.Add(1)
			}
		}(cid)
	}
	wg.Wait()
	assert.EqualValues(t, 1, okCount.Load())
	assert.EqualValues(t, 1, lastMethodCount.Load())

	remaining, err := pr.ListByUser(ctx, usr.ID)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	lastID := remaining[0].ID

	// Incomplete OIDC mapping (subject without issuer) is not usable.
	sub := "sub-123"
	require.NoError(t, client.User.UpdateOneID(usr.ID).SetOidcSubject(sub).Exec(ctx))
	require.ErrorIs(t, pr.DeleteIfHasOtherMethod(ctx, usr.ID, lastID, true, true, "https://idp.example"), ErrPasskeyLastSignInMethod)

	// Complete OIDC mapping, but OIDC unavailable / wrong issuer -> still refused.
	require.NoError(t, client.User.UpdateOneID(usr.ID).SetOidcIssuer("https://other.example").Exec(ctx))
	require.ErrorIs(t, pr.DeleteIfHasOtherMethod(ctx, usr.ID, lastID, true, true, "https://idp.example"), ErrPasskeyLastSignInMethod)
	require.ErrorIs(t, pr.DeleteIfHasOtherMethod(ctx, usr.ID, lastID, true, false, "https://other.example"), ErrPasskeyLastSignInMethod)

	// When AllowLocalLogin is false, cleanup deletion is permitted.
	require.NoError(t, pr.DeleteIfHasOtherMethod(ctx, usr.ID, lastID, false, false, ""))
	remaining, err = pr.ListByUser(ctx, usr.ID)
	require.NoError(t, err)
	assert.Empty(t, remaining)
}
