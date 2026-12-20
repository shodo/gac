package config_test

import (
	"strings"
	"testing"

	"github.com/shodo/gac/internal/platform/config"
)

const validURL = "postgres://gac:s3cret@localhost:5432/gac"

func env(vars map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestPortFromTheEnvironment(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		config.EnvHTTPPort:    "9090",
		config.EnvDatabaseURL: validURL,
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPPort() != 9090 {
		t.Errorf("HTTPPort() = %d, want 9090", cfg.HTTPPort())
	}
	if cfg.DatabaseURL() != validURL {
		t.Errorf("DatabaseURL() = %q, want %q", cfg.DatabaseURL(), validURL)
	}
}

func TestDefaultPort(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"unset": {config.EnvDatabaseURL: validURL},
		"empty": {config.EnvDatabaseURL: validURL, config.EnvHTTPPort: ""},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := config.Load(env(vars))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.HTTPPort() != 8080 {
				t.Errorf("HTTPPort() = %d, want 8080", cfg.HTTPPort())
			}
		})
	}
}

func TestInvalidPort(t *testing.T) {
	cases := map[string]string{
		"Non-numeric port":  "http",
		"Port out of range": "70000",
		"Port zero":         "0",
		"Negative port":     "-1",
		"Huge port":         "99999999999999999999",
	}
	for name, port := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				config.EnvHTTPPort:    port,
				config.EnvDatabaseURL: validURL,
			}))
			if err == nil {
				t.Fatalf("Load accepted %s=%q", config.EnvHTTPPort, port)
			}
			if !strings.Contains(err.Error(), config.EnvHTTPPort) {
				t.Errorf("error %q does not mention %s", err, config.EnvHTTPPort)
			}
		})
	}
}

func TestMissingDatabaseURL(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"unset": {},
		"empty": {config.EnvDatabaseURL: ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(env(vars))
			if err == nil {
				t.Fatal("Load accepted a missing database URL")
			}
			if !strings.Contains(err.Error(), config.EnvDatabaseURL) {
				t.Errorf("error %q does not mention %s", err, config.EnvDatabaseURL)
			}
		})
	}
}
