package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeResourceAttributesRepository struct {
	attributes *domain.ResourceAttributes

	getCalled bool
	gotGetURN domain.ResourceURN
	getErr    error

	updateCalled bool
	gotUpdateURN domain.ResourceURN
	updateErr    error
}

func (f *fakeResourceAttributesRepository) Get(_ context.Context, urn domain.ResourceURN) (*domain.ResourceAttributes, error) {
	f.getCalled = true
	f.gotGetURN = urn
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.attributes, nil
}

func (f *fakeResourceAttributesRepository) Update(_ context.Context, urn domain.ResourceURN,
	change func(*domain.ResourceAttributes) error) error {
	f.updateCalled = true
	f.gotUpdateURN = urn
	if f.updateErr != nil {
		return f.updateErr
	}
	return change(f.attributes)
}

func mustTestAttributeName(t *testing.T, raw string) domain.AttributeName {
	t.Helper()
	name, err := domain.NewAttributeName(raw)
	if err != nil {
		t.Fatalf("NewAttributeName(%q): %v", raw, err)
	}
	return name
}

func mustTestStringValue(t *testing.T, text string) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewStringValue(text)
	if err != nil {
		t.Fatalf("NewStringValue(%q): %v", text, err)
	}
	return value
}

func mustTestResourceAttributes(t *testing.T, urn domain.ResourceURN,
	values map[domain.AttributeName]domain.AttributeValue) *domain.ResourceAttributes {
	t.Helper()
	attributes, err := domain.NewResourceAttributes(urn, values)
	if err != nil {
		t.Fatalf("NewResourceAttributes: %v", err)
	}
	return attributes
}

// TestNewGetResourceAttributesRejectsNilRepository verifies the constructor rejects a nil
// repository, so the use case always has a repository to call.
func TestNewGetResourceAttributesRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewGetResourceAttributes(nil)

	// Assert
	if err == nil {
		t.Fatal("NewGetResourceAttributes accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewGetResourceAttributes returned a use case alongside the error: %v", useCase)
	}
}

// TestInvalidURNPartOnTheAttributesPathIsRejected verifies a part with a forbidden character is
// rejected as invalid input without calling the repository and without echoing the value.
func TestInvalidURNPartOnTheAttributesPathIsRejected(t *testing.T) {
	// Setup
	repo := &fakeResourceAttributesRepository{}
	useCase, err := app.NewGetResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewGetResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceAttributesQuery{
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
	if repo.getCalled {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned attributes alongside the error: %v", got)
	}
}

// TestAttributesOfAnUnknownResourceAreNotFoundOverHTTP verifies a repository's not-found failure
// becomes an actionable not-found error.
func TestAttributesOfAnUnknownResourceAreNotFoundOverHTTP(t *testing.T) {
	// Setup
	repo := &fakeResourceAttributesRepository{getErr: domain.ErrResourceNotFound}
	useCase, err := app.NewGetResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewGetResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceAttributesQuery{
		Tenant: "acme",
		Type:   "document",
		ID:     "404",
	})

	// Assert
	assertAppError(t, err, app.KindNotFound, "resource not found")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "404")
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("error %v does not wrap ErrResourceNotFound", err)
	}
	if !repo.getCalled {
		t.Error("repository was not called")
	}
	if got != nil {
		t.Errorf("Execute returned attributes alongside the error: %v", got)
	}
}

// TestGetResourceAttributesWrapsUnexpectedRepositoryErrors verifies any other repository failure
// is not an *app.Error, still wraps the cause and names the URN for logs.
func TestGetResourceAttributesWrapsUnexpectedRepositoryErrors(t *testing.T) {
	// Setup
	cause := errors.New("database down")
	repo := &fakeResourceAttributesRepository{getErr: cause}
	useCase, err := app.NewGetResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewGetResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceAttributesQuery{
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
		t.Errorf("Execute returned attributes alongside the error: %v", got)
	}
}

// TestGetResourceAttributesReturnsTheStoredAttributes verifies Execute builds the URN from the
// query, passes it to the repository unchanged and returns the aggregate the repository returned.
func TestGetResourceAttributesReturnsTheStoredAttributes(t *testing.T) {
	// Setup
	urn := mustGetURN(t, "acme", "document", "42")
	attributes := mustTestResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		mustTestAttributeName(t, "team"): mustTestStringValue(t, "B"),
	})
	repo := &fakeResourceAttributesRepository{attributes: attributes}
	useCase, err := app.NewGetResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewGetResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.GetResourceAttributesQuery{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotGetURN != urn {
		t.Errorf("repository got URN %v, want %v", repo.gotGetURN, urn)
	}
	if got != attributes {
		t.Errorf("Execute returned %v, want %v", got, attributes)
	}
}
