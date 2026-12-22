package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeGetRepository struct {
	gotURN   domain.ResourceURN
	called   bool
	resource *domain.Resource
	err      error
}

func (f *fakeGetRepository) Add(context.Context, *domain.Resource) error { return nil }

func (f *fakeGetRepository) Get(_ context.Context, urn domain.ResourceURN) (*domain.Resource, error) {
	f.called = true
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

func assertAppError(t *testing.T, err error, kind app.ErrorKind, message string) {
	t.Helper()
	var appErr *app.Error
	if !errors.As(err, &appErr) {
		t.Fatalf("error = %v, want *app.Error", err)
	}
	if appErr.Kind() != kind {
		t.Errorf("Kind() = %v, want %v", appErr.Kind(), kind)
	}
	if appErr.Message() != message {
		t.Errorf("Message() = %q, want %q", appErr.Message(), message)
	}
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

// TestGetResourceReturnsTheStoredResource verifies Execute builds the URN from the query, passes
// it to the repository unchanged and returns the resource the repository returned.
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
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	})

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

// TestForbiddenCharacterInAPartIsRejected verifies a part with a forbidden character is rejected
// as invalid input without calling the repository.
func TestForbiddenCharacterInAPartIsRejected(t *testing.T) {
	// Setup
	repo := &fakeGetRepository{}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: "acme",
		Type:   "my_doc",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %v does not wrap ErrInvalidResourceURN", err)
	}
	if repo.called {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestEncodedSeparatorInAPartIsRejected verifies a decoded separator in a part is rejected as
// invalid input without calling the repository.
func TestEncodedSeparatorInAPartIsRejected(t *testing.T) {
	// Setup
	repo := &fakeGetRepository{}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: "acme",
		Type:   "my:doc",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	if repo.called {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestPartLongerThan64CharactersIsRejected verifies a part above the URN part length limit is
// rejected as invalid input without calling the repository.
func TestPartLongerThan64CharactersIsRejected(t *testing.T) {
	// Setup
	repo := &fakeGetRepository{}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: strings.Repeat("a", 65),
		Type:   "document",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	if repo.called {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestUnknownResourceIsNotFound verifies a repository's not-found failure becomes an actionable
// not-found error.
func TestUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	repo := &fakeGetRepository{err: domain.ErrResourceNotFound}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: "acme",
		Type:   "document",
		ID:     "404",
	})

	// Assert
	assertAppError(t, err, app.KindNotFound, "resource not found")
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("error %v does not wrap ErrResourceNotFound", err)
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestGetResourceWrapsUnexpectedRepositoryErrors verifies any other repository failure is not an
// *app.Error, still wraps the cause and names the URN for logs.
func TestGetResourceWrapsUnexpectedRepositoryErrors(t *testing.T) {
	// Setup
	cause := errors.New("database down")
	repo := &fakeGetRepository{err: cause}
	useCase, err := app.NewGetResource(repo)
	if err != nil {
		t.Fatalf("NewGetResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceQuery{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	})

	// Assert
	var appErr *app.Error
	if errors.As(err, &appErr) {
		t.Errorf("error = %v, want a plain error", err)
	}
	if !errors.Is(err, cause) {
		t.Errorf("error = %v, want it to wrap %v", err, cause)
	}
	if !strings.Contains(err.Error(), "urn:gac:acme:document:42") {
		t.Errorf("error text %q does not name the URN", err)
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}
