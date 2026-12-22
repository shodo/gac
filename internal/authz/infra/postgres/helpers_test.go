package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

const testTimeout = 30 * time.Second

// newUnusedPool creates a pool pointing at a port where nothing listens: these unit tests must
// never reach a database, so a missing guard fails with a connection error instead of touching
// real data.
func newUnusedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := testContext(t)
	pool, err := pgxpool.New(ctx, "postgres://gac:gac@127.0.0.1:1/gac?sslmode=disable")
	if err != nil {
		t.Fatalf("creating unused pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func mustRepository(t *testing.T) *postgres.ResourceRepository {
	t.Helper()
	repo, err := postgres.NewResourceRepository(newUnusedPool(t))
	if err != nil {
		t.Fatalf("NewResourceRepository: %v", err)
	}
	return repo
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	t.Cleanup(cancel)
	return ctx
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
