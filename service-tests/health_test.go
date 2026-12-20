//go:build servicetest

package servicetests

import (
	"net/http"
	"testing"
	"time"
)

const (
	liveOK           = `{"status":"ok"}`
	readyOK          = `{"status":"ok","checks":{"database":"ok"}}`
	readyUnavailable = `{"status":"unavailable","checks":{"database":"unavailable"}}`
)

func assertResponse(t *testing.T, c *gacContainer, path string, wantStatus int, wantBody string) {
	t.Helper()
	status, body := c.get(t, path)
	if status != wantStatus || body != wantBody {
		t.Errorf("GET %s = %d %s, want %d %s", path, status, body, wantStatus, wantBody)
	}
}

func TestLivenessReportsOk(t *testing.T) {
	t.Parallel()
	gac := startReadyGac(t, newDatabase(t))
	assertResponse(t, gac, "/health/live", http.StatusOK, liveOK)
}

func TestReadinessReportsOkWhenTheDatabaseIsUp(t *testing.T) {
	t.Parallel()
	gac := startReadyGac(t, newDatabase(t))
	assertResponse(t, gac, "/health/ready", http.StatusOK, readyOK)
}

func TestLivenessDoesNotDependOnTheDatabase(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	dropDatabase(t, db.name)
	assertResponse(t, gac, "/health/live", http.StatusOK, liveOK)
}

func TestReadinessReportsUnavailableWhenTheDatabaseIsDown(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	dropDatabase(t, db.name)

	start := time.Now()
	assertResponse(t, gac, "/health/ready", http.StatusServiceUnavailable, readyUnavailable)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("answered after %v, want within 3s", elapsed)
	}
}
