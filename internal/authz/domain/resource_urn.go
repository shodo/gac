// Package domain holds the authz bounded context's domain model.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	resourceURNPrefix = "urn:gac:"
	partSeparator     = ":"
	minPartLength     = 1
	maxPartLength     = 64
	partPatternText   = `^[A-Za-z0-9-]+$`
)

var partPattern = regexp.MustCompile(partPatternText)

// ErrInvalidResourceURN is wrapped by every error raised while validating or parsing a resource
// URN.
var ErrInvalidResourceURN = errors.New("invalid resource URN")

// ResourceURN identifies a resource by its tenant, type and id.
type ResourceURN struct {
	tenant       string
	resourceType string
	id           string
}

// NewResourceURN builds a resource URN from its three parts.
func NewResourceURN(tenant, resourceType, id string) (ResourceURN, error) {
	if err := validatePart("tenant", tenant); err != nil {
		return ResourceURN{}, err
	}
	if err := validatePart("type", resourceType); err != nil {
		return ResourceURN{}, err
	}
	if err := validatePart("id", id); err != nil {
		return ResourceURN{}, err
	}
	return ResourceURN{tenant: tenant, resourceType: resourceType, id: id}, nil
}

// ParseResourceURN parses the canonical text form urn:gac:<tenant>:<type>:<id>.
func ParseResourceURN(text string) (ResourceURN, error) {
	if !strings.HasPrefix(text, resourceURNPrefix) {
		return ResourceURN{}, fmt.Errorf("%w: prefix: must start with %q", ErrInvalidResourceURN, resourceURNPrefix)
	}
	// Split on the first two separators only: anything after them belongs to the id, which
	// NewResourceURN then rejects (a separator is not a valid part character).
	tenant, rest, found := strings.Cut(strings.TrimPrefix(text, resourceURNPrefix), partSeparator)
	if !found {
		return ResourceURN{}, fmt.Errorf("%w: type: missing", ErrInvalidResourceURN)
	}
	resourceType, id, found := strings.Cut(rest, partSeparator)
	if !found {
		return ResourceURN{}, fmt.Errorf("%w: id: missing", ErrInvalidResourceURN)
	}
	return NewResourceURN(tenant, resourceType, id)
}

// Tenant is the part of the URN naming the tenant that owns the resource.
func (u ResourceURN) Tenant() string { return u.tenant }

// Type is the part of the URN naming the resource type.
func (u ResourceURN) Type() string { return u.resourceType }

// ID is the part of the URN identifying the resource within its tenant and type.
func (u ResourceURN) ID() string { return u.id }

// String returns the canonical text form of the URN, urn:gac:<tenant>:<type>:<id>.
func (u ResourceURN) String() string {
	return resourceURNPrefix + u.tenant + partSeparator + u.resourceType + partSeparator + u.id
}

func validatePart(part, value string) error {
	if len(value) < minPartLength || len(value) > maxPartLength {
		return fmt.Errorf("%w: %s: must be %d to %d characters", ErrInvalidResourceURN, part, minPartLength, maxPartLength)
	}
	if !partPattern.MatchString(value) {
		return fmt.Errorf("%w: %s: must contain only ASCII letters, digits and hyphens", ErrInvalidResourceURN, part)
	}
	return nil
}
