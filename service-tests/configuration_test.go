//go:build servicetest

package servicetests

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Scenario "Default port" (GAC_HTTP_PORT unset → port 8080) is covered by the unit test
// TestDefaultPort in internal/platform/config, which run() in cmd/gac uses unchanged. A service
// test would have to bind the fixed port 8080, which clashes on shared machines and CI runners.

func TestPortFromTheEnvironment(t *testing.T) {
	t.Parallel()
	port := freePort(t)
	gac := startGac(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(port),
		"GAC_DATABASE_URL": newDatabase(t).url,
	})
	gac.waitLive(t)
	status, _, err := getURL("http://127.0.0.1:" + strconv.Itoa(port) + "/health/live")
	if err != nil || status != http.StatusOK {
		t.Fatalf("GET /health/live on port %d = %d, %v; want 200", port, status, err)
	}
}

func assertRejectedAtStartup(t *testing.T, env map[string]string, variable string) {
	t.Helper()
	gac := startGac(t, env)
	if code := gac.assertNeverListensUntilExit(t, 10*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
	if !strings.Contains(gac.stderr.String(), variable) {
		t.Errorf("stderr does not mention %s:\n%s", variable, gac.stderr.String())
	}
}

func TestMissingDatabaseURL(t *testing.T) {
	t.Parallel()
	for name, env := range map[string]map[string]string{
		"unset": {"GAC_HTTP_PORT": strconv.Itoa(freePort(t))},
		"empty": {"GAC_HTTP_PORT": strconv.Itoa(freePort(t)), "GAC_DATABASE_URL": ""},
	} {
		t.Run(name, func(t *testing.T) {
			assertRejectedAtStartup(t, env, "GAC_DATABASE_URL")
		})
	}
}

func TestMalformedDatabaseURL(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
		"GAC_DATABASE_URL": "postgres://%zz",
	}, "GAC_DATABASE_URL")
}

func TestNonNumericPort(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, map[string]string{
		"GAC_HTTP_PORT":    "http",
		"GAC_DATABASE_URL": newDatabase(t).url,
	}, "GAC_HTTP_PORT")
}

func TestPortOutOfRange(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, map[string]string{
		"GAC_HTTP_PORT":    "70000",
		"GAC_DATABASE_URL": newDatabase(t).url,
	}, "GAC_HTTP_PORT")
}
