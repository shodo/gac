package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeDeleteRepository struct {
	gotURN domain.ResourceURN
	called bool
	err    error
}

func (f *fakeDeleteRepository) Add(context.Context, *domain.Resource) error { return nil }

func (f *fakeDeleteRepository) Get(context.Context, domain.ResourceURN) (*domain.Resource, error) {
	return nil, nil
}

func (f *fakeDeleteRepository) Delete(_ context.Context, urn domain.ResourceURN) error {
	f.called = true
	f.gotURN = urn
	return f.err
}

func (f *fakeDeleteRepository) List(context.Context, domain.ResourcePageRequest) (domain.ResourcePage, error) {
	return domain.ResourcePage{}, nil
}

// TestNewDeleteResourceRejectsNilRepository verifies the constructor rejects a nil repository, so
// the use case always has a repository to call.
func TestNewDeleteResourceRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewDeleteResource(nil)

	// Assert
	if err == nil {
		t.Fatal("NewDeleteResource accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewDeleteResource returned a use case alongside the error: %v", useCase)
	}
}

// TestDeleteResourcePassesTheURNToTheRepository verifies Execute builds the URN from the command
// and passes it to Delete.
func TestDeleteResourcePassesTheURNToTheRepository(t *testing.T) {
	// Setup
	repo := &fakeDeleteRepository{}
	useCase, err := app.NewDeleteResource(repo)
	if err != nil {
		t.Fatalf("NewDeleteResource: %v", err)
	}
	wantURN := mustGetURN(t, "acme", "document", "42")

	// SUT
	err = useCase.Execute(context.Background(), app.DeleteResourceCommand{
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
	if repo.gotURN != wantURN {
		t.Errorf("repository got URN %v, want %v", repo.gotURN, wantURN)
	}
}

// TestForbiddenCharacterInADeletedPartIsRejected verifies a part with a forbidden character or a
// decoded separator is rejected as invalid input without calling the repository and without
// echoing the value.
func TestForbiddenCharacterInADeletedPartIsRejected(t *testing.T) {
	cases := []struct {
		name string
		part string
	}{
		{"forbidden character", "my_doc"},
		{"decoded separator", "my:doc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeDeleteRepository{}
			useCase, err := app.NewDeleteResource(repo)
			if err != nil {
				t.Fatalf("NewDeleteResource: %v", err)
			}

			// SUT
			err = useCase.Execute(context.Background(), app.DeleteResourceCommand{
				Tenant: "acme",
				Type:   tc.part,
				ID:     "42",
			})

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
			assertMessageHidesValues(t, err.(*app.Error).Message(), "acme", tc.part, "42")
			if !errors.Is(err, domain.ErrInvalidResourceURN) {
				t.Errorf("error %v does not wrap ErrInvalidResourceURN", err)
			}
			if repo.called {
				t.Error("repository was called for an invalid URN")
			}
		})
	}
}

// TestDeletingAnUnknownResourceIsNotFound verifies a repository's not-found failure becomes an
// actionable not-found error without echoing the received values.
func TestDeletingAnUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	repo := &fakeDeleteRepository{err: domain.ErrResourceNotFound}
	useCase, err := app.NewDeleteResource(repo)
	if err != nil {
		t.Fatalf("NewDeleteResource: %v", err)
	}

	// SUT
	err = useCase.Execute(context.Background(), app.DeleteResourceCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "404",
	})

	// Assert
	assertAppError(t, err, app.KindNotFound, "resource not found")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "acme", "document", "404")
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("error %v does not wrap ErrResourceNotFound", err)
	}
}

// TestDeleteResourceWrapsUnexpectedRepositoryErrors verifies any other repository failure is not
// an *app.Error, still wraps the cause and names the URN for logs.
func TestDeleteResourceWrapsUnexpectedRepositoryErrors(t *testing.T) {
	// Setup
	cause := errors.New("database down")
	repo := &fakeDeleteRepository{err: cause}
	useCase, err := app.NewDeleteResource(repo)
	if err != nil {
		t.Fatalf("NewDeleteResource: %v", err)
	}

	// SUT
	err = useCase.Execute(context.Background(), app.DeleteResourceCommand{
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
}
