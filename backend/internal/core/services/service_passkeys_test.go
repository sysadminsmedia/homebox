package services

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

type syntheticAuthenticator struct {
	key        *ecdsa.PrivateKey
	credID     []byte
	rpID       string
	origin     string
	userHandle []byte
	signCount  uint32
}

func newSyntheticAuth(t *testing.T, rpID, origin string) *syntheticAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	credID := make([]byte, 32)
	_, err = rand.Read(credID)
	require.NoError(t, err)
	return &syntheticAuthenticator{key: key, credID: credID, rpID: rpID, origin: origin}
}

func (a *syntheticAuthenticator) flagsByte(up, uv, at, be, bs bool) byte {
	var f byte
	if up {
		f |= 0x01
	}
	if uv {
		f |= 0x04
	}
	if be {
		f |= 0x08
	}
	if bs {
		f |= 0x10
	}
	if at {
		f |= 0x40
	}
	return f
}

func (a *syntheticAuthenticator) cosePubKey(t *testing.T) []byte {
	t.Helper()
	x := make([]byte, 32)
	y := make([]byte, 32)
	a.key.X.FillBytes(x)
	a.key.Y.FillBytes(y)
	m := map[int]any{
		1:  2,  // kty: EC2
		3:  -7, // alg: ES256
		-1: 1,  // crv: P-256
		-2: x,
		-3: y,
	}
	b, err := cbor.Marshal(m)
	require.NoError(t, err)
	return b
}

func (a *syntheticAuthenticator) register(t *testing.T, challenge protocol.URLEncodedBase64, userHandle []byte, uv bool) *protocol.ParsedCredentialCreationData {
	t.Helper()
	a.userHandle = append([]byte(nil), userHandle...)

	clientData, err := json.Marshal(map[string]any{
		"type":      "webauthn.create",
		"challenge": challenge.String(),
		"origin":    a.origin,
	})
	require.NoError(t, err)

	rpHash := sha256.Sum256([]byte(a.rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(a.flagsByte(true, uv, true, true, true))
	_ = binary.Write(&authData, binary.BigEndian, a.signCount)
	authData.Write(make([]byte, 16)) // AAGUID
	_ = binary.Write(&authData, binary.BigEndian, uint16(len(a.credID)))
	authData.Write(a.credID)
	authData.Write(a.cosePubKey(t))

	attObj, err := cbor.Marshal(map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": authData.Bytes(),
	})
	require.NoError(t, err)

	body, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(a.credID),
		"rawId": base64.RawURLEncoding.EncodeToString(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attObj),
			"transports":        []string{"internal"},
		},
	})
	require.NoError(t, err)

	parsed, err := protocol.ParseCredentialCreationResponseBytes(body)
	require.NoError(t, err)
	return parsed
}

func (a *syntheticAuthenticator) assertLogin(t *testing.T, challenge protocol.URLEncodedBase64, origin string, uv bool, nextCount uint32) *protocol.ParsedCredentialAssertionData {
	t.Helper()
	a.signCount = nextCount

	clientData, err := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": challenge.String(),
		"origin":    origin,
	})
	require.NoError(t, err)

	rpHash := sha256.Sum256([]byte(a.rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(a.flagsByte(true, uv, false, true, true))
	_ = binary.Write(&authData, binary.BigEndian, a.signCount)

	cdHash := sha256.Sum256(clientData)
	signed := append(append([]byte(nil), authData.Bytes()...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	require.NoError(t, err)

	body, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(a.credID),
		"rawId": base64.RawURLEncoding.EncodeToString(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData.Bytes()),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
			"userHandle":        base64.RawURLEncoding.EncodeToString(a.userHandle),
		},
	})
	require.NoError(t, err)

	parsed, err := protocol.ParseCredentialRequestResponseBytes(body)
	require.NoError(t, err)
	return parsed
}

