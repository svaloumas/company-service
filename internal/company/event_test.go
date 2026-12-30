package company

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testEvents is part of TestPostgresRepository, to use the same database.
func testEvents(t *testing.T, pool *pgxpool.Pool) {
	repo := NewPostgresRepository(pool)

	t.Run("every change saves an event", func(t *testing.T) {
		created, err := repo.Create(t.Context(), Company{ID: uuid.NewV7(), Name: "events", Employees: 1, Type: NonProfit})
		if err != nil {
			t.Fatal(err)
		}
		updated, err := repo.Update(t.Context(), created.ID, func(c *Company) (bool, error) {
			c.Employees = 2
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = repo.Update(t.Context(), created.ID, func(*Company) (bool, error) { return false, nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Delete(t.Context(), created.ID, anyVersion); err != nil {
			t.Fatal(err)
		}
		if err := repo.Delete(t.Context(), created.ID, anyVersion); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second delete: got %v, want %v", err, ErrNotFound)
		}

		got := storedEvents(t, pool, created.ID)
		if len(got) != 3 {
			t.Fatalf("got %d events, want 3: %+v", len(got), got)
		}

		deleted := updated
		deleted.Version, deleted.UpdatedAt = 3, got[2].Company.UpdatedAt
		want := []event{
			{ID: got[0].ID, Type: eventCreated, OccurredAt: created.UpdatedAt, Company: created},
			{ID: got[1].ID, Type: eventUpdated, OccurredAt: updated.UpdatedAt, Company: updated},
			{ID: got[2].ID, Type: eventDeleted, OccurredAt: deleted.UpdatedAt, Company: deleted},
		}
		if !slices.Equal(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		if !deleted.UpdatedAt.After(updated.UpdatedAt) {
			t.Errorf("deleted at %v, want it after %v", deleted.UpdatedAt, updated.UpdatedAt)
		}
	})

	t.Run("a change is not saved without its event", func(t *testing.T) {
		existing, err := repo.Create(t.Context(), Company{ID: uuid.NewV7(), Name: "atomic", Employees: 1, Type: NonProfit})
		if err != nil {
			t.Fatal(err)
		}

		// Make saving an event fail.
		if _, err := pool.Exec(t.Context(), "ALTER TABLE company_events RENAME TO hidden"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := pool.Exec(t.Context(), "ALTER TABLE hidden RENAME TO company_events"); err != nil {
				t.Fatal(err)
			}
		}()

		other := Company{ID: uuid.NewV7(), Name: "not saved", Type: NonProfit}
		if _, err := repo.Create(t.Context(), other); err == nil {
			t.Error("create: got no error")
		}
		if _, err := repo.Get(t.Context(), other.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("the company was created: %v", err)
		}

		if _, err := repo.Update(t.Context(), existing.ID, func(c *Company) (bool, error) {
			c.Employees = 2
			return true, nil
		}); err == nil {
			t.Error("update: got no error")
		}
		if err := repo.Delete(t.Context(), existing.ID, anyVersion); err == nil {
			t.Error("delete: got no error")
		}
		wantStored(t, repo, existing)
	})
}

func storedEvents(t *testing.T, pool *pgxpool.Pool, companyID uuid.UUID) []event {
	t.Helper()

	rows, err := pool.Query(t.Context(), `
		SELECT payload FROM company_events
		WHERE company_id = $1 AND published_at IS NULL AND event_id = (payload->>'event_id')::uuid
		ORDER BY id`, companyID)
	if err != nil {
		t.Fatal(err)
	}
	payloads, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatal(err)
	}

	events := make([]event, len(payloads))
	for i, payload := range payloads {
		if err := json.Unmarshal(payload, &events[i], json.RejectUnknownMembers(true)); err != nil {
			t.Fatal(err)
		}
	}
	return events
}
