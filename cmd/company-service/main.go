// Command company-service runs the company REST API.
package main

import (
	"flag"
	"log/slog"
	"os"

	"github.com/svaloumas/company-service/internal/config"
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

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.Log.Level}))
	slog.SetDefault(logger)

	slog.Info("starting company service", "addr", cfg.HTTP.Addr)
	return nil
}
