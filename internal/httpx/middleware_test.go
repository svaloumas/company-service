package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// captureLogs sends the logs to a buffer until the test ends.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	slog.SetDefault(slog.New(LogHandler{slog.NewJSONHandler(&buf, nil)}))
	return &buf
}

func parseLogs(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	var lines []map[string]any
	for line := range strings.Lines(buf.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, fields)
	}
	return lines
}

func send(t *testing.T, path string, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	Middleware(handler, time.Second).ServeHTTP(rec, req)
	return rec
}

func TestMiddlewareLogsRequest(t *testing.T) {
	logs := captureLogs(t)

	res := send(t, "/companies?token=secret", func(w http.ResponseWriter, r *http.Request) {
		slog.InfoContext(r.Context(), "from the handler")
		w.WriteHeader(http.StatusNotFound)
	})

	id := res.Header().Get("X-Request-ID")
	if id == "" {
		t.Fatal("response has no request ID")
	}

	lines := parseLogs(t, logs)
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2: %v", len(lines), lines)
	}
	for _, line := range lines {
		if line["request_id"] != id {
			t.Errorf("request_id: got %v, want %v", line["request_id"], id)
		}
	}

	request := lines[1]
	if request["path"] != "/companies" {
		t.Errorf("path: got %v, want it without the query", request["path"])
	}
	if request["status"] != float64(http.StatusNotFound) {
		t.Errorf("status: got %v, want %d", request["status"], http.StatusNotFound)
	}
}

func TestMiddlewareRecoversFromPanic(t *testing.T) {
	logs := captureLogs(t)

	res := send(t, "/", func(http.ResponseWriter, *http.Request) { panic("private details") })

	if res.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d, want %d", res.Code, http.StatusInternalServerError)
	}
	if strings.Contains(res.Body.String(), "private details") {
		t.Error("the response shows the panic to the client")
	}

	lines := parseLogs(t, logs)
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2: %v", len(lines), lines)
	}
	if lines[0]["panic"] != "private details" || lines[0]["stack"] == nil {
		t.Errorf("panic is not logged with its stack: %v", lines[0])
	}
	if lines[1]["status"] != float64(http.StatusInternalServerError) {
		t.Errorf("logged status: got %v, want %d", lines[1]["status"], http.StatusInternalServerError)
	}
}

func TestLogLevel(t *testing.T) {
	tests := []struct {
		path   string
		status int
		want   slog.Level
	}{
		{"/companies", 200, slog.LevelInfo},
		{"/companies", 404, slog.LevelInfo},
		{"/companies", 500, slog.LevelError},
		{"/livez", 200, slog.LevelDebug},
		{"/readyz", 200, slog.LevelDebug},
		{"/metrics", 200, slog.LevelDebug},
		{"/readyz", 503, slog.LevelError},
	}
	for _, tt := range tests {
		if got := logLevel(tt.path, tt.status); got != tt.want {
			t.Errorf("%s %d: got %v, want %v", tt.path, tt.status, got, tt.want)
		}
	}
}

func TestTimeoutCancelsTheContext(t *testing.T) {
	handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		WriteError(w, r, r.Context().Err())
	}), 10*time.Millisecond)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("got %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}
