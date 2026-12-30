package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/postgres"
)

func TestHealthChecksWithDatabaseDown(t *testing.T) {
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
	for path, want := range map[string]int{
		"/livez":  http.StatusOK,
		"/readyz": http.StatusServiceUnavailable,
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}
