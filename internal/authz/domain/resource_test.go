package domain_test

import (
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func TestResource_ResourceIsCreatedFromAURN(t *testing.T) {
	urn, err := domain.ParseResourceURN("urn:gac:acme:document:42")
	if err != nil {
		t.Fatalf("ParseResourceURN: %v", err)
	}
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	if resource.URN() != urn {
		t.Errorf("URN() = %v, want %v", resource.URN(), urn)
	}
}

func TestResource_ResourceWithoutAURNIsRejected(t *testing.T) {
	resource, err := domain.NewResource(domain.ResourceURN{})
	if err == nil {
		t.Fatal("NewResource accepted a zero ResourceURN")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
	if resource != nil {
		t.Errorf("NewResource returned a resource alongside the error: %v", resource)
	}
}
