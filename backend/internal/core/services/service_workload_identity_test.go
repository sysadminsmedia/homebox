package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/testidp"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const wiAudience = "homebox"

func newWorkloadIdentityTest(t *testing.T, issuers ...string) *WorkloadIdentityService {
	t.Helper()
	return NewWorkloadIdentityService(tRepos, config.WorkloadIdentityConf{
		AllowedIssuers: issuers,
		TokenTTL:       time.Hour,
	})
}

func createTestCredential(t *testing.T, svc *WorkloadIdentityService, issuer string, conditions map[string]string) repo.FederatedCredentialOut {
	t.Helper()
	cred, err := svc.CreateCredential(context.Background(), tUser.ID, repo.FederatedCredentialCreate{
		Name:            "ci",
		Issuer:          issuer,
		Subject:         "workload",
		Audience:        wiAudience,
		ClaimConditions: conditions,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.DeleteCredential(context.Background(), tUser.ID, cred.ID) })
	return cred
}

func TestWorkloadIdentityCreateCredential(t *testing.T) {
	ctx := context.Background()
	idp := testidp.New(t)

	t.Run("DisabledWithoutIssuers", func(t *testing.T) {
		svc := newWorkloadIdentityTest(t)
		_, err := svc.CreateCredential(ctx, tUser.ID, repo.FederatedCredentialCreate{
			Name: "x", Issuer: idp.Issuer(), Subject: "s", Audience: "a",
		})
		require.ErrorIs(t, err, ErrWorkloadIdentityDisabled)
	})

	svc := newWorkloadIdentityTest(t, idp.Issuer())

	t.Run("IssuerMustBeAllowed", func(t *testing.T) {
		_, err := svc.CreateCredential(ctx, tUser.ID, repo.FederatedCredentialCreate{
			Name: "x", Issuer: "https://evil.example.com", Subject: "s", Audience: "a",
		})
		require.ErrorIs(t, err, ErrIssuerNotAllowed)
	})

	t.Run("AnySubjectPatternAccepted", func(t *testing.T) {
		for _, subject := range []string{"*", "*:ref:refs/heads/main", "repo:*", "exact-subject"} {
			cred, err := svc.CreateCredential(ctx, tUser.ID, repo.FederatedCredentialCreate{
				Name: "x", Issuer: idp.Issuer(), Subject: subject, Audience: "a",
			})
			require.NoError(t, err, subject)
			require.NoError(t, svc.DeleteCredential(ctx, tUser.ID, cred.ID))
		}
	})

	t.Run("ReservedClaimConditionsRejected", func(t *testing.T) {
		for _, claim := range []string{"sub", "aud", "iss", "exp"} {
			_, err := svc.CreateCredential(ctx, tUser.ID, repo.FederatedCredentialCreate{
				Name: "x", Issuer: idp.Issuer(), Subject: "s", Audience: "a",
				ClaimConditions: map[string]string{claim: "v"},
			})
			require.ErrorIs(t, err, ErrReservedClaimCondition, claim)
		}
	})

	t.Run("CreatedAndListed", func(t *testing.T) {
		cred := createTestCredential(t, svc, idp.Issuer(), map[string]string{"ref": "refs/heads/main"})
		assert.Equal(t, tUser.ID, cred.UserID)
		assert.Equal(t, map[string]string{"ref": "refs/heads/main"}, cred.ClaimConditions)

		list, err := svc.ListCredentials(ctx, tUser.ID)
		require.NoError(t, err)
		ids := make([]uuid.UUID, 0, len(list))
		for _, c := range list {
			ids = append(ids, c.ID)
		}
		assert.Contains(t, ids, cred.ID)
	})

	t.Run("DeleteIsScopedToOwner", func(t *testing.T) {
		cred := createTestCredential(t, svc, idp.Issuer(), nil)
		err := svc.DeleteCredential(ctx, uuid.New(), cred.ID)
		require.True(t, ent.IsNotFound(err))
	})
}

