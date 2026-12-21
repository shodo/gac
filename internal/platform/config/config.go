// Package config builds gac's runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
)

// Environment variables read by gac.
const (
	EnvHTTPPort    = "GAC_HTTP_PORT"
	EnvDatabaseURL = "GAC_DATABASE_URL"
)

// DefaultHTTPPort is used when GAC_HTTP_PORT is unset or empty.
const DefaultHTTPPort = 8080

// Valid TCP port range for GAC_HTTP_PORT.
const (
	minHTTPPort = 1
	maxHTTPPort = 65535
)

// Config is gac's validated runtime configuration. It is a value object: build it with Load.
type Config struct {
	httpPort    int
	databaseURL string
}

// Load reads the configuration through lookup (os.LookupEnv in production) and validates it.
// Errors name the offending variable and never contain the database URL.
func Load(lookup func(string) (string, bool)) (Config, error) {
	port, err := httpPort(lookup)
	if err != nil {
		return Config{}, err
	}
	url, _ := lookup(EnvDatabaseURL)
	if url == "" {
		return Config{}, fmt.Errorf("%s is required", EnvDatabaseURL)
	}
	return Config{httpPort: port, databaseURL: url}, nil
}

func httpPort(lookup func(string) (string, bool)) (int, error) {
	raw, _ := lookup(EnvHTTPPort)
	if raw == "" {
		return DefaultHTTPPort, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange) {
			return 0, fmt.Errorf("%s must be between %d and %d, got %q", EnvHTTPPort, minHTTPPort, maxHTTPPort, raw)
		}
		return 0, fmt.Errorf("%s must be an integer, got %q", EnvHTTPPort, raw)
	}
	if port < minHTTPPort || port > maxHTTPPort {
		return 0, fmt.Errorf("%s must be between %d and %d, got %d", EnvHTTPPort, minHTTPPort, maxHTTPPort, port)
	}
	return port, nil
}

// HTTPPort is the TCP port gac listens on.
func (c Config) HTTPPort() int { return c.httpPort }

// DatabaseURL is the PostgreSQL connection string. It may contain a password: never log it.
func (c Config) DatabaseURL() string { return c.databaseURL }
