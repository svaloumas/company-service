package httpx

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/svaloumas/company-service/internal/config"
)

// Run starts the server and gracefully shuts it down on context cancellation.
func Run(ctx context.Context, cfg config.HTTP, handler http.Handler) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("start http server error: %w", err)
	}

	return serve(ctx, cfg, ln, handler)
}

func serve(ctx context.Context, cfg config.HTTP, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
		ErrorLog:     slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	slog.InfoContext(ctx, "http server started", "addr", ln.Addr().String())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve http error: %w", err)
	case <-ctx.Done():
	}

	slog.InfoContext(ctx, "gracefully stopping http server...")

	// create a new context with a timeout for the shutdown process, the previous is cancelled
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // cut off the requests that did not finish in time
		return fmt.Errorf("failed to shut down http server: %w", err)
	}

	slog.InfoContext(ctx, "http server stopped")
	return nil
}
