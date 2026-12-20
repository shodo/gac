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

// assertEachMigrationAppliedOnce reads the migration history directly: no business endpoint
// exposes it.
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
	first.stop(t)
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
	// Start both containers concurrently, so that their startups and migrations overlap.
	instances := make([]*gacContainer, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range instances {
		wg.Add(1)
		go func() {
			defer wg.Done()
			instances[i], errs[i] = runGac(env{"GAC_DATABASE_URL": db.containerURL}, 8080)
		}()
	}
	wg.Wait()
	for i, gac := range instances {
		if gac != nil {
			cleanupGac(t, gac)
		}
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
	}
	for _, gac := range instances {
		gac.waitLive(t)
		assertResponse(t, gac, "/health/ready", http.StatusOK, readyOK)
	}
	assertEachMigrationAppliedOnce(t, db)
}

func TestMigrationHistoryIsCorrupt(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	execSQL(t, db, "CREATE TABLE goose_db_version (unexpected text)")
	gac := startGac(t, env{"GAC_DATABASE_URL": db.containerURL}, 8080)
	if code := gac.assertNoHTTPUntilExit(t, 15*time.Second); code == 0 {
		t.Errorf("gac exited 0, want non-zero")
	}
}
