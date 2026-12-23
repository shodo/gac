package domain

import (
	"errors"
	"fmt"
	"sort"
)

const (
	maxAttributesPerResource     = 100
	invalidAttributeNameMessage  = "%w: attribute name is invalid"
	invalidAttributeValueMessage = "%w: attribute value is invalid"
	tooManyAttributesMessage     = "%w: at most %d attributes per resource"
)

// ErrTooManyAttributes is returned when a resource would hold more than the maximum number of
// attributes.
var ErrTooManyAttributes = errors.New("too many attributes")

// ResourceAttributes is the set of attributes of one resource. Changes are applied atomically.
type ResourceAttributes struct {
	urn    ResourceURN
	values map[AttributeName]AttributeValue
}

// NewResourceAttributes builds the attributes of a resource, validating the URN, names, values and
// count.
func NewResourceAttributes(urn ResourceURN, values map[AttributeName]AttributeValue) (*ResourceAttributes, error) {
	if urn == (ResourceURN{}) {
		return nil, fmt.Errorf("%w: resource URN is zero", ErrInvalidResourceURN)
	}
	if len(values) > maxAttributesPerResource {
		return nil, fmt.Errorf(tooManyAttributesMessage, ErrTooManyAttributes, maxAttributesPerResource)
	}
	copied := make(map[AttributeName]AttributeValue, len(values))
	for name, value := range values {
		if !validAttributeNameValue(name) {
			return nil, fmt.Errorf(invalidAttributeNameMessage, ErrInvalidAttributeName)
		}
		if !validValueKind(value.kind) {
			return nil, fmt.Errorf(invalidAttributeValueMessage, ErrInvalidAttributeValue)
		}
		copied[name] = value
	}
	return &ResourceAttributes{urn: urn, values: copied}, nil
}

// URN is the resource the attributes belong to.
func (a *ResourceAttributes) URN() ResourceURN { return a.urn }

// Names returns the attribute names sorted byte by byte.
func (a *ResourceAttributes) Names() []AttributeName {
	names := make([]AttributeName, 0, len(a.values))
	for name := range a.values {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return names[i].name < names[j].name
	})
	return names
}

// Value returns the value of the named attribute and reports whether it is present.
func (a *ResourceAttributes) Value(name AttributeName) (AttributeValue, bool) {
	value, ok := a.values[name]
	return value, ok
}

// Apply applies all changes or none: the resulting set must still hold at most the maximum number
// of attributes.
func (a *ResourceAttributes) Apply(changes AttributeChanges) error {
	next := make(map[AttributeName]AttributeValue, len(a.values)+len(changes.changes))
	for name, value := range a.values {
		next[name] = value
	}
	for _, change := range changes.changes {
		if !validAttributeNameValue(change.name) {
			return fmt.Errorf(invalidAttributeNameMessage, ErrInvalidAttributeName)
		}
		if change.remove {
			delete(next, change.name)
			continue
		}
		if !validValueKind(change.value.kind) {
			return fmt.Errorf(invalidAttributeValueMessage, ErrInvalidAttributeValue)
		}
		next[change.name] = change.value
	}
	if len(next) > maxAttributesPerResource {
		return fmt.Errorf(tooManyAttributesMessage, ErrTooManyAttributes, maxAttributesPerResource)
	}
	a.values = next
	return nil
}

// AttributeChange sets or removes one named attribute.
type AttributeChange struct {
	name   AttributeName
	value  AttributeValue
	remove bool
}

// SetAttribute builds a change that sets name to value.
func SetAttribute(name AttributeName, value AttributeValue) AttributeChange {
	return AttributeChange{name: name, value: value}
}

// RemoveAttribute builds a change that removes name.
func RemoveAttribute(name AttributeName) AttributeChange {
	return AttributeChange{name: name, remove: true}
}

// AttributeChanges is a validated set of changes to the attributes of one resource.
type AttributeChanges struct {
	changes []AttributeChange
}

// NewAttributeChanges builds a set of changes, rejecting any name changed more than once.
func NewAttributeChanges(changes ...AttributeChange) (AttributeChanges, error) {
	seen := make(map[AttributeName]struct{}, len(changes))
	copied := make([]AttributeChange, len(changes))
	for i, change := range changes {
		if !validAttributeNameValue(change.name) {
			return AttributeChanges{}, fmt.Errorf(invalidAttributeNameMessage, ErrInvalidAttributeName)
		}
		if _, duplicate := seen[change.name]; duplicate {
			return AttributeChanges{}, fmt.Errorf("%w: attribute changed more than once", ErrInvalidAttributeName)
		}
		seen[change.name] = struct{}{}
		copied[i] = change
	}
	return AttributeChanges{changes: copied}, nil
}
