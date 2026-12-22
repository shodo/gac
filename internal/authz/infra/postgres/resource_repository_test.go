package postgres_test

import (
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

// TestNewResourceRepositoryRejectsNilPool verifies the constructor rejects a nil pool, so the
// repository always has a pool to query.
func TestNewResourceRepositoryRejectsNilPool(t *testing.T) {
	// SUT
	repo, err := postgres.NewResourceRepository(nil)

	// Assert
	if err == nil {
		t.Fatal("NewResourceRepository accepted a nil pool")
	}
	if repo != nil {
		t.Errorf("NewResourceRepository returned a repository alongside the error: %v", repo)
	}
}

// TestAddRejectsNilResource verifies Add rejects a nil resource before touching the database.
func TestAddRejectsNilResource(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustRepository(t)

	// SUT
	err := repo.Add(ctx, nil)

	// Assert
	if err == nil {
		t.Fatal("Add accepted a nil resource")
	}
}

// TestAddRejectsZeroURN verifies Add rejects a resource with a zero URN as an invalid resource URN
// before touching the database.
func TestAddRejectsZeroURN(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustRepository(t)

	// SUT
	err := repo.Add(ctx, &domain.Resource{})

	// Assert
	if err == nil {
		t.Fatal("Add accepted a resource with a zero URN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
}

// TestGetRejectsZeroURN verifies Get rejects a zero URN as an invalid resource URN before touching
// the database.
func TestGetRejectsZeroURN(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustRepository(t)

	// SUT
	resource, err := repo.Get(ctx, domain.ResourceURN{})

	// Assert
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

// TestDeleteRejectsZeroURN verifies Delete rejects a zero URN as an invalid resource URN before
// touching the database.
func TestDeleteRejectsZeroURN(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustRepository(t)

	// SUT
	err := repo.Delete(ctx, domain.ResourceURN{})

	// Assert
	if err == nil {
		t.Fatal("Delete accepted a zero URN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
}

// TestListRejectsZeroRequest verifies List rejects a zero page request as an invalid page number
// before touching the database.
func TestListRejectsZeroRequest(t *testing.T) {
	// Setup
	ctx := testContext(t)
	repo := mustRepository(t)

	// SUT
	page, err := repo.List(ctx, domain.ResourcePageRequest{})

	// Assert
	if err == nil {
		t.Fatal("List accepted a zero page request")
	}
	if !errors.Is(err, domain.ErrInvalidPageNumber) {
		t.Errorf("error %q does not wrap ErrInvalidPageNumber", err)
	}
	if len(page.Resources()) != 0 || page.TotalCount() != 0 {
		t.Errorf("List returned a page alongside the error: %d resources, total %d", len(page.Resources()), page.TotalCount())
	}
}
