package company

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

// anyVersion lets Delete delete the company, whatever its version is.
func anyVersion(Company) error { return nil }

func TestPostgresRepository(t *testing.T) {
	pool, _ := pgtest.Start(t)
	repo := NewPostgresRepository(pool)

	create := func(t *testing.T, name string) Company {
		t.Helper()

		c, err := repo.Create(t.Context(), Company{
			ID: uuid.NewV7(), Name: name, Description: "first", Employees: 10, Registered: true, Type: SoleProprietorship,
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	rename := func(name string) func(*Company) (bool, error) {
		return func(c *Company) (bool, error) {
			c.Name = name
			return true, nil
		}
	}

	t.Run("create and get", func(t *testing.T) {
		created := create(t, "create")

		if created.Version != 1 {
			t.Errorf("version: got %d, want 1", created.Version)
		}
		if created.CreatedAt.IsZero() || created.CreatedAt != created.UpdatedAt {
			t.Errorf("timestamps: got %v and %v, want the same time", created.CreatedAt, created.UpdatedAt)
		}

		want := Company{
			ID: created.ID, Name: "create", Description: "first", Employees: 10, Registered: true, Type: SoleProprietorship,
			Version: created.Version, CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
		}
		if created != want {
			t.Errorf("created: got %+v, want %+v", created, want)
		}

		got, err := repo.Get(t.Context(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("update", func(t *testing.T) {
		created := create(t, "update")

		updated, err := repo.Update(t.Context(), created.ID, func(c *Company) (bool, error) {
			c.Name, c.Description, c.Employees, c.Registered, c.Type = "updated", "", 0, false, NonProfit
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}

		want := Company{
			ID: created.ID, Name: "updated", Type: NonProfit,
			Version: 2, CreatedAt: created.CreatedAt, UpdatedAt: updated.UpdatedAt,
		}
		if updated != want {
			t.Errorf("updated: got %+v, want %+v", updated, want)
		}
		if !updated.UpdatedAt.After(created.UpdatedAt) {
			t.Errorf("updated at %v, want it after %v", updated.UpdatedAt, created.UpdatedAt)
		}
		wantStored(t, repo, want)
	})

	t.Run("update without a change or with an error stores nothing", func(t *testing.T) {
		created := create(t, "no change")
		errChange := errors.New("change failed")

		for _, want := range []error{nil, errChange} {
			_, err := repo.Update(t.Context(), created.ID, func(c *Company) (bool, error) {
				c.Employees = 99
				return false, want
			})
			if !errors.Is(err, want) {
				t.Errorf("got %v, want %v", err, want)
			}
			wantStored(t, repo, created)
		}
	})

	t.Run("name is taken", func(t *testing.T) {
		create(t, "taken")
		other := create(t, "other")

		if _, err := repo.Create(t.Context(), Company{ID: uuid.NewV7(), Name: "TAKEN", Type: NonProfit}); !errors.Is(err, ErrNameTaken) {
			t.Errorf("create: got %v, want %v", err, ErrNameTaken)
		}
		if _, err := repo.Update(t.Context(), other.ID, rename("Taken")); !errors.Is(err, ErrNameTaken) {
			t.Errorf("update: got %v, want %v", err, ErrNameTaken)
		}
		wantStored(t, repo, other)
	})

	t.Run("deleted company is not found", func(t *testing.T) {
		deleted := create(t, "deleted")
		if err := repo.Delete(t.Context(), deleted.ID, anyVersion); err != nil {
			t.Fatal(err)
		}

		if _, err := repo.Get(t.Context(), deleted.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("get: got %v, want %v", err, ErrNotFound)
		}
		if _, err := repo.Update(t.Context(), deleted.ID, rename("back")); !errors.Is(err, ErrNotFound) {
			t.Errorf("update: got %v, want %v", err, ErrNotFound)
		}
		if err := repo.Delete(t.Context(), deleted.ID, anyVersion); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete: got %v, want %v", err, ErrNotFound)
		}

		create(t, "deleted") // the name is free again
	})

	t.Run("updates at the same time are both kept", func(t *testing.T) {
		created := create(t, "together")
		second := make(chan error, 1)

		_, err := repo.Update(t.Context(), created.ID, func(c *Company) (bool, error) {
			// The second update starts while the first one is still running.
			go func() {
				_, err := repo.Update(t.Context(), created.ID, rename("renamed"))
				second <- err
			}()
			time.Sleep(200 * time.Millisecond)

			c.Employees = 50
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := <-second; err != nil {
			t.Fatal(err)
		}

		got, err := repo.Get(t.Context(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "renamed" || got.Employees != 50 || got.Version != 3 {
			t.Errorf("got name %q, employees %d, version %d, want renamed, 50, 3", got.Name, got.Employees, got.Version)
		}
	})

	t.Run("a patch or delete that waits for another update sees the new version and fails", func(t *testing.T) {
		service := NewService(repo)
		changes := map[string]func(id uuid.UUID, version *int64) error{
			"patch": func(id uuid.UUID, version *int64) error {
				_, err := service.Patch(t.Context(), id, version, func(in *Input) error { *in.Employees = 99; return nil })
				return err
			},
			"delete": func(id uuid.UUID, version *int64) error {
				return service.Delete(t.Context(), id, version)
			},
		}
		for name, change := range changes {
			created := create(t, "version "+name)
			second := make(chan error, 1)

			updated, err := repo.Update(t.Context(), created.ID, func(c *Company) (bool, error) {
				// The second change starts while this one is still running.
				go func() { second <- change(created.ID, &created.Version) }()
				time.Sleep(200 * time.Millisecond)

				c.Employees = 50
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := <-second; !errors.Is(err, ErrVersionChanged) {
				t.Errorf("%s: got %v, want %v", name, err, ErrVersionChanged)
			}
			wantStored(t, repo, updated)
		}
	})

	testEvents(t, pool)
}

func wantStored(t *testing.T, repo *PostgresRepository, want Company) {
	t.Helper()

	got, err := repo.Get(t.Context(), want.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("stored: got %+v, want %+v", got, want)
	}
}
