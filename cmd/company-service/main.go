// Command company-service runs the company REST API.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/httpx"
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

	return httpx.Run(ctx, cfg.HTTP, httpx.Middleware(registerRoutes()))
}

func registerRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
