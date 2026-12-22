//go:build servicetest

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platformpostgres "github.com/shodo/gac/internal/platform/postgres"
)

const defaultAdminURL = "postgres://gac:gac@localhost:55432/gac?sslmode=disable"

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

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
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
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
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
