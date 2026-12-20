//go:build servicetest

package servicetests

import (
	"strings"
	"testing"
	"time"
)

// unreachableURL points to the compose PostgreSQL host on a port where nothing listens.
func unreachableURL(password string) string {
	return "postgres://gac:" + password + "@postgres:1/gac?sslmode=disable"
}

func TestDatabaseUnreachableAtStartup(t *testing.T) {
	t.Parallel()
	gac := startGac(t, env{"GAC_DATABASE_URL": unreachableURL("gac")}, 8080)
	if code := gac.assertNoHTTPUntilExit(t, 15*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
}

func TestPasswordIsNotPrinted(t *testing.T) {
	t.Parallel()
	gac := startGac(t, env{"GAC_DATABASE_URL": unreachableURL("s3cret")}, 8080)
	if code := gac.waitExit(t, 15*time.Second); code == 0 {
		t.Fatalf("gac exited 0, want non-zero")
	}
	stdout, stderr := gac.logs(t)
	for name, out := range map[string]string{"stdout": stdout, "stderr": stderr} {
		if strings.Contains(out, "s3cret") {
			t.Errorf("%s contains the password:\n%s", name, out)
		}
	}
}
