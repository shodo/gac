package domain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func TestErrorsAreToldApart(t *testing.T) {
	targets := map[string]error{
		"resource not found":      domain.ErrResourceNotFound,
		"resource already exists": domain.ErrResourceAlreadyExists,
		"invalid resource URN":    domain.ErrInvalidResourceURN,
	}
	for targetName, target := range targets {
		candidates := map[string]error{
			targetName: target,
			"wrapped":  fmt.Errorf("wrapping: %w", target),
		}
		for candidateName, candidate := range candidates {
			for otherName, other := range targets {
				if otherName == targetName {
					continue
				}
				if errors.Is(candidate, other) {
					t.Errorf("%s %s matches %s", targetName, candidateName, otherName)
				}
			}
			if !errors.Is(candidate, target) {
				t.Errorf("%s %s does not match itself", targetName, candidateName)
			}
		}
	}
}
