package config

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/caarlos0/env/v11"
	"go.yaml.in/yaml/v3"
)

// Config holds all the service settings.
type Config struct {
	Log      Log      `yaml:"log" envPrefix:"LOG_"`
	HTTP     HTTP     `yaml:"http" envPrefix:"HTTP_"`
	Database Database `yaml:"database" envPrefix:"DATABASE_"`
	JWT      JWT      `yaml:"jwt" envPrefix:"JWT_"`
	Kafka    Kafka    `yaml:"kafka" envPrefix:"KAFKA_"`
}

// Log holds the logging settings.
type Log struct {
	Level slog.Level `yaml:"level" env:"LEVEL"` // debug, info, warn or error
}

// HTTP holds the HTTP server settings.
type HTTP struct {
	Addr            string        `yaml:"addr" env:"ADDR"`
	ReadTimeout     time.Duration `yaml:"read_timeout" env:"READ_TIMEOUT"`
	WriteTimeout    time.Duration `yaml:"write_timeout" env:"WRITE_TIMEOUT"`
	IdleTimeout     time.Duration `yaml:"idle_timeout" env:"IDLE_TIMEOUT"`
	RequestTimeout  time.Duration `yaml:"request_timeout" env:"REQUEST_TIMEOUT"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout" env:"SHUTDOWN_TIMEOUT"`
}

// Database holds the PostgreSQL settings.
type Database struct {
	URL          string        `yaml:"-" env:"URL"` // secret, only from the environment
	MaxConns     int32         `yaml:"max_conns" env:"MAX_CONNS"`
	QueryTimeout time.Duration `yaml:"query_timeout" env:"QUERY_TIMEOUT"`
}

// JWT holds the access token settings.
type JWT struct {
	Secret   string        `yaml:"-" env:"SECRET"` // only from the environment
	Issuer   string        `yaml:"issuer" env:"ISSUER"`
	Audience string        `yaml:"audience" env:"AUDIENCE"`
	TTL      time.Duration `yaml:"ttl" env:"TTL"`
}

const minSecretBytes = 32

// Kafka holds the settings for sending events.
type Kafka struct {
	Brokers []string `yaml:"brokers" env:"BROKERS"` // comma-separated
	Topic   string   `yaml:"topic" env:"TOPIC"`
}

// Load reads the settings from the file at path, applies the environment
// variables on top and validates the result.
func Load(path string) (Config, error) {
	var cfg Config

	data, err := os.ReadFile(path) //nolint:gosec // the path needs to be configurable
	if err != nil {
		return Config{}, fmt.Errorf("read config file: %w", err)
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // a typo in the settings or an unknown field is an error
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config file %s: %w", path, err)
	}

	if err := env.Parse(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse environment: %w", err)
	}

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	return cfg, nil
}

func (c Config) validate() error {
	var errs []error

	if _, _, err := net.SplitHostPort(c.HTTP.Addr); err != nil {
		errs = append(errs, fmt.Errorf("http.addr: %w", err))
	}

	timeouts := []struct {
		name  string
		value time.Duration
	}{
		{"http.read_timeout", c.HTTP.ReadTimeout},
		{"http.write_timeout", c.HTTP.WriteTimeout},
		{"http.idle_timeout", c.HTTP.IdleTimeout},
		{"http.request_timeout", c.HTTP.RequestTimeout},
		{"http.shutdown_timeout", c.HTTP.ShutdownTimeout},
		{"database.query_timeout", c.Database.QueryTimeout},
		{"jwt.ttl", c.JWT.TTL},
	}
	for _, t := range timeouts {
		if t.value <= 0 {
			errs = append(errs, fmt.Errorf("%s: must be greater than zero", t.name))
		}
	}

	if c.Database.URL == "" {
		errs = append(errs, errors.New("DATABASE_URL: must be set in the environment"))
	}
	if c.Database.MaxConns <= 0 {
		errs = append(errs, errors.New("database.max_conns: must be greater than zero"))
	}

	if len(c.JWT.Secret) < minSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET: must be set in the environment, with at least %d bytes", minSecretBytes))
	}
	if c.JWT.Issuer == "" {
		errs = append(errs, errors.New("jwt.issuer: must be set"))
	}
	if c.JWT.Audience == "" {
		errs = append(errs, errors.New("jwt.audience: must be set"))
	}

	if len(c.Kafka.Brokers) == 0 {
		errs = append(errs, errors.New("kafka.brokers: must have at least one address"))
	}
	if c.Kafka.Topic == "" {
		errs = append(errs, errors.New("kafka.topic: must be set"))
	}

	return errors.Join(errs...)
}
