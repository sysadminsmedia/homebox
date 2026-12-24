package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

func TestValuePageMigration(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:valuepage?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	fs, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.Up(db, config.DriverSqlite3))

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	grp, err := client.Group.Create().SetName("Home").Save(ctx)
	require.NoError(t, err)

	tg, err := client.Tag.Create().SetName("Vehicles").SetGroup(grp).SetIsVehicle(true).Save(ctx)
	require.NoError(t, err)
	got, err := client.Tag.Get(ctx, tg.ID)
	require.NoError(t, err)
	assert.True(t, got.IsVehicle)

	snap, err := client.ValueSnapshot.Create().
		SetGroup(grp).SetDate("2026-01-01").SetTotal(5).SetItemCount(1).Save(ctx)
	require.NoError(t, err)
	assert.False(t, snap.Automatic)
	assert.Nil(t, snap.Household)

	_, err = client.ValueSnapshot.Create().
		SetGroup(grp).SetDate("2026-01-01").SetTotal(6).SetItemCount(1).Save(ctx)
	require.Error(t, err, "one row per collection per date")

	require.NoError(t, client.Group.DeleteOne(grp).Exec(ctx))
	left, err := client.ValueSnapshot.Query().Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, left, "history goes with its collection")
}