func TestWorkloadIdentityExchange(t *testing.T) {
	ctx := context.Background()
	idp := testidp.New(t)
	other := testidp.New(t)
	svc := newWorkloadIdentityTest(t, idp.Issuer(), other.Issuer())

	cred := createTestCredential(t, svc, idp.Issuer(), nil)
	conditional := createTestCredential(t, svc, idp.Issuer(), map[string]string{
		"repository":    "acme/inventory",
		"run_attempt":   "1",
		"ref_protected": "true",
	})

	t.Run("ValidTokenIssuesHomeboxToken", func(t *testing.T) {
		before := time.Now()
		out, err := svc.Exchange(ctx, cred.ID, idp.Token(t, nil))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(out.Raw, hasher.FederatedTokenPrefix))
		assert.Equal(t, tUser.ID, out.UserID)
		// Capped by the external token's 10 minute expiry, not the 1h TTL.
		assert.WithinDuration(t, before.Add(10*time.Minute), out.ExpiresAt, 5*time.Second)

		usr, credID, err := tRepos.FederatedCreds.GetUserFromToken(ctx, hasher.HashAPIKey(out.Raw))
		require.NoError(t, err)
		assert.Equal(t, tUser.ID, usr.ID)
		assert.Equal(t, cred.ID, credID)

		list, err := svc.ListCredentials(ctx, tUser.ID)
		require.NoError(t, err)
		for _, c := range list {
			if c.ID == cred.ID {
				require.NotNil(t, c.LastUsedAt)
			}
		}
	})

	t.Run("LifetimeCappedByTTL", func(t *testing.T) {
		short := NewWorkloadIdentityService(tRepos, config.WorkloadIdentityConf{
			AllowedIssuers: []string{idp.Issuer()},
			TokenTTL:       time.Minute,
		})
		before := time.Now()
		out, err := short.Exchange(ctx, cred.ID, idp.Token(t, map[string]any{
			"exp": time.Now().Add(24 * time.Hour).Unix(),
		}))
		require.NoError(t, err)
		assert.WithinDuration(t, before.Add(time.Minute), out.ExpiresAt, 5*time.Second)
	})

	rejected := []struct {
		name  string
		cred  uuid.UUID
		token func() string
	}{
		{"WrongAudience", cred.ID, func() string { return idp.Token(t, map[string]any{"aud": "something-else"}) }},
		{"AudienceListWithoutOurs", cred.ID, func() string { return idp.Token(t, map[string]any{"aud": []string{"a", "b"}}) }},
		{"WrongSubject", cred.ID, func() string { return idp.Token(t, map[string]any{"sub": "other-workload"}) }},
		{"Expired", cred.ID, func() string {
			return idp.Token(t, map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})
		}},
		{"NotYetValid", cred.ID, func() string {
			return idp.Token(t, map[string]any{"nbf": time.Now().Add(time.Hour).Unix()})
		}},
		{"SignedByAnotherIssuerClaimingOurs", cred.ID, func() string {
			return other.Token(t, map[string]any{"iss": idp.Issuer()})
		}},
		{"OtherAllowedIssuer", cred.ID, func() string { return other.Token(t, nil) }},
		{"Tampered", cred.ID, func() string {
			parts := strings.Split(idp.Token(t, nil), ".")
			bad := idp.Token(t, map[string]any{"sub": "other"})
			return parts[0] + "." + strings.Split(bad, ".")[1] + "." + parts[2]
		}},
		{"NotAJWT", cred.ID, func() string { return "not-a-jwt" }},
		{"UnknownCredential", uuid.New(), func() string { return idp.Token(t, nil) }},
		{"ClaimConditionMissing", conditional.ID, func() string { return idp.Token(t, nil) }},
		{"ClaimConditionMismatch", conditional.ID, func() string {
			return idp.Token(t, map[string]any{"repository": "acme/other", "run_attempt": 1, "ref_protected": true})
		}},
		{"ClaimConditionArrayNeverMatches", conditional.ID, func() string {
			return idp.Token(t, map[string]any{"repository": []string{"acme/inventory"}, "run_attempt": 1, "ref_protected": true})
		}},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Exchange(ctx, tc.cred, tc.token())
			require.ErrorIs(t, err, ErrFederatedGrantInvalid)
		})
	}

	t.Run("ClaimConditionsMatch", func(t *testing.T) {
		_, err := svc.Exchange(ctx, conditional.ID, idp.Token(t, map[string]any{
			"repository":    "acme/inventory",
			"run_attempt":   1,
			"ref_protected": true,
		}))
		require.NoError(t, err)
	})

	t.Run("IssuerRemovedFromAllowList", func(t *testing.T) {
		narrowed := newWorkloadIdentityTest(t, other.Issuer())
		_, err := narrowed.Exchange(ctx, cred.ID, idp.Token(t, nil))
		require.ErrorIs(t, err, ErrFederatedGrantInvalid)
	})

	t.Run("DisabledRejectsExchange", func(t *testing.T) {
		disabled := newWorkloadIdentityTest(t)
		_, err := disabled.Exchange(ctx, cred.ID, idp.Token(t, nil))
		require.ErrorIs(t, err, ErrWorkloadIdentityDisabled)
	})

	t.Run("DeletingCredentialRevokesTokens", func(t *testing.T) {
		c := createTestCredential(t, svc, idp.Issuer(), nil)
		out, err := svc.Exchange(ctx, c.ID, idp.Token(t, nil))
		require.NoError(t, err)

		require.NoError(t, svc.DeleteCredential(ctx, tUser.ID, c.ID))
		_, _, err = tRepos.FederatedCreds.GetUserFromToken(ctx, hasher.HashAPIKey(out.Raw))
		require.True(t, ent.IsNotFound(err))
	})
}

