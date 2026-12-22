package app_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

func mustAppError(t *testing.T, kind app.ErrorKind, message string, cause error) *app.Error {
	t.Helper()
	appErr, err := app.NewError(kind, message, cause)
	if err != nil {
		t.Fatalf("NewError: %v", err)
	}
	return appErr
}

// TestErrorText verifies Error returns the public message alone without a cause and the message
// followed by the cause when there is one.
func TestErrorText(t *testing.T) {
	// SUT
	withoutCause := mustAppError(t, app.KindInvalidInput, "invalid page", nil)
	withCause := mustAppError(t, app.KindNotFound, "resource not found", domain.ErrResourceNotFound)

	// Assert
	if got := withoutCause.Error(); got != "invalid page" {
		t.Errorf("Error() = %q, want %q", got, "invalid page")
	}
	if got, want := withCause.Error(), "resource not found: resource not found"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestErrorKindAndMessage verifies the error exposes the kind and public message it was built
// with.
func TestErrorKindAndMessage(t *testing.T) {
	// SUT
	appErr := mustAppError(t, app.KindInvalidInput, "invalid page size", nil)

	// Assert
	if appErr.Kind() != app.KindInvalidInput {
		t.Errorf("Kind() = %v, want %v", appErr.Kind(), app.KindInvalidInput)
	}
	if got := appErr.Message(); got != "invalid page size" {
		t.Errorf("Message() = %q, want %q", got, "invalid page size")
	}
}

// TestErrorUnwrapMatchesTheCause verifies Unwrap returns the cause so errors.Is recognizes a
// domain sentinel.
func TestErrorUnwrapMatchesTheCause(t *testing.T) {
	// Setup
	appErr := mustAppError(t, app.KindInvalidInput, "invalid resource URN", domain.ErrInvalidResourceURN)

	// Assert
	if !errors.Is(appErr, domain.ErrInvalidResourceURN) {
		t.Errorf("errors.Is(%v, ErrInvalidResourceURN) = false, want true", appErr)
	}
}

// TestNewErrorAcceptsKindAlreadyExists verifies NewError accepts the already-exists kind, so
// use cases can report a stored URN as an actionable error.
func TestNewErrorAcceptsKindAlreadyExists(t *testing.T) {
	// SUT
	appErr, err := app.NewError(app.KindAlreadyExists, "resource already exists", nil)

	// Assert
	if err != nil {
		t.Fatalf("NewError: %v", err)
	}
	if appErr.Kind() != app.KindAlreadyExists {
		t.Errorf("Kind() = %v, want %v", appErr.Kind(), app.KindAlreadyExists)
	}
	if got := appErr.Message(); got != "resource already exists" {
		t.Errorf("Message() = %q, want %q", got, "resource already exists")
	}
}

// TestErrorIsFoundThroughWrapping verifies errors.As finds an *app.Error wrapped with context.
func TestErrorIsFoundThroughWrapping(t *testing.T) {
	// Setup
	appErr := mustAppError(t, app.KindNotFound, "resource not found", domain.ErrResourceNotFound)
	wrapped := fmt.Errorf("getting resource: %w", appErr)

	// SUT
	var found *app.Error

	// Assert
	if !errors.As(wrapped, &found) {
		t.Fatalf("errors.As(%v, *app.Error) = false, want true", wrapped)
	}
	if found != appErr {
		t.Errorf("errors.As found %p, want %p", found, appErr)
	}
}
