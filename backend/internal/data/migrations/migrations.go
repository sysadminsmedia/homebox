// Package migrations
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"

	"github.com/pressly/goose/v3"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

//go:embed all:postgres
var postgresFiles embed.FS

//go:embed all:sqlite3
var sqliteFiles embed.FS

// Migrations returns the embedded file system containing the SQL migration files
// for the specified SQL dialect. It uses the "embed" package to include the
// migration files in the binary at build time. The function takes a string
// parameter "dialect" which specifies the SQL dialect to use. It returns an
// embedded file system containing the migration files for the specified dialect.
func Migrations(dialect string) (embed.FS, error) {
	switch dialect {
	case config.DriverPostgres:
		return postgresFiles, nil
	case config.DriverSqlite3:
		return sqliteFiles, nil
	default:
		log.Error().Str("dialect", dialect).Msg("unknown sql dialect")
		return embed.FS{}, fmt.Errorf("unknown sql dialect: %s", dialect)
	}
	// This should never get hit, but just in case
}

// Up brings the database to the latest schema by applying all pending goose
// migrations for the given driver. Always use it instead of calling goose
// directly, since old SQLite databases need preparing first.
//
// The Go migrations must be registered by importing the postgres and sqlite3
// subpackages.
func Up(ctx context.Context, db *sql.DB, driver string) error {
	migrationsFs, err := Migrations(driver)
	if err != nil {
		return fmt.Errorf("failed to get migrations for %s: %w", driver, err)
	}
	goose.SetBaseFS(migrationsFs)
	if err := goose.SetDialect(driver); err != nil {
		return fmt.Errorf("unsupported database driver: %s: %w", driver, err)
	}

	if driver == config.DriverSqlite3 {
		if err := prepareLegacySqlite(ctx, db); err != nil {
			return fmt.Errorf("failed to prepare legacy sqlite database: %w", err)
		}
	}

	return goose.UpContext(ctx, db, driver)
}
