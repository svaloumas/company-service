// Package postgres connects to the database and applies the migrations.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver, needed by goose
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/migrations"
)

// NewPool creates a connection pool. It does not wait for the database, so
// the service can start while the database is down.
func NewPool(ctx context.Context, cfg config.Database) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	poolCfg.MaxConns = cfg.MaxConns
	// PostgreSQL cancels any query that takes longer.
	poolCfg.ConnConfig.RuntimeParams["statement_timeout"] = fmt.Sprintf("%dms", cfg.QueryTimeout.Milliseconds())

	// PostgreSQL ends a transaction, and frees its locks, if the service goes
	// silent in the middle, for example because its machine is lost. The outbox
	// relay is silent while it sends events: for up to 30 seconds, plus 10 for the
	// last one. So this must be more than 40.
	poolCfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "60s"

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	return pool, nil
}

// Migrate applies the migrations that have not been applied yet. It uses a
// connection of its own, because migrations can outlast the query timeout.
func Migrate(ctx context.Context, url string) error {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	// Only one process migrates at a time. The others try every second, for up
	// to 5 minutes, and then find nothing left to apply.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("create migration lock: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}

	applied, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}

	for _, m := range applied {
		slog.InfoContext(ctx, "migration applied", "file", m.Source.Path, "duration_ms", m.Duration.Milliseconds())
	}
	slog.InfoContext(ctx, "database is up to date")
	return nil
}
