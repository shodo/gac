//go:build servicetest

package servicetests

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// unreachableURL points to a local port where no PostgreSQL listens.
func unreachableURL(t *testing.T, password string) string {
	return fmt.Sprintf("postgres://gac:%s@127.0.0.1:%d/gac?sslmode=disable", password, freePort(t))
}

func TestDatabaseUnreachableAtStartup(t *testing.T) {
	t.Parallel()
	gac := startGac(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
		"GAC_DATABASE_URL": unreachableURL(t, "gac"),
	})
	if code := gac.assertNeverListensUntilExit(t, 15*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
}

func TestPasswordIsNotPrinted(t *testing.T) {
	t.Parallel()
	gac := startGac(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
		"GAC_DATABASE_URL": unreachableURL(t, "s3cret"),
	})
	if code := gac.waitExit(t, 15*time.Second); code == 0 {
		t.Fatalf("gac exited 0, want non-zero")
	}
	for name, out := range map[string]string{"stdout": gac.stdout.String(), "stderr": gac.stderr.String()} {
		if strings.Contains(out, "s3cret") {
			t.Errorf("%s contains the password:\n%s", name, out)
		}
	}
}
