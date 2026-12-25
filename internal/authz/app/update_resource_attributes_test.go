package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

func nestedRecordJSON(levels int) string {
	value := `"leaf"`
	for range levels {
		value = `{"field":` + value + `}`
	}
	return value
}

// TestNewUpdateResourceAttributesRejectsNilRepository verifies the constructor rejects a nil
// repository, so the use case always has a repository to call.
func TestNewUpdateResourceAttributesRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewUpdateResourceAttributes(nil)

	// Assert
	if err == nil {
		t.Fatal("NewUpdateResourceAttributes accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewUpdateResourceAttributes returned a use case alongside the error: %v", useCase)
	}
}

// TestInvalidURNPartOnTheUpdateAttributesPathIsRejected verifies a part with a forbidden character
// is rejected as invalid input without calling the repository and without echoing the value.
func TestInvalidURNPartOnTheUpdateAttributesPathIsRejected(t *testing.T) {
	// Setup
	repo := &fakeResourceAttributesRepository{}
	useCase, err := app.NewUpdateResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewUpdateResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "my_doc",
		ID:     "42",
		Changes: []app.AttributeChangeInput{
			{Name: "team", Value: []byte(`"A"`)},
		},
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid resource URN")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "acme", "my_doc", "42")
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %v does not wrap ErrInvalidResourceURN", err)
	}
	if repo.updateCalled {
		t.Error("repository was called for an invalid URN")
	}
	if got != nil {
		t.Errorf("Execute returned attributes alongside the error: %v", got)
	}
}

// TestInvalidAttributeNameIsRejected verifies a bad name or a name changed twice is rejected as
// invalid input without touching the repository and without echoing the received name or value.
func TestInvalidAttributeNameIsRejected(t *testing.T) {
	cases := []struct {
		name         string
		changes      []app.AttributeChangeInput
		hiddenValues []string
	}{
		{
			name: "not a valid name",
			changes: []app.AttributeChangeInput{
				{Name: "cost-center", Value: []byte(`"R&D"`)},
			},
			hiddenValues: []string{"cost-center", "R&D"},
		},
		{
			name: "name appears twice",
			changes: []app.AttributeChangeInput{
				{Name: "team", Value: []byte(`"A"`)},
				{Name: "team", Value: []byte(`"B"`)},
			},
			hiddenValues: []string{"team", "A", "B"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeResourceAttributesRepository{}
			useCase, err := app.NewUpdateResourceAttributes(repo)
			if err != nil {
				t.Fatalf("NewUpdateResourceAttributes: %v", err)
			}

			// SUT
			got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
				Tenant:  "acme",
				Type:    "document",
				ID:      "42",
				Changes: tc.changes,
			})

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid attribute name")
			assertMessageHidesValues(t, err.(*app.Error).Message(), tc.hiddenValues...)
			if !errors.Is(err, domain.ErrInvalidAttributeName) {
				t.Errorf("error %v does not wrap ErrInvalidAttributeName", err)
			}
			if repo.updateCalled {
				t.Error("repository was called for an invalid name")
			}
			if got != nil {
				t.Errorf("Execute returned attributes alongside the error: %v", got)
			}
		})
	}
}

// TestInvalidAttributeValueIsRejected verifies every value outside the domain rules is rejected as
// invalid input without touching the repository and without echoing the received name or value.
func TestInvalidAttributeValueIsRejected(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"long out of range", `9007199254740992`},
		{"set with mixed kinds", `["a",1]`},
		{"set with duplicate elements", `["a","a"]`},
		{"record with duplicate field", `{"geo":{"a":1,"a":2}}`},
		{"record nested 33 levels deep", nestedRecordJSON(33)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeResourceAttributesRepository{}
			useCase, err := app.NewUpdateResourceAttributes(repo)
			if err != nil {
				t.Fatalf("NewUpdateResourceAttributes: %v", err)
			}

			// SUT
			got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
				Tenant: "acme",
				Type:   "document",
				ID:     "42",
				Changes: []app.AttributeChangeInput{
					{Name: "team", Value: []byte(tc.value)},
				},
			})

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid attribute value")
			assertMessageHidesValues(t, err.(*app.Error).Message(), "team", tc.value)
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Errorf("error %v does not wrap ErrInvalidAttributeValue", err)
			}
			if repo.updateCalled {
				t.Error("repository was called for an invalid value")
			}
			if got != nil {
				t.Errorf("Execute returned attributes alongside the error: %v", got)
			}
		})
	}
}

