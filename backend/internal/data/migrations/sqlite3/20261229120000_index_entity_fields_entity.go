package sqlite3

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

//nolint:gochecknoinits
func init() {
	goose.AddMigrationContext(Up20261229120000, Down20261229120000)
}

// Up20261229120000 indexes entity_fields.entity_fields so search EXISTS
// subqueries stop full-scanning that table on SQLite (#1922).
func Up20261229120000(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS entityfield_entity_fields ON entity_fields(entity_fields);
	`)
	if err != nil {
		return fmt.Errorf("create entityfield_entity_fields index: %w", err)
	}
	return nil
}

func Down20261229120000(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DROP INDEX IF EXISTS entityfield_entity_fields;`)
	if err != nil {
		return fmt.Errorf("drop entityfield_entity_fields index: %w", err)
	}
	return nil
}
