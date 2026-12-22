package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeGetRepository struct {
	gotURN   domain.ResourceURN
	resource *domain.Resource
	err      error
}

func (f *fakeGetRepository) Add(context.Context, *domain.Resource) error { return nil }

func (f *fakeGetRepository) Get(_ context.Context, urn domain.ResourceURN) (*domain.Resource, error) {
	f.gotURN = urn
	return f.resource, f.err
}

func (f *fakeGetRepository) Delete(context.Context, domain.ResourceURN) error { return nil }

func (f *fakeGetRepository) List(context.Context, domain.ResourcePageRequest) (domain.ResourcePage, error) {
	return domain.ResourcePage{}, nil
}

func mustGetURN(t *testing.T, tenant, resourceType, id string) domain.ResourceURN {
	t.Helper()
	urn, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		t.Fatalf("NewResourceURN: %v", err)
	}
	return urn
}

// TestNewGetResourceRejectsNilRepository verifies the constructor rejects a nil repository, so
// the use case always has a repository to call.
func TestNewGetResourceRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewGetResource(nil)

	// Assert
	if err == nil {
		t.Fatal("NewGetResource accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewGetResource returned a use case alongside the error: %v", useCase)
	}
}

// TestGetResourceReturnsTheStoredResource verifies Execute passes the URN to the repository
// unchanged and returns the resource the repository returned.
func TestGetResourceReturnsTheStoredResource(t *testing.T) {
	// Setup
	urn := mustGetURN(t, "acme", "document", "42")
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	repo := &fakeGetRepository{resource: resource}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), urn)

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotURN != urn {
		t.Errorf("repository got URN %v, want %v", repo.gotURN, urn)
	}
	if got != resource {
		t.Errorf("Execute returned %v, want %v", got, resource)
	}
}

// TestGetResourcePassesErrorsThrough verifies the repository's errors reach the caller unchanged
// so callers can tell "resource not found" from other failures.
func TestGetResourcePassesErrorsThrough(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"not found", domain.ErrResourceNotFound},
		{"other failure", errors.New("database down")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeGetRepository{err: tc.err}
			useCase, err := app.NewGetResource(repo)
			if err != nil {
				t.Fatalf("NewGetResource: %v", err)
			}

			// SUT
			got, err := useCase.Execute(context.Background(), mustGetURN(t, "acme", "document", "404"))

			// Assert
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if got != nil {
				t.Errorf("Execute returned a resource alongside the error: %v", got)
			}
		})
	}
}
