package domain

import (
	"errors"
	"fmt"
	"regexp"
)

const (
	minAttributeNameLength = 1
	maxAttributeNameLength = 64
	attributeNamePattern   = `^[A-Za-z][A-Za-z0-9_]*$`
)

var attributeNameRegexp = regexp.MustCompile(attributeNamePattern)

// ErrInvalidAttributeName is wrapped by every error raised while validating an attribute name.
var ErrInvalidAttributeName = errors.New("invalid attribute name")

// AttributeName names an attribute or a record field. It is case-sensitive and never normalized.
type AttributeName struct {
	name string
}

// NewAttributeName builds an attribute name from its text.
func NewAttributeName(name string) (AttributeName, error) {
	if len(name) < minAttributeNameLength || len(name) > maxAttributeNameLength {
		return AttributeName{}, fmt.Errorf("%w: must be %d to %d characters", ErrInvalidAttributeName, minAttributeNameLength, maxAttributeNameLength)
	}
	if !attributeNameRegexp.MatchString(name) {
		return AttributeName{}, fmt.Errorf("%w: must start with an ASCII letter and contain only ASCII letters, digits and underscores", ErrInvalidAttributeName)
	}
	return AttributeName{name: name}, nil
}

// String returns the exact name that was given when the attribute name was built.
func (n AttributeName) String() string { return n.name }
