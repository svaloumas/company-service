package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/svaloumas/company-service/internal/config"
)

// stopDuringRequest stops the server while a request is running handler.
// It returns the errors seen by the client and by the server.
func stopDuringRequest(t *testing.T, timeout time.Duration, handler http.HandlerFunc) (clientErr, serverErr error) {
	t.Helper()

	ln := listen(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, config.HTTP{ShutdownTimeout: timeout}, ln,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				stop()
				handler(w, r)
			}))
	}()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, clientErr := http.DefaultClient.Do(req)
	if clientErr == nil {
		_ = res.Body.Close()
	}
	return clientErr, <-served
}

func listen(t *testing.T) net.Listener {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestShutdownWaitsForRunningRequests(t *testing.T) {
	clientErr, serverErr := stopDuringRequest(t, 5*time.Second, func(http.ResponseWriter, *http.Request) {
		time.Sleep(100 * time.Millisecond)
	})
	if clientErr != nil {
		t.Errorf("client: %v", clientErr)
	}
	if serverErr != nil {
		t.Errorf("server: %v", serverErr)
	}
}

func TestShutdownGivesUpAfterTimeout(t *testing.T) {
	clientErr, serverErr := stopDuringRequest(t, 50*time.Millisecond, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // runs until the server closes the connection
	})
	if clientErr == nil {
		t.Error("client: got no error, want a closed connection")
	}
	if !errors.Is(serverErr, context.DeadlineExceeded) {
		t.Errorf("server: got %v, want %v", serverErr, context.DeadlineExceeded)
	}
}

func TestRunReportsAddressInUse(t *testing.T) {
	cfg := config.HTTP{Addr: listen(t).Addr().String()}
	if err := Run(t.Context(), cfg, http.NotFoundHandler()); err == nil {
		t.Error("got no error")
	}
}
