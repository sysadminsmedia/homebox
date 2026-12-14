package migrations_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/role"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

// lastPreRBAC is the newest migration that predates RBAC.
const lastPreRBAC = 20261210000000

type dbCase struct {
	driver  string // goose dialect / migrations dir
	sqlName string // database/sql driver
	dialect string // ent dialect
	dsn     string
	ph      func(i int) string
}

func cases(t *testing.T) []dbCase {
	out := []dbCase{{
		driver:  config.DriverSqlite3,
		sqlName: "sqlite3",
		dialect: "sqlite3",
		dsn:     fmt.Sprintf("file:mig%d?mode=memory&cache=shared&_fk=1&_time_format=sqlite", time.Now().UnixNano()),
		ph:      func(int) string { return "?" },
	}}
	// Set HBOX_TEST_POSTGRES_DSN (an empty database) to run against PostgreSQL too.
	if dsn := os.Getenv("HBOX_TEST_POSTGRES_DSN"); dsn != "" {
		out = append(out, dbCase{
			driver:  config.DriverPostgres,
			sqlName: "pgx",
			dialect: "postgres",
			dsn:     dsn,
			ph:      func(i int) string { return fmt.Sprintf("$%d", i) },
		})
	} else {
		t.Log("HBOX_TEST_POSTGRES_DSN not set: PostgreSQL migration test skipped")
	}
	return out
}

func setupGoose(t *testing.T, c dbCase) {
	t.Helper()
	fs, err := migrations.Migrations(c.driver)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(c.driver))
}

type legacyFixture struct {
	oldest, owner, member uuid.UUID
	home, shared          uuid.UUID
}

