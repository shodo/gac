//go:build servicetest

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
