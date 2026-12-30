package config

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const validConfigFile = `
log:
  level: warn
http:
  addr: ":8080"
  read_timeout: 5s
  write_timeout: 10s
  idle_timeout: 60s
  request_timeout: 8s
  shutdown_timeout: 15s
database:
  max_conns: 10
  query_timeout: 5s
jwt:
  issuer: test-issuer
  audience: test-audience
  ttl: 15m
kafka:
  brokers: ["localhost:9092"]
  topic: test-topic
`

const (
	databaseURL = "postgres://localhost/company"
	jwtSecret   = "0123456789abcdef0123456789abcdef"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", jwtSecret)

	want := Config{
		Log: Log{Level: slog.LevelWarn},
		HTTP: HTTP{
			Addr:            ":8080",
			ReadTimeout:     5 * time.Second,
			WriteTimeout:    10 * time.Second,
			IdleTimeout:     60 * time.Second,
			RequestTimeout:  8 * time.Second,
			ShutdownTimeout: 15 * time.Second,
		},
		Database: Database{
			URL:          databaseURL,
			MaxConns:     10,
			QueryTimeout: 5 * time.Second,
		},
		JWT: JWT{
			Secret:   jwtSecret,
			Issuer:   "test-issuer",
			Audience: "test-audience",
			TTL:      15 * time.Minute,
		},
		Kafka: Kafka{
			Brokers: []string{"localhost:9092"},
			Topic:   "test-topic",
		},
	}

	got, err := Load(writeFile(t, validConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadEnvironmentOverridesFile(t *testing.T) {
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", jwtSecret)
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("HTTP_READ_TIMEOUT", "1s")

	got, err := Load(writeFile(t, validConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if got.Log.Level != slog.LevelDebug {
		t.Errorf("log level: got %v, want %v", got.Log.Level, slog.LevelDebug)
	}
	if got.HTTP.Addr != ":9090" {
		t.Errorf("addr: got %q, want %q", got.HTTP.Addr, ":9090")
	}
	if got.HTTP.ReadTimeout != time.Second {
		t.Errorf("read timeout: got %v, want %v", got.HTTP.ReadTimeout, time.Second)
	}
	if got.HTTP.WriteTimeout != 10*time.Second {
		t.Errorf("write timeout: got %v, want the value from the file", got.HTTP.WriteTimeout)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name         string
		file         string
		env          map[string]string
		wantedErrors []string
	}{
		{
			name:         "unknown setting",
			file:         strings.Replace(validConfigFile, "read_timeout", "read_timeot", 1),
			wantedErrors: []string{"read_timeot"},
		},
		{
			name:         "invalid value in file",
			file:         strings.Replace(validConfigFile, "5s", "soon", 1),
			wantedErrors: []string{"parse config file", "soon"},
		},
		{
			name:         "invalid value in environment",
			file:         validConfigFile,
			env:          map[string]string{"HTTP_READ_TIMEOUT": "soon"},
			wantedErrors: []string{"parse environment", "ReadTimeout"},
		},
		{
			name:         "short jwt secret",
			file:         validConfigFile,
			env:          map[string]string{"DATABASE_URL": databaseURL, "JWT_SECRET": jwtSecret[1:]},
			wantedErrors: []string{"JWT_SECRET"},
		},
		{
			name:         "database url in file",
			file:         strings.Replace(validConfigFile, "  max_conns", "  url: postgres://localhost/company\n  max_conns", 1),
			wantedErrors: []string{"parse config file", "url"},
		},
		{
			name: "all invalid settings are reported",
			file: "http:\n  addr: localhost\n  read_timeout: -1s\n",
			wantedErrors: []string{
				"http.addr", "http.read_timeout", "http.write_timeout",
				"http.idle_timeout", "http.request_timeout", "http.shutdown_timeout",
				"DATABASE_URL", "database.max_conns", "database.query_timeout",
				"JWT_SECRET", "jwt.issuer", "jwt.audience", "jwt.ttl",
				"kafka.brokers", "kafka.topic",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			_, err := Load(writeFile(t, tt.file))
			if err == nil {
				t.Fatal("got no error")
			}
			for _, wantedErr := range tt.wantedErrors {
				if !strings.Contains(err.Error(), wantedErr) {
					t.Errorf("error %q does not mention %q", err, wantedErr)
				}
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want %v", err, fs.ErrNotExist)
	}
}