// seedLegacy inserts data the way a pre-RBAC installation stores it: the
// oldest user owns "home", a second user owns "shared", and a third user is
// a plain member of both.
func seedLegacy(t *testing.T, db *sql.DB, c dbCase) legacyFixture {
	t.Helper()
	f := legacyFixture{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	now := time.Now().UTC()
	exec := func(q string, args ...any) {
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	p := c.ph
	for _, g := range []uuid.UUID{f.home, f.shared} {
		exec(fmt.Sprintf(`INSERT INTO groups (id, created_at, updated_at, name, currency) VALUES (%s, %s, %s, %s, 'usd')`,
			p(1), p(2), p(3), p(4)), g, now, now, "g-"+g.String()[:6])
	}
	users := []struct {
		id      uuid.UUID
		created time.Time
		group   uuid.UUID
	}{
		{f.oldest, now.Add(-72 * time.Hour), f.home},
		{f.owner, now.Add(-48 * time.Hour), f.shared},
		{f.member, now.Add(-24 * time.Hour), f.home},
	}
	for _, u := range users {
		exec(fmt.Sprintf(`INSERT INTO users (id, created_at, updated_at, name, email, is_superuser, superuser, default_group_id) VALUES (%s, %s, %s, %s, %s, false, false, %s)`,
			p(1), p(2), p(3), p(4), p(5), p(6)), u.id, u.created, u.created, "u", u.id.String()+"@example.com", u.group)
	}
	member := func(uid, gid uuid.UUID, role string) {
		exec(fmt.Sprintf(`INSERT INTO user_groups (user_id, group_id, role) VALUES (%s, %s, %s)`, p(1), p(2), p(3)), uid, gid, role)
	}
	member(f.oldest, f.home, "owner")
	member(f.owner, f.shared, "owner")
	member(f.member, f.home, "user")
	member(f.member, f.shared, "user")
	return f
}

func TestRBACMigrationBackfillAndRollback(t *testing.T) {
	for _, c := range cases(t) {
		t.Run(c.driver, func(t *testing.T) {
			ctx := context.Background()
			db, err := sql.Open(c.sqlName, c.dsn)
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			setupGoose(t, c)

			require.NoError(t, goose.UpTo(db, c.driver, lastPreRBAC))
			f := seedLegacy(t, db, c)

			require.NoError(t, goose.Up(db, c.driver))
			client := ent.NewClient(ent.Driver(entsql.OpenDB(c.dialect, db)))

			// Built-in roles exist with the catalogue's permissions.
			for _, sr := range permissions.SystemRoles {
				r, err := client.Role.Get(ctx, sr.ID)
				require.NoError(t, err, sr.Key)
				require.Equal(t, sr.Key, *r.Key)
				require.True(t, r.IsSystem)
				want := make([]string, len(sr.Permissions))
				for i, p := range sr.Permissions {
					want[i] = string(p)
				}
				require.ElementsMatch(t, want, r.Permissions, sr.Key)
			}

			roleKeys := func(uid uuid.UUID) []string {
				rs, err := client.Role.Query().Where(role.HasUsersWith(user.ID(uid))).All(ctx)
				require.NoError(t, err)
				var keys []string
				for _, r := range rs {
					keys = append(keys, *r.Key)
				}
				slices.Sort(keys)
				return keys
			}
			require.Equal(t, []string{permissions.RoleKeyAdmin}, roleKeys(f.oldest), "oldest user becomes admin")
			require.Equal(t, []string{permissions.RoleKeyManager}, roleKeys(f.owner), "collection owner becomes manager")
			require.Equal(t, []string{permissions.RoleKeyUser}, roleKeys(f.member), "plain member becomes user")

			memberRole := func(uid, gid uuid.UUID) uuid.UUID {
				ug, err := client.UserGroup.Query().Where(usergroup.UserID(uid), usergroup.GroupID(gid)).Only(ctx)
				require.NoError(t, err)
				require.NotNil(t, ug.RoleID)
				return *ug.RoleID
			}
			require.Equal(t, permissions.RoleIDManager, memberRole(f.oldest, f.home))
			require.Equal(t, permissions.RoleIDManager, memberRole(f.owner, f.shared))
			require.Equal(t, permissions.RoleIDUser, memberRole(f.member, f.home))
			require.Equal(t, permissions.RoleIDUser, memberRole(f.member, f.shared))

			// New columns are usable through ent.
			u, err := client.User.Get(ctx, f.member)
			require.NoError(t, err)
			require.False(t, u.Disabled)
			require.NoError(t, client.User.UpdateOneID(f.member).SetDisabled(true).Exec(ctx))
			_, err = client.GroupRoleGrant.Create().SetGroupID(f.home).SetRoleID(permissions.RoleIDViewer).Save(ctx)
			require.NoError(t, err)
			require.NoError(t, client.Group.UpdateOneID(f.home).SetLabelBaseURL("https://hb.example").Exec(ctx))

			// Rolling back restores the previous schema and keeps the legacy data.
			require.NoError(t, goose.DownTo(db, c.driver, lastPreRBAC))
			var owners int
			require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_groups WHERE role = 'owner'`).Scan(&owners))
			require.Equal(t, 2, owners)

			// ... and migrating again is clean.
			require.NoError(t, goose.Up(db, c.driver))
			require.Equal(t, []string{permissions.RoleKeyAdmin}, roleKeys(f.oldest))
		})
	}
}

// TestRBACMigrationExplicitSuperuser checks that an explicit superuser wins
// over the oldest-account fallback.
func TestRBACMigrationExplicitSuperuser(t *testing.T) {
	c := cases(t)[0]
	db, err := sql.Open(c.sqlName, fmt.Sprintf("file:migsu%d?mode=memory&cache=shared&_fk=1&_time_format=sqlite", time.Now().UnixNano()))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	setupGoose(t, c)
	require.NoError(t, goose.UpTo(db, c.driver, lastPreRBAC))
	f := seedLegacy(t, db, c)
	_, err = db.Exec(`UPDATE users SET is_superuser = true WHERE id = ?`, f.member)
	require.NoError(t, err)
	require.NoError(t, goose.Up(db, c.driver))

	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_roles WHERE role_id = ? AND user_id = ?`, permissions.RoleIDAdmin, f.member).Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_roles WHERE role_id = ?`, permissions.RoleIDAdmin).Scan(&n))
	require.Equal(t, 1, n, "no fallback admin when a superuser exists")
}
