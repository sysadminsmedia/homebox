package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/rs/zerolog/log"
)

// legacySqliteColumns are the columns that releases before v0.10 did not have
// yet but the goose migrations take for granted, in the order they must be
// added. Definitions match the pre-goose migrations they stand in for.
var legacySqliteColumns = []struct{ table, column, definition string }{
	// v0.5.0
	{"items", "item_children", `uuid constraint items_items_children references items on delete set null`},
	{"items", "archived", `bool default false not null`},
	{"locations", "location_children", `uuid constraint locations_locations_children references locations on delete set null`},
	// v0.6.0
	{"items", "asset_id", `integer default 0 not null`},
	// v0.9.0. This release also made maintenance_entries.date nullable, which
	// 20260416120001_merge_entities takes care of when it rebuilds the table.
	{"maintenance_entries", "scheduled_date", `datetime`},
	// v0.10.0
	{"attachments", "primary", `bool default false not null`},
}

// prepareLegacySqlite adds the columns missing from SQLite databases last run
// on v0.9.2 or older, so that the goose migrations can be applied to them.
//
// Up to v0.18 the schema was kept current by ent's automatic migration, which
// left no record of the schema version in the database. v0.19 moved to goose
// with an init script made of "create table if not exists" statements. Those
// skip tables that already exist, so columns added between v0.1 and v0.10 never
// reach a database that jumps over the releases in between.
//
// This can't be a goose migration: it has to run before the init script, and
// goose refuses to run a version older than the ones a database has already
// recorded. It also has to help databases on which init was recorded and a later
// migration then failed. It therefore looks only at the actual columns, and does
// nothing to a new database or one that already has them all.
func prepareLegacySqlite(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// The items table exists from v0.1.0 until 20260416120001_merge_entities.
	// Without it the database is either new or long past the legacy schema.
	hasItems, err := sqliteHasColumn(ctx, tx, "items", "id")
	if err != nil {
		return err
	}
	if !hasItems {
		return nil
	}

	for _, c := range legacySqliteColumns {
		hasTable, err := sqliteHasColumn(ctx, tx, c.table, "id")
		if err != nil {
			return err
		}
		if !hasTable {
			continue // the init script creates it in full
		}

		hasColumn, err := sqliteHasColumn(ctx, tx, c.table, c.column)
		if err != nil {
			return err
		}
		if hasColumn {
			continue
		}

		log.Info().Str("table", c.table).Str("column", c.column).Msg("adding column missing from pre-v0.10 database")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE "%s" ADD COLUMN "%s" %s`, c.table, c.column, c.definition)); err != nil {
			return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
		}
	}

	return tx.Commit()
}

// sqliteHasColumn reports whether a column exists. It is false if the table
// itself does not exist.
func sqliteHasColumn(ctx context.Context, tx *sql.Tx, table, column string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("inspect %s.%s: %w", table, column, err)
	}
	return n > 0, nil
}
