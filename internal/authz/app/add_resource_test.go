package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeAddRepository struct {
	gotResource *domain.Resource
	called      bool
	err         error
}

func (f *fakeAddRepository) Add(_ context.Context, resource *domain.Resource) error {
	f.called = true
	f.gotResource = resource
	return f.err
}

func (f *fakeAddRepository) Get(context.Context, domain.ResourceURN) (*domain.Resource, error) {
	return nil, nil
}

func (f *fakeAddRepository) Delete(context.Context, domain.ResourceURN) error { return nil }

func (f *fakeAddRepository) List(context.Context, domain.ResourcePageRequest) (domain.ResourcePage, error) {
	return domain.ResourcePage{}, nil
}

func assertMessageHidesValues(t *testing.T, message string, values ...string) {
	t.Helper()
	for _, value := range values {
		if value != "" && strings.Contains(message, value) {
			t.Errorf("public message %q contains the received value %q", message, value)
		}
	}
}

// TestNewAddResourceRejectsNilRepository verifies the constructor rejects a nil repository, so the
// use case always has a repository to call.
func TestNewAddResourceRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewAddResource(nil)

	// Assert
	if err == nil {
		t.Fatal("NewAddResource accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewAddResource returned a use case alongside the error: %v", useCase)
	}
}

// TestAddingAResourceReturnsTheBuiltResource verifies Execute passes the URN built from the
// command to Add and returns a resource with that URN.
func TestAddingAResourceReturnsTheBuiltResource(t *testing.T) {
	// Setup
	repo := &fakeAddRepository{}
	useCase, err := app.NewAddResource(repo)
	if err != nil {
		t.Fatalf("NewAddResource: %v", err)
	}
	wantURN := mustGetURN(t, "acme", "document", "42")

	// SUT
	got, err := useCase.Execute(context.Background(), app.AddResourceCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !repo.called {
		t.Fatal("repository was not called")
	}
	if got == nil {
		t.Fatal("Execute returned no resource")
	}
	if repo.gotResource.URN() != wantURN {
		t.Errorf("repository got URN %v, want %v", repo.gotResource.URN(), wantURN)
	}
	if got.URN() != wantURN {
		t.Errorf("Execute returned URN %v, want %v", got.URN(), wantURN)
	}
}

// TestForbiddenCharacterInACreatedPartIsRejected verifies a part with a forbidden character is
// rejected as invalid input without calling the repository and without echoing the value.
func TestForbiddenCharacterInACreatedPartIsRejected(t *testing.T) {
	// Setup
	repo := &fakeAddRepository{}
	useCase, err := app.NewAddResource(repo)
	if err != nil {
		t.Fatalf("NewAddResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.AddResourceCommand{
		Tenant: "acme",
		Type:   "my_doc",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "acme", "my_doc", "42")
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

// TestMissingOrNullPartIsRejected verifies an empty part, as a missing or null JSON field yields,
// is rejected as invalid input without calling the repository and without echoing the value.
func TestMissingOrNullPartIsRejected(t *testing.T) {
	cases := []struct {
		name    string
		command app.AddResourceCommand
	}{
		{"empty tenant", app.AddResourceCommand{Tenant: "", Type: "document", ID: "42"}},
		{"empty type", app.AddResourceCommand{Tenant: "acme", Type: "", ID: "42"}},
		{"empty id", app.AddResourceCommand{Tenant: "acme", Type: "document", ID: ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeAddRepository{}
			useCase, err := app.NewAddResource(repo)
			if err != nil {
				t.Fatalf("NewAddResource: %v", err)
			}

			// SUT
			got, err := useCase.Execute(context.Background(), tc.command)

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
			assertMessageHidesValues(t, err.(*app.Error).Message(),
				tc.command.Tenant, tc.command.Type, tc.command.ID)
			if repo.called {
				t.Error("repository was called for an invalid URN")
			}
			if got != nil {
				t.Errorf("Execute returned a resource alongside the error: %v", got)
			}
		})
	}
}

// TestCreatedPartLongerThan64CharactersIsRejected verifies a part above the URN part length limit
// is rejected as invalid input without calling the repository and without echoing the value.
func TestCreatedPartLongerThan64CharactersIsRejected(t *testing.T) {
	// Setup
	repo := &fakeAddRepository{}
	useCase, err := app.NewAddResource(repo)
	if err != nil {
		t.Fatalf("NewAddResource: %v", err)
	}
	tenant := strings.Repeat("a", 65)

	// SUT
	got, err := useCase.Execute(context.Background(), app.AddResourceCommand{
		Tenant: tenant,
		Type:   "document",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	assertMessageHidesValues(t, err.(*app.Error).Message(), tenant, "document", "42")
	if repo.called {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestStoredURNIsAConflict verifies a repository's already-exists failure becomes an actionable
// conflict error without echoing the received values.
func TestStoredURNIsAConflict(t *testing.T) {
	// Setup
	repo := &fakeAddRepository{err: fmt.Errorf("adding resource: %w", domain.ErrResourceAlreadyExists)}
	useCase, err := app.NewAddResource(repo)
	if err != nil {
		t.Fatalf("NewAddResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.AddResourceCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	})

	// Assert
	assertAppError(t, err, app.KindAlreadyExists, "resource already exists")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "acme", "document", "42")
	if !errors.Is(err, domain.ErrResourceAlreadyExists) {
		t.Errorf("error %v does not wrap ErrResourceAlreadyExists", err)
	}
	if got != nil {
		t.Errorf("Execute returned a resource alongside the error: %v", got)
	}
}

// TestAddResourceWrapsUnexpectedRepositoryErrors verifies any other repository failure is not an
// *app.Error, still wraps the cause and names the URN for logs.
func TestAddResourceWrapsUnexpectedRepositoryErrors(t *testing.T) {
	// Setup
	cause := errors.New("database down")
	repo := &fakeAddRepository{err: cause}
	useCase, err := app.NewAddResource(repo)
	if err != nil {
		t.Fatalf("NewAddResource: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.AddResourceCommand{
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
