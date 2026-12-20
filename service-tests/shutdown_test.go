//go:build servicetest

package servicetests

import (
	"testing"
	"time"
)

func TestShutdownOnSIGTERM(t *testing.T) {
	t.Parallel()
	gac := startReadyGac(t, newDatabase(t))
	port, err := gac.hostPort()
	if err != nil {
		t.Fatal(err)
	}

	if took := gac.stop(t); took > 10*time.Second {
		t.Errorf("docker stop took %v, want within 10s", took)
	}
	if code := gac.waitExit(t, 5*time.Second); code != 0 {
		t.Errorf("gac exited %d, want 0", code)
	}
	if status, _, err := getURL("http://127.0.0.1:" + port + "/health/live"); err == nil {
		t.Errorf("port %s still answers HTTP %d after shutdown", port, status)
	}
}
