//go:build servicetest

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
	platformpostgres "github.com/shodo/gac/internal/platform/postgres"
)

const (
	defaultAdminURL = "postgres://gac:gac@localhost:55432/gac?sslmode=disable"
	adminTimeout    = 30 * time.Second
)

func adminURL() string {
	if u := os.Getenv("GAC_SERVICE_TEST_DATABASE_URL"); u != "" {
		return u
	}
	return defaultAdminURL
}

// newDatabase creates an empty database, opens it and applies every migration, then drops it when
// the test ends.
func newDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "gac_test_" + hex.EncodeToString(suffix)
	adminExec(t, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	t.Cleanup(func() { dropDatabase(t, name) })

	u, err := url.Parse(adminURL())
	if err != nil {
		t.Fatalf("parsing admin URL: %v", err)
	}
	u.Path = "/" + name

	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	defer cancel()
	pool, err := platformpostgres.Open(ctx, u.String())
	if err != nil {
		t.Fatalf("opening test database %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	if _, err := platformpostgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrating test database %s: %v", name, err)
	}
	return pool
}

func dropDatabase(t *testing.T, name string) {
	t.Helper()
	adminExec(t, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

func adminExec(t *testing.T, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		t.Fatalf("connecting to the test PostgreSQL (is `docker compose up` running?): %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestDatabaseRefusesAPartThatIsTooLong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 65)
	cases := []struct {
		name                 string
		tenant, typeName, id string
	}{
		{"tenant", long, "document", "42"},
		{"type", "acme", long, "42"},
		{"id", "acme", "document", long},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool := newDatabase(t)
			ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
			defer cancel()
			_, err := pool.Exec(ctx,
				"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
				tc.tenant, tc.typeName, tc.id)
			if err == nil {
				t.Fatal("database accepted a part longer than 64 characters")
			}
		})
	}
}

func TestDatabaseRefusesAnEmptyPart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                 string
		tenant, typeName, id string
	}{
		{"tenant", "", "document", "42"},
		{"type", "acme", "", "42"},
		{"id", "acme", "document", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool := newDatabase(t)
			ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
			defer cancel()
			_, err := pool.Exec(ctx,
				"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
				tc.tenant, tc.typeName, tc.id)
			if err == nil {
				t.Fatal("database accepted an empty part")
			}
		})
	}
}

func TestDatabaseRefusesADuplicateURN(t *testing.T) {
	t.Parallel()
	pool := newDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	defer cancel()
	if _, err := pool.Exec(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
		"acme", "document", "42"); err != nil {
		t.Fatalf("inserting first resource: %v", err)
	}
	if _, err := pool.Exec(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
		"acme", "document", "42"); err == nil {
		t.Fatal("database accepted a duplicate URN")
	}
}

func TestResourcesGetDistinctUUIDv7IDs(t *testing.T) {
	t.Parallel()
	pool := newDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	defer cancel()
	if _, err := pool.Exec(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3), ($4, $5, $6)",
		"acme", "document", "1", "acme", "document", "2"); err != nil {
		t.Fatalf("inserting resources: %v", err)
	}
	rows, err := pool.Query(ctx,
		"SELECT id::text, uuid_extract_version(id) FROM resources")
	if err != nil {
		t.Fatalf("querying resources: %v", err)
	}
	defer rows.Close()
	ids := make(map[string]bool)
	count := 0
	for rows.Next() {
		var id string
		var version int
		if err := rows.Scan(&id, &version); err != nil {
			t.Fatalf("scanning row: %v", err)
		}
		count++
		if ids[id] {
			t.Errorf("duplicate id %s", id)
		}
		ids[id] = true
		if version != 7 {
			t.Errorf("id %s has UUID version %d, want 7", id, version)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading rows: %v", err)
	}
	if count != 2 {
		t.Fatalf("got %d resources, want 2", count)
	}
}

func mustTestURN(t *testing.T, tenant, resourceType, id string) domain.ResourceURN {
	t.Helper()
	urn, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		t.Fatalf("NewResourceURN(%q, %q, %q): %v", tenant, resourceType, id, err)
	}
	return urn
}

func mustTestResource(t *testing.T, urn domain.ResourceURN) *domain.Resource {
	t.Helper()
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	return resource
}

