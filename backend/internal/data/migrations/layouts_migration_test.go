package migrations

import (
	"database/sql"
	"sort"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/migrate"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

// The layout tables are created by hand-written SQL, so check that what goose
// builds has the columns, foreign key actions and unique indexes ent expects.
func TestLayoutTablesMatchTheEntSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:layouts_migration?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	fsys, err := Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.Up(db, config.DriverSqlite3))

	for _, table := range []string{"entity_layouts", "entity_placements"} {
		want := []string{}
		var onDelete = map[string]string{}
		var uniques []string
		for _, tbl := range migrate.Tables {
			if tbl.Name != table {
				continue
			}
			for _, c := range tbl.Columns {
				want = append(want, c.Name)
			}
			for _, fk := range tbl.ForeignKeys {
				onDelete[fk.Columns[0].Name] = string(fk.OnDelete)
			}
			for _, idx := range tbl.Indexes {
				if idx.Unique {
					uniques = append(uniques, idx.Name)
				}
			}
		}
		require.NotEmpty(t, want, table)

		got := columns(t, db, table)
		sort.Strings(want)
		assert.Equal(t, want, got, table+" columns")

		gotDelete := foreignKeys(t, db, table)
		assert.Equal(t, onDelete, gotDelete, table+" foreign key actions")

		for _, name := range uniques {
			var n int
			require.NoError(t, db.QueryRow(
				`SELECT count(*) FROM pragma_index_list(?) WHERE name = ? AND "unique" = 1`, table, name).Scan(&n))
			assert.Equal(t, 1, n, table+" unique index "+name)
		}
	}
}

func columns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		require.NoError(t, rows.Scan(&n))
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// foreignKeys layouts each foreign key column to its ON DELETE action, spelled the way ent spells it.
func foreignKeys(t *testing.T, db *sql.DB, table string) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT "from", on_delete FROM pragma_foreign_key_list(?)`, table)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var col, action string
		require.NoError(t, rows.Scan(&col, &action))
		out[col] = map[string]string{"CASCADE": "CASCADE", "SET NULL": "SET NULL", "NO ACTION": "NO ACTION"}[action]
	}
	return out
}
