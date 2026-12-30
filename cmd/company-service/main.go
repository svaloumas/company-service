// Command company-service runs the company REST API.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/svaloumas/company-service/internal/company"
	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/httpx"
	"github.com/svaloumas/company-service/internal/postgres"
)

func main() {
	if err := run(); err != nil {
		slog.Error("company service failed to run", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "config.yaml", "path to the configuration file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	logger := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.Log.Level})
	slog.SetDefault(slog.New(httpx.LogHandler{Handler: logger}))

	// gracefully handle server's shutdown on interrupt or termination signals
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command := flag.Arg(0); command {
	case "serve":
		return serve(ctx, cfg)
	case "migrate":
		return postgres.Migrate(ctx, cfg.Database.URL)
	default:
		return fmt.Errorf("unknown command %q, use serve or migrate", command)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	return httpx.Run(ctx, cfg.HTTP, httpx.Middleware(registerRoutes(pool), cfg.HTTP.RequestTimeout))
}

func registerRoutes(pool *pgxpool.Pool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			slog.ErrorContext(ctx, "database is not reachable", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	repo := company.NewPostgresRepository(pool)
	company.NewHandler(company.NewService(repo)).Register(mux)

	return mux
}
