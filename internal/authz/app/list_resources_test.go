package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeListRepository struct {
	gotRequest domain.ResourcePageRequest
	page       domain.ResourcePage
	err        error
}

func (f *fakeListRepository) Add(context.Context, *domain.Resource) error { return nil }

func (f *fakeListRepository) Get(context.Context, domain.ResourceURN) (*domain.Resource, error) {
	return nil, nil
}

func (f *fakeListRepository) Delete(context.Context, domain.ResourceURN) error { return nil }

func (f *fakeListRepository) List(_ context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error) {
	f.gotRequest = request
	return f.page, f.err
}

// TestNewListResourcesRejectsNilRepository verifies the constructor rejects a nil repository, so
// the use case always has a repository to call.
func TestNewListResourcesRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewListResources(nil)

	// Assert
	if err == nil {
		t.Fatal("NewListResources accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewListResources returned a use case alongside the error: %v", useCase)
	}
}

// TestListResourcesReturnsTheRepositoryPage verifies Execute passes the page request to the
// repository unchanged and returns the page the repository returned.
func TestListResourcesReturnsTheRepositoryPage(t *testing.T) {
	// Setup
	request, err := domain.NewResourcePageRequest(2, 50)
	if err != nil {
		t.Fatalf("NewResourcePageRequest: %v", err)
	}
	urn, err := domain.NewResourceURN("acme", "document", "42")
	if err != nil {
		t.Fatalf("NewResourceURN: %v", err)
	}
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	page, err := domain.NewResourcePage([]*domain.Resource{resource}, 51)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	repo := &fakeListRepository{page: page}
	useCase, err := app.NewListResources(repo)
	if err != nil {
		t.Fatalf("NewListResources: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), request)

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotRequest != request {
		t.Errorf("repository got page request %d/%d, want %d/%d",
			repo.gotRequest.Number(), repo.gotRequest.Size(), request.Number(), request.Size())
	}
	if got.TotalCount() != page.TotalCount() || len(got.Resources()) != len(page.Resources()) {
		t.Errorf("Execute returned total %d with %d resources, want total %d with %d",
			got.TotalCount(), len(got.Resources()), page.TotalCount(), len(page.Resources()))
	}
	if len(got.Resources()) == 1 && got.Resources()[0].URN() != urn {
		t.Errorf("Execute returned resource %s, want %s", got.Resources()[0].URN(), urn)
	}
}

// TestListResourcesPassesErrorsThrough verifies the repository's errors reach the caller
// unchanged so callers can tell an invalid request from other failures.
func TestListResourcesPassesErrorsThrough(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"invalid page", domain.ErrInvalidPageNumber},
		{"other failure", errors.New("database down")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			request, err := domain.NewResourcePageRequest(1, 10)
			if err != nil {
				t.Fatalf("NewResourcePageRequest: %v", err)
			}
			repo := &fakeListRepository{err: tc.err}
			useCase, err := app.NewListResources(repo)
			if err != nil {
				t.Fatalf("NewListResources: %v", err)
			}

			// SUT
			page, err := useCase.Execute(context.Background(), request)

			// Assert
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if len(page.Resources()) != 0 || page.TotalCount() != 0 {
				t.Errorf("Execute returned a page alongside the error: %d resources, total %d",
					len(page.Resources()), page.TotalCount())
			}
		})
	}
}
