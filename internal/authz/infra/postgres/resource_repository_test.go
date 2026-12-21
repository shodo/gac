package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

func newUnusedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://gac:gac@127.0.0.1:1/gac?sslmode=disable")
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

func TestNewResourceRepositoryRejectsNilPool(t *testing.T) {
	repo, err := postgres.NewResourceRepository(nil)
	if err == nil {
		t.Fatal("NewResourceRepository accepted a nil pool")
	}
	if repo != nil {
		t.Errorf("NewResourceRepository returned a repository alongside the error: %v", repo)
	}
}

func TestAddRejectsNilResource(t *testing.T) {
	repo := mustRepository(t)
	if err := repo.Add(context.Background(), nil); err == nil {
		t.Fatal("Add accepted a nil resource")
	}
}

func TestAddRejectsZeroURN(t *testing.T) {
	repo := mustRepository(t)
	err := repo.Add(context.Background(), &domain.Resource{})
	if err == nil {
		t.Fatal("Add accepted a resource with a zero URN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
}

func TestGetRejectsZeroURN(t *testing.T) {
	repo := mustRepository(t)
	resource, err := repo.Get(context.Background(), domain.ResourceURN{})
	if err == nil {
		t.Fatal("Get accepted a zero URN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
	if resource != nil {
		t.Errorf("Get returned a resource alongside the error: %v", resource)
	}
}

func TestDeleteRejectsZeroURN(t *testing.T) {
	repo := mustRepository(t)
	err := repo.Delete(context.Background(), domain.ResourceURN{})
	if err == nil {
		t.Fatal("Delete accepted a zero URN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
}
