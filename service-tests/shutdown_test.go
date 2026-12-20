//go:build servicetest

package servicetests

import (
	"syscall"
	"testing"
	"time"
)

const sigterm = syscall.SIGTERM

func TestShutdownOnSIGTERM(t *testing.T) {
	t.Parallel()
	gac := startReadyGac(t, newDatabase(t))
	gac.signal(t, sigterm)
	if code := gac.waitExit(t, 10*time.Second); code != 0 {
		t.Errorf("gac exited %d, want 0\nstderr:\n%s", code, gac.stderr.String())
	}
	if accepting(gac.port) {
		t.Errorf("port %d still accepts connections after shutdown", gac.port)
	}
}
