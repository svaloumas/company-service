package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/postgres"
)

func TestRoutesWithDatabaseDown(t *testing.T) {
	pool, err := postgres.NewPool(t.Context(), config.Database{
		URL:          "postgres://localhost:1/company",
		MaxConns:     1,
		QueryTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	authService, err := newAuthService(pool, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	routes := registerRoutes(pool, authService)
	company := "/api/v1/companies/" + uuid.New().String()

	tests := []struct {
		method string
		path   string
		want   int
	}{
		{"GET", "/livez", http.StatusOK},
		{"GET", "/readyz", http.StatusServiceUnavailable},

		// Writing needs a token. Reading does not, so it gets to the database.
		{"POST", "/api/v1/companies", http.StatusUnauthorized},
		{"PATCH", company, http.StatusUnauthorized},
		{"DELETE", company, http.StatusUnauthorized},
		{"GET", company, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil))
		if rec.Code != tt.want {
			t.Errorf("%s %s: got %d, want %d", tt.method, tt.path, rec.Code, tt.want)
		}
	}
}