func mustStoreRepository(t *testing.T, pool *pgxpool.Pool) *postgres.ResourceRepository {
	t.Helper()
	repo, err := postgres.NewResourceRepository(pool)
	if err != nil {
		t.Fatalf("NewResourceRepository: %v", err)
	}
	return repo
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	t.Cleanup(cancel)
	return ctx
}

func TestAddedResourceCanBeRetrieved(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

func TestAddingAStoredURNIsRejected(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	err := repo.Add(ctx, mustTestResource(t, urn))
	if !errors.Is(err, domain.ErrResourceAlreadyExists) {
		t.Fatalf("second Add error = %v, want ErrResourceAlreadyExists", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get after rejected Add: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

func TestConcurrentAddsOfTheSameURN(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	resource := mustTestResource(t, urn)

	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- repo.Add(ctx, resource)
		}()
	}
	close(start)

	succeeded := 0
	duplicates := 0
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, domain.ErrResourceAlreadyExists):
			duplicates++
		default:
			t.Errorf("unexpected Add error: %v", err)
		}
	}
	if succeeded != 1 || duplicates != 1 {
		t.Errorf("Add results: %d succeeded, %d already existed; want 1 and 1", succeeded, duplicates)
	}
}

func TestURNsDifferingOnlyInCaseAreDistinctResources(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	lower := mustTestURN(t, "acme", "document", "42")
	upper := mustTestURN(t, "acme", "Document", "42")
	if err := repo.Add(ctx, mustTestResource(t, lower)); err != nil {
		t.Fatalf("Add lower: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, upper)); err != nil {
		t.Fatalf("Add upper: %v", err)
	}
	gotLower, err := repo.Get(ctx, lower)
	if err != nil {
		t.Fatalf("Get lower: %v", err)
	}
	if gotLower.URN() != lower {
		t.Errorf("lower URN() = %v, want %v", gotLower.URN(), lower)
	}
	gotUpper, err := repo.Get(ctx, upper)
	if err != nil {
		t.Fatalf("Get upper: %v", err)
	}
	if gotUpper.URN() != upper {
		t.Errorf("upper URN() = %v, want %v", gotUpper.URN(), upper)
	}
}

func TestPartsOfMaximumLengthAreStored(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	long := strings.Repeat("a", 64)
	urn := mustTestURN(t, long, long, long)
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

func TestUnknownURNIsNotFound(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")
	got, err := repo.Get(ctx, urn)
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Get error = %v, want ErrResourceNotFound", err)
	}
	if got != nil {
		t.Errorf("Get returned a resource alongside the error: %v", got)
	}
}

func TestOnlyTheRequestedResourceIsReturned(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	if err := repo.Add(ctx, mustTestResource(t, first)); err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, second)); err != nil {
		t.Fatalf("Add second: %v", err)
	}
	got, err := repo.Get(ctx, second)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != second {
		t.Errorf("URN() = %v, want %v", got.URN(), second)
	}
}

func TestDatabaseFailureIsNotReportedAsNotFound(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	pool := newDatabase(t)
	repo := mustStoreRepository(t, pool)
	pool.Close()
	urn := mustTestURN(t, "acme", "document", "404")
	_, err := repo.Get(ctx, urn)
	if err == nil {
		t.Fatal("Get succeeded with a closed pool")
	}
	if errors.Is(err, domain.ErrResourceNotFound) || errors.Is(err, domain.ErrResourceAlreadyExists) {
		t.Errorf("Get error = %v, must be neither not found nor already exists", err)
	}
}

func TestDeletedResourceIsNoLongerFound(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	if err := repo.Add(ctx, mustTestResource(t, first)); err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, second)); err != nil {
		t.Fatalf("Add second: %v", err)
	}
	if err := repo.Delete(ctx, first); err != nil {
		t.Fatalf("Delete first: %v", err)
	}
	if _, err := repo.Get(ctx, first); !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("Get deleted resource error = %v, want ErrResourceNotFound", err)
	}
	got, err := repo.Get(ctx, second)
	if err != nil {
		t.Fatalf("Get second: %v", err)
	}
	if got.URN() != second {
		t.Errorf("URN() = %v, want %v", got.URN(), second)
	}
}

func TestDeletingAnUnknownURNIsRejected(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")
	if err := repo.Delete(ctx, urn); !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Delete error = %v, want ErrResourceNotFound", err)
	}
}

func TestDeletedResourceCanBeAddedAgain(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	if err := repo.Delete(ctx, urn); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add after Delete: %v", err)
	}
}