// TestUpdateResourceAttributesUnknownResourceIsNotFound verifies a repository's not-found failure
// becomes an actionable not-found error.
func TestUpdateResourceAttributesUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	repo := &fakeResourceAttributesRepository{updateErr: domain.ErrResourceNotFound}
	useCase, err := app.NewUpdateResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewUpdateResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "404",
		Changes: []app.AttributeChangeInput{
			{Name: "team", Value: []byte(`"A"`)},
		},
	})

	// Assert
	assertAppError(t, err, app.KindNotFound, "resource not found")
	assertMessageHidesValues(t, err.(*app.Error).Message(), "404")
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("error %v does not wrap ErrResourceNotFound", err)
	}
	if !repo.updateCalled {
		t.Error("repository was not called")
	}
	if got != nil {
		t.Errorf("Execute returned attributes alongside the error: %v", got)
	}
}

// TestUpdateResourceAttributesWrapsUnexpectedRepositoryErrors verifies any other repository failure
// is not an *app.Error, still wraps the cause and names the URN for logs.
func TestUpdateResourceAttributesWrapsUnexpectedRepositoryErrors(t *testing.T) {
	// Setup
	cause := errors.New("database down")
	repo := &fakeResourceAttributesRepository{updateErr: cause}
	useCase, err := app.NewUpdateResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewUpdateResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
		Changes: []app.AttributeChangeInput{
			{Name: "team", Value: []byte(`"A"`)},
		},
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

// TestSeveralAttributesChangeInOneRequest verifies the callback applies set and remove changes to
// the stored aggregate and that Execute returns that aggregate after the change.
func TestSeveralAttributesChangeInOneRequest(t *testing.T) {
	// Setup
	urn := mustGetURN(t, "acme", "document", "42")
	team := mustTestAttributeName(t, "team")
	classification := mustTestAttributeName(t, "classification")
	draft := mustTestAttributeName(t, "draft")
	attributes := mustTestResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team:           mustTestStringValue(t, "A"),
		classification: mustTestStringValue(t, "confidential"),
		draft:          domain.NewBooleanValue(true),
	})
	repo := &fakeResourceAttributesRepository{attributes: attributes}
	useCase, err := app.NewUpdateResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewUpdateResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
		Changes: []app.AttributeChangeInput{
			{Name: "team", Value: []byte(`"B"`)},
			{Name: "classification", Value: []byte(`"public"`)},
			{Name: "draft", Remove: true},
		},
	})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotUpdateURN != urn {
		t.Errorf("repository got URN %v, want %v", repo.gotUpdateURN, urn)
	}
	if got != attributes {
		t.Errorf("Execute returned %p, want the updated aggregate %p", got, attributes)
	}
	if value, ok := got.Value(team); !ok || !value.Equal(mustTestStringValue(t, "B")) {
		t.Errorf("team = %v, present %v; want B", value, ok)
	}
	if value, ok := got.Value(classification); !ok || !value.Equal(mustTestStringValue(t, "public")) {
		t.Errorf("classification = %v, present %v; want public", value, ok)
	}
	if _, ok := got.Value(draft); ok {
		t.Error("draft was not removed")
	}
}

// TestUpdateRemoveIgnoresValue verifies a remove change skips value validation and deletes the
// named attribute even when the value bytes are not valid JSON.
func TestUpdateRemoveIgnoresValue(t *testing.T) {
	// Setup
	urn := mustGetURN(t, "acme", "document", "42")
	team := mustTestAttributeName(t, "team")
	attributes := mustTestResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team: mustTestStringValue(t, "A"),
	})
	repo := &fakeResourceAttributesRepository{attributes: attributes}
	useCase, err := app.NewUpdateResourceAttributes(repo)
	if err != nil {
		t.Fatalf("NewUpdateResourceAttributes: %v", err)
	}

	// SUT
	got, err := useCase.Execute(context.Background(), app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
		Changes: []app.AttributeChangeInput{
			{Name: "team", Value: []byte("not valid JSON"), Remove: true},
		},
	})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if _, ok := got.Value(team); ok {
		t.Error("team was not removed")
	}
}
