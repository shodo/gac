package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

// TestAttributeName_ValidNamesAreAccepted verifies every identifier-shaped name within the length
// bounds is created unchanged, since policies refer to attributes by their exact name.
func TestAttributeName_ValidNamesAreAccepted(t *testing.T) {
	names := []string{"team", "costCenter", "max_level_2", strings.Repeat("a", 64)}
	for _, raw := range names {
		t.Run(raw, func(t *testing.T) {
			// Setup
			input := raw

			// SUT
			name, err := domain.NewAttributeName(input)

			// Assert
			if err != nil {
				t.Fatalf("NewAttributeName(%q): %v", input, err)
			}
			if got := name.String(); got != input {
				t.Errorf("String() = %q, want %q unchanged", got, input)
			}
		})
	}
}

// TestAttributeName_InvalidNamesAreRejected verifies names outside the identifier rules fail with
// "invalid attribute name" so no value object can hold a name policies could not reference.
func TestAttributeName_InvalidNamesAreRejected(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"65 characters", strings.Repeat("a", 65)},
		{"starts with digit", "1team"},
		{"starts with underscore", "_team"},
		{"contains hyphen", "cost-center"},
		{"contains dot", "cost.center"},
		{"contains colon", "cost:center"},
		{"contains space", "cost center"},
		{"contains non-ASCII letter", "café"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			input := tc.value

			// SUT
			name, err := domain.NewAttributeName(input)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeName) {
				t.Fatalf("NewAttributeName(%q) error = %v, want ErrInvalidAttributeName", input, err)
			}
			if name.String() != "" {
				t.Errorf("NewAttributeName returned name %q alongside the error", name)
			}
		})
	}
}

// TestAttributeName_NamesDifferingOnlyInCaseAreDistinct verifies names are compared
// case-sensitively, because lowercasing would make two client attributes collide.
func TestAttributeName_NamesDifferingOnlyInCaseAreDistinct(t *testing.T) {
	// Setup
	lower, err := domain.NewAttributeName("owner")
	if err != nil {
		t.Fatalf("NewAttributeName owner: %v", err)
	}
	upper, err := domain.NewAttributeName("Owner")
	if err != nil {
		t.Fatalf("NewAttributeName Owner: %v", err)
	}

	// SUT
	equal := lower == upper

	// Assert
	if equal {
		t.Errorf("%q == %q; want distinct", lower, upper)
	}
}
