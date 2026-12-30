// Package pgtest gives each test a PostgreSQL database of its own.
package pgtest

import (
	"cmp"
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/postgres"
)

// defaultURL is the database of "make up", with the values of .env.example.
const defaultURL = "postgres://company:company@localhost:5432/company?sslmode=disable" //nolint:gosec // local development only

// Start creates a new database in the PostgreSQL of "make up", applies the
// migrations and returns a pool with its settings. The database is dropped when
// the test ends. TEST_DATABASE_URL can point to a different PostgreSQL.
func Start(t *testing.T) (*pgxpool.Pool, config.Database) {
	t.Helper()

	dbURL, err := url.Parse(cmp.Or(os.Getenv("TEST_DATABASE_URL"), defaultURL))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(t.Context(), dbURL.String())
	if err != nil {
		t.Fatalf("PostgreSQL is not reachable, run \"make up\" first: %v", err)
	}

	name := "test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background() // t.Context() is already cancelled here
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})

	dbURL.Path = name
	cfg := config.Database{URL: dbURL.String(), MaxConns: 5, QueryTimeout: 5 * time.Second}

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
