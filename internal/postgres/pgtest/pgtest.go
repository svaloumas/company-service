// Package pgtest starts a real PostgreSQL for the integration tests.
package pgtest

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/postgres"
)

// Start runs PostgreSQL in a container, applies the migrations and returns a
// pool with its settings. Everything is removed when the test ends.
func Start(t *testing.T) (*pgxpool.Pool, config.Database) {
	t.Helper()

	container, err := tcpostgres.Run(t.Context(), "postgres:18.7-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatal(err)
	}

	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Database{URL: url, MaxConns: 5, QueryTimeout: 5 * time.Second}

	if err := postgres.Migrate(t.Context(), cfg.URL); err != nil {
		t.Fatal(err)
	}

	pool, err := postgres.NewPool(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, cfg
}
