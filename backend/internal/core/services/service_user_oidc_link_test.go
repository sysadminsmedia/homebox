package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const testOIDCIssuer = "https://idp.example"

func oidcIdentityOf(t *testing.T, ctx context.Context, email string) (*string, *string) {
	t.Helper()
	u, err := tRepos.Users.GetOneEmail(ctx, email)
	require.NoError(t, err)
	return u.OidcIssuer, u.OidcSubject
}

func userCtx(ctx context.Context, usr repo.UserOut) Context {
	return Context{Context: ctx, UID: usr.ID, GID: usr.DefaultGroupID, User: &usr}
}

// TestLoginOIDC_RefusesExistingEmailByDefault covers GHSA-9ppj-qp4r-5fqx: an OIDC
// identity whose email claim matches an existing account must not be attached
// to that account (and signed in) just because the emails match.
func TestLoginOIDC_RefusesExistingEmailByDefault(t *testing.T) {
	ctx := context.Background()
	victim := newTestUserWithPassword(t, "victim-pw-1234")

	for _, verified := range []bool{false, true} {
		out, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{
			Issuer:        testOIDCIssuer,
			Subject:       "attacker-sub",
			Email:         victim.Email,
			EmailVerified: verified,
		}, false)
		require.ErrorIs(t, err, ErrOIDCAccountExists, "email_verified=%v", verified)
		assert.Empty(t, out.Raw, "no session may be issued")
	}

	iss, sub := oidcIdentityOf(t, ctx, victim.Email)
	assert.Nil(t, iss, "victim must not gain an OIDC identity")
	assert.Nil(t, sub)
}

func TestLoginOIDC_AutoLinkRequiresVerifiedEmail(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "autolink-unverified-pw")

	_, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{
		Issuer:  testOIDCIssuer,
		Subject: "unverified-sub",
		Email:   usr.Email,
	}, true)
	require.ErrorIs(t, err, ErrOIDCAccountExists)

	_, sub := oidcIdentityOf(t, ctx, usr.Email)
	assert.Nil(t, sub)
}

func TestLoginOIDC_AutoLinkVerifiedEmailLinksUnlinkedAccount(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "autolink-ok-pw")

	out, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{
		Issuer:        testOIDCIssuer,
		Subject:       "autolink-sub",
		Email:         usr.Email,
		EmailVerified: true,
	}, true)
	require.NoError(t, err)
	require.NotEmpty(t, out.Raw)

	iss, sub := oidcIdentityOf(t, ctx, usr.Email)
	require.NotNil(t, sub)
	assert.Equal(t, testOIDCIssuer, *iss)
	assert.Equal(t, "autolink-sub", *sub)

	// The same identity now signs straight in.
	_, err = tSvc.User.LoginOIDC(ctx, OIDCIdentity{Issuer: testOIDCIssuer, Subject: "autolink-sub", Email: usr.Email}, false)
	require.NoError(t, err)
}

// TestLoginOIDC_AutoLinkNeverReplacesIdentity: even with auto-linking on and a
// verified email, an account that already has an identity is not re-pointed.
func TestLoginOIDC_AutoLinkNeverReplacesIdentity(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "autolink-replace-pw")
	require.NoError(t, tSvc.User.LinkOIDC(ctx, usr.ID, OIDCIdentity{Issuer: testOIDCIssuer, Subject: "owner-sub"}))

	_, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{
		Issuer:        testOIDCIssuer,
		Subject:       "attacker-sub-2",
		Email:         usr.Email,
		EmailVerified: true,
	}, true)
	require.ErrorIs(t, err, ErrOIDCAccountExists)

	_, sub := oidcIdentityOf(t, ctx, usr.Email)
	require.NotNil(t, sub)
	assert.Equal(t, "owner-sub", *sub, "existing identity must be untouched")
}

func TestLoginOIDC_NewEmailRegistersUser(t *testing.T) {
	ctx := context.Background()
	email := "oidc-new-" + fk.Str(8) + "@example.com"

	out, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{
		Issuer:  testOIDCIssuer,
		Subject: "new-sub-" + fk.Str(8),
		Email:   email,
		Name:    "New User",
	}, false)
	require.NoError(t, err)
	require.NotEmpty(t, out.Raw)

	_, sub := oidcIdentityOf(t, ctx, email)
	assert.NotNil(t, sub)
}

func TestLinkOIDC(t *testing.T) {
	ctx := context.Background()
	alice := newTestUserWithPassword(t, "alice-link-pw")
	bob := newTestUserWithPassword(t, "bob-link-pw")

	aliceID := OIDCIdentity{Issuer: testOIDCIssuer, Subject: "alice-sub-" + fk.Str(6)}
	require.NoError(t, tSvc.User.LinkOIDC(ctx, alice.ID, aliceID))
	require.NoError(t, tSvc.User.LinkOIDC(ctx, alice.ID, aliceID), "re-linking the same identity is a no-op")

	require.ErrorIs(t, tSvc.User.LinkOIDC(ctx, bob.ID, aliceID), ErrOIDCIdentityInUse,
		"an identity held by another account cannot be linked")
	require.ErrorIs(t, tSvc.User.LinkOIDC(ctx, alice.ID, OIDCIdentity{Issuer: testOIDCIssuer, Subject: "other"}), ErrOIDCAlreadyLinked,
		"an existing identity is never replaced by linking")
}

func TestCheckOIDCLinkAllowedAndUnlink(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "link-check-pw")
	uctx := userCtx(ctx, usr)

	require.ErrorIs(t, tSvc.User.CheckOIDCLinkAllowed(uctx, "wrong-password"), ErrorInvalidLogin)
	require.NoError(t, tSvc.User.CheckOIDCLinkAllowed(uctx, "link-check-pw"))
	require.ErrorIs(t, tSvc.User.UnlinkOIDC(uctx, "link-check-pw"), ErrOIDCNotLinked)

	require.NoError(t, tSvc.User.LinkOIDC(ctx, usr.ID, OIDCIdentity{Issuer: testOIDCIssuer, Subject: "unlink-sub-" + fk.Str(6)}))
	require.ErrorIs(t, tSvc.User.CheckOIDCLinkAllowed(uctx, "link-check-pw"), ErrOIDCAlreadyLinked)

	require.ErrorIs(t, tSvc.User.UnlinkOIDC(uctx, "wrong-password"), ErrorInvalidLogin)
	require.NoError(t, tSvc.User.UnlinkOIDC(uctx, "link-check-pw"))
	_, sub := oidcIdentityOf(t, ctx, usr.Email)
	assert.Nil(t, sub)
}

// TestOIDCOnlyAccountCannotUnlink: an account created through OIDC has no
// password, so unlinking would leave it with no way to sign in.
func TestOIDCOnlyAccountCannotUnlink(t *testing.T) {
	ctx := context.Background()
	email := "oidc-only-" + fk.Str(8) + "@example.com"
	_, err := tSvc.User.LoginOIDC(ctx, OIDCIdentity{Issuer: testOIDCIssuer, Subject: "only-" + fk.Str(8), Email: email, Name: "OIDC Only"}, false)
	require.NoError(t, err)

	usr, err := tRepos.Users.GetOneEmail(ctx, email)
	require.NoError(t, err)
	assert.False(t, usr.HasPassword)

	require.ErrorIs(t, tSvc.User.UnlinkOIDC(userCtx(ctx, usr), ""), ErrOIDCPasswordRequired)
	require.ErrorIs(t, tSvc.User.CheckOIDCLinkAllowed(userCtx(ctx, usr), ""), ErrOIDCPasswordRequired)
}
