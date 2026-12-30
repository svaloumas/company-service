// Command company-service runs the company REST API.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/svaloumas/company-service/internal/auth"
	"github.com/svaloumas/company-service/internal/company"
	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/httpx"
	"github.com/svaloumas/company-service/internal/outbox"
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
	case "create-user":
		return createUser(ctx, cfg, flag.Args()[1:])
	default:
		return fmt.Errorf("unknown command %q, use serve, migrate or create-user", command)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	prometheus.MustRegister(outbox.NewOldestUnsentMetric(pool))

	authService, err := newAuthService(pool, cfg)
	if err != nil {
		return err
	}

	publisher, err := outbox.NewKafkaPublisher(cfg.Kafka)
	if err != nil {
		return err
	}
	defer publisher.Close()

	// The relay stops together with the server. Wait for it, so that it can save
	// its progress before the connections close.
	ctx, stop := context.WithCancel(ctx)
	var relay sync.WaitGroup
	relay.Go(func() { outbox.NewRelay(pool, publisher).Run(ctx) })
	defer func() {
		stop()
		relay.Wait()
	}()

	return httpx.Run(ctx, cfg.HTTP, httpx.Middleware(registerRoutes(pool, authService), cfg.HTTP.RequestTimeout))
}

// createUser adds a user with the password in the first line of the standard input.
func createUser(ctx context.Context, cfg config.Config, args []string) error {
	flags := flag.NewFlagSet("create-user", flag.ExitOnError)
	email := flags.String("email", "", "email of the new user")
	_ = flags.Parse(args) // exits on error

	fmt.Fprint(os.Stderr, "Password: ")
	input := bufio.NewScanner(os.Stdin)
	if !input.Scan() {
		return errors.Join(errors.New("no password in the standard input"), input.Err())
	}

	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	authService, err := newAuthService(pool, cfg)
	if err != nil {
		return err
	}
	if err := authService.CreateUser(ctx, *email, input.Text()); err != nil {
		return err
	}
	slog.InfoContext(ctx, "user created")
	return nil
}

func newAuthService(pool *pgxpool.Pool, cfg config.Config) (*auth.Service, error) {
	return auth.NewService(auth.NewPostgresRepository(pool), auth.NewTokens(cfg.JWT))
}

func registerRoutes(pool *pgxpool.Pool, authService *auth.Service) http.Handler {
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

	mux.Handle("GET /metrics", promhttp.Handler())

	auth.NewHandler(authService).Register(mux)

	repo := company.NewPostgresRepository(pool)
	company.NewHandler(company.NewService(repo)).Register(mux, authService.Authenticate)

	return mux
}
