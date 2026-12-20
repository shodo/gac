package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func lookup(vars map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func assertStartupFails(t *testing.T, vars map[string]string, mention string) {
	t.Helper()
	var stderr bytes.Buffer
	if code := run(context.Background(), lookup(vars), &stderr); code == 0 {
		t.Fatalf("run exited 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), mention) {
		t.Errorf("stderr does not mention %s: %s", mention, stderr.String())
	}
}

func TestMissingDatabaseURL(t *testing.T) {
	assertStartupFails(t, map[string]string{}, "GAC_DATABASE_URL")
}

func TestNonNumericPort(t *testing.T) {
	assertStartupFails(t, map[string]string{
		"GAC_HTTP_PORT":    "http",
		"GAC_DATABASE_URL": "postgres://gac:s3cret@localhost:5432/gac",
	}, "GAC_HTTP_PORT")
}

func TestMalformedDatabaseURL(t *testing.T) {
	assertStartupFails(t, map[string]string{"GAC_DATABASE_URL": "postgres://%zz"}, "GAC_DATABASE_URL")
}