func TestPasskeyService_FullCeremonyAndSecurityChecks(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "pk-grp", uuid.Nil)
	require.NoError(t, err)
	usr, err := tRepos.Users.Create(ctx, repo.UserCreate{
		Name:           "PK Alice",
		Email:          fk.Email(),
		DefaultGroupID: grp.ID,
	})
	require.NoError(t, err)

	pkCfg := config.PasskeysConf{
		Enabled:       true,
		RPDisplayName: "Homebox Test",
		RPID:          "localhost",
		RPOrigins:     []string{"http://localhost:7745"},
	}
	opts := config.Options{AllowLocalLogin: true}
	svc := NewPasskeyService(tRepos, tSvc.User, pkCfg, opts, config.OIDCConf{})
	require.True(t, svc.Enabled())
	require.True(t, svc.Initialized())

	auth := newSyntheticAuth(t, "localhost", "http://localhost:7745")

	// Registration with UV=false MUST be rejected (and challenge consumed).
	chID, regOpts, err := svc.BeginRegistration(ctx, usr.ID)
	require.NoError(t, err)
	assert.Equal(t, protocol.VerificationRequired, regOpts.AuthenticatorSelection.UserVerification)
	noUV := auth.register(t, regOpts.Challenge, regOpts.User.ID.(protocol.URLEncodedBase64), false)
	_, err = svc.FinishRegistration(ctx, usr.ID, chID, "NoUV", noUV)
	require.ErrorIs(t, err, ErrPasskeyAuthFailed)

	// Replaying the failed challenge fails with invalid challenge.
	validUV := auth.register(t, regOpts.Challenge, regOpts.User.ID.(protocol.URLEncodedBase64), true)
	_, err = svc.FinishRegistration(ctx, usr.ID, chID, "Replay", validUV)
	require.ErrorIs(t, err, repo.ErrPasskeyChallengeInvalid)

	// Valid registration succeeds.
	chID, regOpts, err = svc.BeginRegistration(ctx, usr.ID)
	require.NoError(t, err)
	validUV = auth.register(t, regOpts.Challenge, regOpts.User.ID.(protocol.URLEncodedBase64), true)
	created, err := svc.FinishRegistration(ctx, usr.ID, chID, "MacBook Touch ID", validUV)
	require.NoError(t, err)
	assert.Equal(t, "MacBook Touch ID", created.Name)
	assert.True(t, created.BackupState)

	// Discoverable login with wrong binding hash MUST be rejected.
	bindA := hasher.HashToken("browser-a")
	bindB := hasher.HashToken("browser-b")
	lch, lOpts, err := svc.BeginLogin(ctx, bindA)
	require.NoError(t, err)
	assert.Equal(t, protocol.VerificationRequired, lOpts.UserVerification)
	assertion := auth.assertLogin(t, lOpts.Challenge, "http://localhost:7745", true, 1)
	_, err = svc.FinishLogin(ctx, lch, bindB, false, assertion)
	require.ErrorIs(t, err, ErrPasskeyAuthFailed)

	// Discoverable login with wrong origin MUST be rejected.
	lch, lOpts, err = svc.BeginLogin(ctx, bindA)
	require.NoError(t, err)
	badOrigin := auth.assertLogin(t, lOpts.Challenge, "https://evil.example", true, 2)
	_, err = svc.FinishLogin(ctx, lch, bindA, false, badOrigin)
	require.ErrorIs(t, err, ErrPasskeyAuthFailed)

	// Discoverable login without UV MUST be rejected.
	lch, lOpts, err = svc.BeginLogin(ctx, bindA)
	require.NoError(t, err)
	loginNoUV := auth.assertLogin(t, lOpts.Challenge, "http://localhost:7745", false, 3)
	_, err = svc.FinishLogin(ctx, lch, bindA, false, loginNoUV)
	require.ErrorIs(t, err, ErrPasskeyAuthFailed)

	// Valid discoverable login succeeds and issues session + attachment tokens.
	lch, lOpts, err = svc.BeginLogin(ctx, bindA)
	require.NoError(t, err)
	okAssert := auth.assertLogin(t, lOpts.Challenge, "http://localhost:7745", true, 4)
	tok, err := svc.FinishLogin(ctx, lch, bindA, true, okAssert)
	require.NoError(t, err)
	assert.NotEmpty(t, tok.Raw)
	assert.NotEmpty(t, tok.AttachmentToken)

	// Last sign-in method protection refuses deletion while AllowLocalLogin=true.
	err = svc.Delete(ctx, usr.ID, created.ID, false)
	require.ErrorIs(t, err, repo.ErrPasskeyLastSignInMethod)

	// With AllowLocalLogin=false, login/register are disabled but cleanup delete succeeds.
	disabledSvc := NewPasskeyService(tRepos, tSvc.User, pkCfg, config.Options{AllowLocalLogin: false}, config.OIDCConf{})
	assert.False(t, disabledSvc.Enabled())
	_, _, err = disabledSvc.BeginLogin(ctx, bindA)
	require.ErrorIs(t, err, ErrPasskeysDisabled)
	require.NoError(t, disabledSvc.Delete(ctx, usr.ID, created.ID, false))
}
