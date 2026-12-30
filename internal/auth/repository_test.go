package auth

import (
	"errors"
	"testing"
	"uuid"

	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

func TestPostgresRepository(t *testing.T) {
	pool, _ := pgtest.Start(t)
	repo := NewPostgresRepository(pool)

	want := User{ID: uuid.NewV7(), Email: "Stef@example.com", PasswordHash: "hash"}
	if err := repo.Create(t.Context(), want); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetByEmail(t.Context(), "stef@EXAMPLE.com")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if _, err := repo.GetByEmail(t.Context(), "other@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown email: got %v, want %v", err, ErrUserNotFound)
	}

	err = repo.Create(t.Context(), User{ID: uuid.NewV7(), Email: "stef@example.com", PasswordHash: "hash"})
	if !errors.Is(err, ErrEmailTaken) {
		t.Errorf("same email: got %v, want %v", err, ErrEmailTaken)
	}
}
