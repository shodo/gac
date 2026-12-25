package postgres_test

import (
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

func mustResourceAttributesRepository(t *testing.T) *postgres.ResourceAttributesRepository {
	t.Helper()
	repo, err := postgres.NewResourceAttributesRepository(newUnusedPool(t))
	if err != nil {
		t.Fatalf("NewResourceAttributesRepository: %v", err)
	}
	return repo
}

// TestNewResourceAttributesRepositoryRejectsNilPool verifies the constructor rejects a nil pool, so
// the repository always has a pool to query.
func TestNewResourceAttributesRepositoryRejectsNilPool(t *testing.T) {
	// SUT
	repo, err := postgres.NewResourceAttributesRepository(nil)

	// Assert
	if err == nil {
		t.Fatal("NewResourceAttributesRepository accepted a nil pool")
	}
	if repo != nil {
		t.Errorf("NewResourceAttributesRepository returned a repository alongside the error: %v", repo)
	}
}

// TestResourceAttributesRepository_GetRejectsZeroURN verifies Get rejects a zero URN as an invalid
// resource URN before touching the database.
func TestResourceAttributesRepository_GetRejectsZeroURN(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustResourceAttributesRepository(t)

	// SUT
	attributes, err := repo.Get(ctx, domain.ResourceURN{})

	// Assert
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Fatalf("Get error = %v, want ErrInvalidResourceURN", err)
	}
	if attributes != nil {
		t.Errorf("Get returned attributes alongside the error: %v", attributes)
	}
}

// TestResourceAttributesRepository_UpdateRejectsZeroURN verifies Update rejects a zero URN as an
// invalid resource URN before touching the database or calling change.
func TestResourceAttributesRepository_UpdateRejectsZeroURN(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustResourceAttributesRepository(t)
	called := false
	change := func(*domain.ResourceAttributes) error {
		called = true
		return nil
	}

	// SUT
	err := repo.Update(ctx, domain.ResourceURN{}, change)

	// Assert
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Fatalf("Update error = %v, want ErrInvalidResourceURN", err)
	}
	if called {
		t.Error("Update called change for a zero URN")
	}
}