func TestSubjectMatches(t *testing.T) {
	const (
		mainRef   = "repo:acme/app:ref:refs/heads/main"
		anyAppJob = "repo:acme/app:*"
	)
	cases := []struct {
		pattern, subject string
		want             bool
	}{
		{mainRef, mainRef, true},
		{mainRef, "repo:acme/app:ref:refs/heads/main2", false},
		{anyAppJob, mainRef, true},
		{anyAppJob, "repo:acme/app:", true},
		{anyAppJob, "repo:acme/app", false},
		{anyAppJob, "repo:acme/application:ref:refs/heads/main", false},
		{anyAppJob, "repo:acme/other:ref:refs/heads/main", false},
		{"repo:acme/app:run:*:ref:refs/heads/main", "repo:acme/app:run:1234:ref:refs/heads/main", true},
		{"repo:acme/app:run:*:ref:refs/heads/main", "repo:acme/app:run:1234:ref:refs/heads/dev", false},
		{"repo:acme/app:run:*:ref:refs/heads/main", mainRef, false},
		{"build-*-*-done", "build-1-2-done", true},
		{"build-*-*-done", "build-12-done", false},
		{"build-*-*-done", "build---done", true},
		{"ab*ba", "aba", false},
		{"ab*ba", "abba", true},
		{"a**b", "ab", true},
		{"system:serviceaccount:ci:*", "system:serviceaccount:ci:runner", true},
		{"system:serviceaccount:ci:*", "system:serviceaccount:cid:runner", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, subjectMatches(tc.pattern, tc.subject), "%q vs %q", tc.pattern, tc.subject)
	}
}

