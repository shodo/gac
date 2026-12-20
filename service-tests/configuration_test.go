//go:build servicetest

package servicetests

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func assertLiveOnPort(t *testing.T, vars env, containerPort int) {
	t.Helper()
	gac := startGac(t, vars, containerPort)
	gac.waitLive(t)
	assertResponse(t, gac, "/health/live", http.StatusOK, liveOK)
}

func TestPortFromTheEnvironment(t *testing.T) {
	t.Parallel()
	assertLiveOnPort(t, env{
		"GAC_HTTP_PORT":    "9090",
		"GAC_DATABASE_URL": newDatabase(t).containerURL,
	}, 9090)
}

func TestDefaultPort(t *testing.T) {
	t.Parallel()
	assertLiveOnPort(t, env{"GAC_DATABASE_URL": newDatabase(t).containerURL}, 8080)
}

// assertRejectedAtStartup checks that gac exits non-zero without ever answering HTTP and that its
// standard error names variable.
func assertRejectedAtStartup(t *testing.T, vars env, containerPort int, variable string) {
	t.Helper()
	gac := startGac(t, vars, containerPort)
	if code := gac.assertNoHTTPUntilExit(t, 15*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
	if _, stderr := gac.logs(t); !strings.Contains(stderr, variable) {
		t.Errorf("stderr does not mention %s:\n%s", variable, stderr)
	}
}

func TestMissingDatabaseURL(t *testing.T) {
	t.Parallel()
	for name, vars := range map[string]env{
		"unset": {},
		"empty": {"GAC_DATABASE_URL": ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertRejectedAtStartup(t, vars, 8080, "GAC_DATABASE_URL")
		})
	}
}

func TestMalformedDatabaseURL(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, env{"GAC_DATABASE_URL": "postgres://%zz"}, 8080, "GAC_DATABASE_URL")
}

func TestNonNumericPort(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, env{
		"GAC_HTTP_PORT":    "http",
		"GAC_DATABASE_URL": newDatabase(t).containerURL,
	}, 8080, "GAC_HTTP_PORT")
}

func TestPortOutOfRange(t *testing.T) {
	t.Parallel()
	assertRejectedAtStartup(t, env{
		"GAC_HTTP_PORT":    "70000",
		"GAC_DATABASE_URL": newDatabase(t).containerURL,
	}, 8080, "GAC_HTTP_PORT")
}
