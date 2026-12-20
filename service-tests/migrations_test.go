//go:build servicetest

package servicetests

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shodo/gac/migrations"
)

// shippedVersions lists the versions of the migrations embedded in gac.
func shippedVersions(t *testing.T) []int {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("listing shipped migrations: %v (%d found)", err, len(names))
	}
	versions := make([]int, 0, len(names))
	for _, name := range names {
		v, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			t.Fatalf("migration %s has no numeric version: %v", name, err)
		}
		versions = append(versions, v)
	}
	return versions
}

// assertEachMigrationAppliedOnce checks the migration history directly: whether a migration was
// applied once is not observable through the endpoints.
func assertEachMigrationAppliedOnce(t *testing.T, db database) {
	t.Helper()
	for _, v := range shippedVersions(t) {
		n := queryInt(t, db, "SELECT count(*) FROM goose_db_version WHERE version_id = $1 AND is_applied", v)
		if n != 1 {
			t.Errorf("migration %d recorded as applied %d times, want 1", v, n)
		}
	}
}

func TestFreshDatabaseIsMigrated(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	assertResponse(t, gac, "/health/ready", http.StatusOK, readyOK)
	assertEachMigrationAppliedOnce(t, db)
}

func TestRestartDoesNotReapplyMigrations(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	first := startReadyGac(t, db)
	first.signal(t, sigterm)
	if code := first.waitExit(t, 10*time.Second); code != 0 {
		t.Fatalf("first gac exited %d, want 0", code)
	}

	second := startReadyGac(t, db)
	assertResponse(t, second, "/health/ready", http.StatusOK, readyOK)
	assertEachMigrationAppliedOnce(t, db)
}

func TestTwoInstancesStartTogether(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	instances := make([]*gacProcess, 2)
	var wg sync.WaitGroup
	for i := range instances {
		instances[i] = startGac(t, map[string]string{
			"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
			"GAC_DATABASE_URL": db.url,
		})
	}
	for _, gac := range instances {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gac.waitLive(t)
		}()
	}
	wg.Wait()
	for _, gac := range instances {
		assertResponse(t, gac, "/health/ready", http.StatusOK, readyOK)
	}
	assertEachMigrationAppliedOnce(t, db)
}

func TestMigrationHistoryIsCorrupt(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	execSQL(t, db, "CREATE TABLE goose_db_version (unexpected text)")
	gac := startGac(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
		"GAC_DATABASE_URL": db.url,
	})
	if code := gac.assertNeverListensUntilExit(t, 15*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
}