func TestWorkloadIdentityExchangeSubjectPattern(t *testing.T) {
	ctx := context.Background()
	idp := testidp.New(t)
	svc := newWorkloadIdentityTest(t, idp.Issuer())

	cred, err := svc.CreateCredential(ctx, tUser.ID, repo.FederatedCredentialCreate{
		Name:     "builds",
		Issuer:   idp.Issuer(),
		Subject:  "repo:acme/inventory:run:*:ref:refs/heads/main",
		Audience: wiAudience,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.DeleteCredential(ctx, tUser.ID, cred.ID) })

	for _, sub := range []string{
		"repo:acme/inventory:run:101:ref:refs/heads/main",
		"repo:acme/inventory:run:102:ref:refs/heads/main",
	} {
		_, err := svc.Exchange(ctx, cred.ID, idp.Token(t, map[string]any{"sub": sub}))
		require.NoError(t, err, sub)
	}

	for _, sub := range []string{
		"repo:acme/inventory:run:103:ref:refs/heads/feature",
		"repo:acme/other:run:103:ref:refs/heads/main",
	} {
		_, err := svc.Exchange(ctx, cred.ID, idp.Token(t, map[string]any{"sub": sub}))
		require.ErrorIs(t, err, ErrFederatedGrantInvalid, sub)
	}
}

func TestWorkloadIdentityIssuerDiscovery(t *testing.T) {
	ctx := context.Background()

	t.Run("DiscoveryCached", func(t *testing.T) {
		idp := testidp.New(t)
		svc := newWorkloadIdentityTest(t, idp.Issuer())
		cred := createTestCredential(t, svc, idp.Issuer(), nil)
		for range 3 {
			_, err := svc.Exchange(ctx, cred.ID, idp.Token(t, nil))
			require.NoError(t, err)
		}
		assert.Equal(t, int64(1), idp.DiscoveryHits.Load())
	})

	t.Run("FailingIssuerCoolsDown", func(t *testing.T) {
		var hits atomic.Int64
		broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		t.Cleanup(broken.Close)

		svc := newWorkloadIdentityTest(t, broken.URL)
		cred := createTestCredential(t, svc, broken.URL, nil)
		token := testidp.New(t).Token(t, map[string]any{"iss": broken.URL})

		_, err := svc.Exchange(ctx, cred.ID, token)
		require.ErrorIs(t, err, ErrIssuerUnavailable)
		require.Equal(t, int64(1), hits.Load())

		// Within the cooldown the cached failure is returned without a new
		// request; after it, discovery is tried again.
		now := time.Now()
		svc.now = func() time.Time { return now.Add(time.Second) }
		_, err = svc.Exchange(ctx, cred.ID, token)
		require.ErrorIs(t, err, ErrIssuerUnavailable)
		assert.Equal(t, int64(1), hits.Load())

		svc.now = func() time.Time { return now.Add(issuerRetryCooldown + time.Second) }
		_, err = svc.Exchange(ctx, cred.ID, token)
		require.ErrorIs(t, err, ErrIssuerUnavailable)
		assert.Equal(t, int64(2), hits.Load())
	})
}

func TestWorkloadIdentityPurgeExpiredTokens(t *testing.T) {
	ctx := context.Background()
	idp := testidp.New(t)
	svc := newWorkloadIdentityTest(t, idp.Issuer())
	cred := createTestCredential(t, svc, idp.Issuer(), nil)

	expired := hasher.GenerateFederatedTokenCtx(ctx)
	require.NoError(t, tRepos.FederatedCreds.CreateToken(ctx, cred.ID, expired.Hash, time.Now().Add(-time.Minute)))
	live := hasher.GenerateFederatedTokenCtx(ctx)
	require.NoError(t, tRepos.FederatedCreds.CreateToken(ctx, cred.ID, live.Hash, time.Now().Add(time.Hour)))

	_, _, err := tRepos.FederatedCreds.GetUserFromToken(ctx, expired.Hash)
	require.True(t, ent.IsNotFound(err), "expired token must not authenticate")

	n, err := tRepos.FederatedCreds.PurgeExpiredTokens(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, n, 1)

	_, _, err = tRepos.FederatedCreds.GetUserFromToken(ctx, live.Hash)
	require.NoError(t, err)
}
