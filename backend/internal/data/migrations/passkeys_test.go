package migrations_test

import (
	"context"
	"database/sql"
	"math"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passkeychallenge"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

func TestPasskeysMigrationSQLite(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:passkeysmig?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	fs, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.Up(db, config.DriverSqlite3))

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	usr, err := client.User.Create().
		SetName("Passkey User").
		SetEmail("passkey-mig@example.com").
		Save(ctx)
	require.NoError(t, err)

	cred, err := client.PasskeyCredential.Create().
		SetUserID(usr.ID).
		SetName("MacBook Touch ID").
		SetCredentialID([]byte("cred-1")).
		SetPublicKey([]byte("pk-1")).
		SetSignCount(math.MaxUint32).
		SetBackupEligible(true).
		SetBackupState(true).
		Save(ctx)
	require.NoError(t, err)
	assert.Equal(t, uint32(math.MaxUint32), cred.SignCount)

	// Duplicate credential_id rejected.
	_, err = client.PasskeyCredential.Create().
		SetUserID(usr.ID).
		SetName("Dup").
		SetCredentialID([]byte("cred-1")).
		SetPublicKey([]byte("pk-2")).
		Save(ctx)
	require.Error(t, err)

	// Anonymous login challenge (user_id NULL).
	loginCh, err := client.PasskeyChallenge.Create().
		SetToken([]byte("tok-login")).
		SetPurpose(passkeychallenge.PurposeLogin).
		SetBindingHash([]byte("bind-1")).
		SetSessionData([]byte("{}")).
		SetExpiresAt(time.Now().Add(5 * time.Minute)).
		Save(ctx)
	require.NoError(t, err)
	assert.Nil(t, loginCh.UserID)

	// Registration challenge bound to user.
	regCh, err := client.PasskeyChallenge.Create().
		SetToken([]byte("tok-reg")).
		SetPurpose(passkeychallenge.PurposeRegister).
		SetUserID(usr.ID).
		SetSessionData([]byte("{}")).
		SetExpiresAt(time.Now().Add(5 * time.Minute)).
		Save(ctx)
	require.NoError(t, err)
	require.NotNil(t, regCh.UserID)
	assert.Equal(t, usr.ID, *regCh.UserID)

	// Deleting user cascades to credentials and registration challenges, leaving anonymous login challenge.
	require.NoError(t, client.User.DeleteOne(usr).Exec(ctx))

	credsLeft, err := client.PasskeyCredential.Query().Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, credsLeft)

	regLeft, err := client.PasskeyChallenge.Query().Where(passkeychallenge.Token([]byte("tok-reg"))).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, regLeft)

	loginLeft, err := client.PasskeyChallenge.Query().Where(passkeychallenge.Token([]byte("tok-login"))).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, loginLeft)
}
