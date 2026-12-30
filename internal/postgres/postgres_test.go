package postgres_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/svaloumas/company-service/internal/postgres"
	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

const insertCompany = `
	INSERT INTO companies (id, name, description, employees, registered, type)
	VALUES ($1, $2, $3, $4, true, $5)`

func TestPostgres(t *testing.T) {
	pool, cfg := pgtest.Start(t)

	insert := func(name, description string, employees int, companyType string) error {
		_, err := pool.Exec(t.Context(), insertCompany,
			uuid.New().String(), name, description, employees, companyType)
		return err
	}

	t.Run("several processes can migrate at the same time", func(t *testing.T) {
		// Undo the migration, so that all of them find it pending.
		if _, err := pool.Exec(t.Context(), "DROP TABLE companies, users, company_events; DELETE FROM goose_db_version WHERE version_id > 0"); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if err := postgres.Migrate(t.Context(), cfg.URL); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	})

	t.Run("queries and silent transactions have a time limit", func(t *testing.T) {
		for setting, want := range map[string]string{
			"statement_timeout":                   "5s",
			"idle_in_transaction_session_timeout": "1min",
		} {
			var got string
			if err := pool.QueryRow(t.Context(), "SELECT current_setting($1)", setting).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s: got %s, want %s", setting, got, want)
			}
		}
	})

	t.Run("limits count characters and not bytes", func(t *testing.T) {
		if err := insert(strings.Repeat("Ω", 15), strings.Repeat("Ω", 3000), 0, "NonProfit"); err != nil {
			t.Error(err)
		}
	})

	t.Run("bad data is rejected", func(t *testing.T) {
		tests := []struct {
			name        string
			company     string
			description string
			employees   int
			companyType string
			constraint  string
		}{
			{"empty name", "", "", 1, "NonProfit", "companies_name_check"},
			{"long name", strings.Repeat("a", 16), "", 1, "NonProfit", "companies_name_check"},
			{"long description", "bad", strings.Repeat("a", 3001), 1, "NonProfit", "companies_description_check"},
			{"negative employees", "bad", "", -1, "NonProfit", "companies_employees_check"},
			{"too many employees", "bad", "", 10_000_001, "NonProfit", "companies_employees_check"},
			{"unknown type", "bad", "", 1, "Startup", "companies_type_check"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := insert(tt.company, tt.description, tt.employees, tt.companyType)
				wantConstraint(t, err, tt.constraint)
			})
		}
	})

	t.Run("name is unique until the company is deleted", func(t *testing.T) {
		if err := insert("test-company", "", 1, "NonProfit"); err != nil {
			t.Fatal(err)
		}
		wantConstraint(t, insert("TEST-COMPANY", "", 1, "NonProfit"), "companies_name_unique")

		if _, err := pool.Exec(t.Context(), "UPDATE companies SET deleted_at = now() WHERE name = 'test-company'"); err != nil {
			t.Fatal(err)
		}
		if err := insert("TEST-COMPANY", "", 1, "NonProfit"); err != nil {
			t.Errorf("reuse the name of a deleted company: %v", err)
		}
	})
}

func wantConstraint(t *testing.T, err error, constraint string) {
	t.Helper()

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != constraint {
		t.Errorf("got %v, want a violation of %s", err, constraint)
	}
}
