package domain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxSafeLong    = 1<<53 - 1
	maxSetElements = 100
	maxRecordDepth = 4
	maxValueBytes  = 4096
)

// ErrInvalidAttributeValue is wrapped by every error raised while building or parsing an
// attribute value.
var ErrInvalidAttributeValue = errors.New("invalid attribute value")

// AttributeKind is the kind of an attribute value.
type AttributeKind int

const (
	// KindString is a string value.
	KindString AttributeKind = iota + 1
	// KindLong is an integer value within +(2^53-1) and -(2^53-1).
	KindLong
	// KindBoolean is a boolean value.
	KindBoolean
	// KindSet is a set of distinct scalar values of one kind.
	KindSet
	// KindRecord is a record mapping field names to values of any kind.
	KindRecord
)

// String returns the name of the kind.
func (k AttributeKind) String() string {
	switch k {
	case KindString:
		return "string"
	case KindLong:
		return "long"
	case KindBoolean:
		return "boolean"
	case KindSet:
		return "set"
	case KindRecord:
		return "record"
	default:
		return ""
	}
}

// AttributeValue is an immutable typed value of an attribute.
type AttributeValue struct {
	kind     AttributeKind
	text     string
	long     int64
	boolean  bool
	elements []AttributeValue
	fields   map[AttributeName]AttributeValue
}

// NewStringValue builds a string attribute value. The text must be valid UTF-8 and contain no
// U+0000.
func NewStringValue(text string) (AttributeValue, error) {
	if !utf8.ValidString(text) {
		return AttributeValue{}, fmt.Errorf("%w: string must be valid UTF-8", ErrInvalidAttributeValue)
	}
	if strings.ContainsRune(text, 0) {
		return AttributeValue{}, fmt.Errorf("%w: string must not contain U+0000", ErrInvalidAttributeValue)
	}
	value := AttributeValue{kind: KindString, text: text}
	if err := checkValueSize(value); err != nil {
		return AttributeValue{}, err
	}
	return value, nil
}

// NewLongValue builds a long attribute value within ±(2^53-1).
func NewLongValue(n int64) (AttributeValue, error) {
	if n < -maxSafeLong || n > maxSafeLong {
		return AttributeValue{}, fmt.Errorf("%w: long must be between %d and %d", ErrInvalidAttributeValue, -maxSafeLong, maxSafeLong)
	}
	value := AttributeValue{kind: KindLong, long: n}
	if err := checkValueSize(value); err != nil {
		return AttributeValue{}, err
	}
	return value, nil
}

// NewBooleanValue builds a boolean attribute value.
func NewBooleanValue(b bool) AttributeValue {
	return AttributeValue{kind: KindBoolean, boolean: b}
}

// NewSetValue builds a set of distinct scalar values of one kind, at most 100 elements.
func NewSetValue(elements ...AttributeValue) (AttributeValue, error) {
	if len(elements) > maxSetElements {
		return AttributeValue{}, fmt.Errorf("%w: set must have at most %d elements", ErrInvalidAttributeValue, maxSetElements)
	}
	var elementKind AttributeKind
	// AttributeValue is not comparable because of its slice and map fields, so duplicates are
	// checked with Equal after sorting.
	sorted := make([]AttributeValue, len(elements))
	copy(sorted, elements)
	for _, element := range sorted {
		if !isScalarKind(element.kind) {
			return AttributeValue{}, fmt.Errorf("%w: set elements must be scalars", ErrInvalidAttributeValue)
		}
		if elementKind == 0 {
			elementKind = element.kind
		} else if element.kind != elementKind {
			return AttributeValue{}, fmt.Errorf("%w: set elements must all have the same kind", ErrInvalidAttributeValue)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		return compareScalars(sorted[i], sorted[j]) < 0
	})
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1].Equal(sorted[i]) {
			return AttributeValue{}, fmt.Errorf("%w: set elements must be distinct", ErrInvalidAttributeValue)
		}
	}
	value := AttributeValue{kind: KindSet, elements: sorted}
	if err := checkValueSize(value); err != nil {
		return AttributeValue{}, err
	}
	return value, nil
}

// NewRecordValue builds a record from its fields, nested at most 4 levels deep.
func NewRecordValue(fields map[AttributeName]AttributeValue) (AttributeValue, error) {
	copied := make(map[AttributeName]AttributeValue, len(fields))
	maxChildDepth := 0
	for name, value := range fields {
		if !validAttributeNameValue(name) {
			return AttributeValue{}, fmt.Errorf("%w: field name is invalid", ErrInvalidAttributeValue)
		}
		if !validValueKind(value.kind) {
			return AttributeValue{}, fmt.Errorf("%w: record field value is invalid", ErrInvalidAttributeValue)
		}
		if depth := recordDepth(value); depth > maxChildDepth {
			maxChildDepth = depth
		}
		copied[name] = value
	}
	if maxChildDepth+1 > maxRecordDepth {
		return AttributeValue{}, fmt.Errorf("%w: record must be nested at most %d levels deep", ErrInvalidAttributeValue, maxRecordDepth)
	}
	value := AttributeValue{kind: KindRecord, fields: copied}
	if err := checkValueSize(value); err != nil {
		return AttributeValue{}, err
	}
	return value, nil
}

// Kind is the kind of the value.
func (v AttributeValue) Kind() AttributeKind { return v.kind }

// Text returns the string text of a string value.
func (v AttributeValue) Text() (string, bool) {
	if v.kind != KindString {
		return "", false
	}
	return v.text, true
}

// Long returns the integer of a long value.
func (v AttributeValue) Long() (int64, bool) {
	if v.kind != KindLong {
		return 0, false
	}
	return v.long, true
}

// Boolean returns the boolean of a boolean value.
func (v AttributeValue) Boolean() (bool, bool) {
	if v.kind != KindBoolean {
		return false, false
	}
	return v.boolean, true
}

// Elements returns a sorted copy of the elements of a set, or nil for any other kind.
func (v AttributeValue) Elements() []AttributeValue {
	if v.kind != KindSet {
		return nil
	}
	elements := make([]AttributeValue, len(v.elements))
	copy(elements, v.elements)
	return elements
}

// Fields returns a copy of the fields of a record, or nil for any other kind.
func (v AttributeValue) Fields() map[AttributeName]AttributeValue {
	if v.kind != KindRecord {
		return nil
	}
	fields := make(map[AttributeName]AttributeValue, len(v.fields))
	for name, field := range v.fields {
		fields[name] = field
	}
	return fields
}

// Equal reports whether v and other have the same kind and value.
func (v AttributeValue) Equal(other AttributeValue) bool {
	if v.kind != other.kind {
		return false
	}
	switch v.kind {
	case KindString:
		return v.text == other.text
	case KindLong:
		return v.long == other.long
	case KindBoolean:
		return v.boolean == other.boolean
	case KindSet:
		if len(v.elements) != len(other.elements) {
			return false
		}
		for i := range v.elements {
			if !v.elements[i].Equal(other.elements[i]) {
				return false
			}
		}
		return true
	case KindRecord:
		if len(v.fields) != len(other.fields) {
			return false
		}
		for name, field := range v.fields {
			otherField, ok := other.fields[name]
			if !ok || !field.Equal(otherField) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func validAttributeNameValue(name AttributeName) bool {
	return len(name.name) >= minAttributeNameLength &&
		len(name.name) <= maxAttributeNameLength &&
		attributeNameRegexp.MatchString(name.name)
}

func isScalarKind(kind AttributeKind) bool {
	return kind == KindString || kind == KindLong || kind == KindBoolean
}

func validValueKind(kind AttributeKind) bool {
	return isScalarKind(kind) || kind == KindSet || kind == KindRecord
}

func compareScalars(a, b AttributeValue) int {
	switch a.kind {
	case KindString:
		return strings.Compare(a.text, b.text)
	case KindLong:
		switch {
		case a.long < b.long:
			return -1
		case a.long > b.long:
			return 1
		default:
			return 0
		}
	case KindBoolean:
		switch {
		case !a.boolean && b.boolean:
			return -1
		case a.boolean && !b.boolean:
			return 1
		default:
			return 0
		}
	default:
		return 0
	}
}

func recordDepth(v AttributeValue) int {
	if v.kind != KindRecord {
		return 0
	}
	maxChildDepth := 0
	for _, field := range v.fields {
		if depth := recordDepth(field); depth > maxChildDepth {
			maxChildDepth = depth
		}
	}
	return maxChildDepth + 1
}

func checkValueSize(v AttributeValue) error {
	data, err := v.MarshalJSON()
	if err != nil {
		return err
	}
	if len(data) > maxValueBytes {
		return fmt.Errorf("%w: JSON form must be at most %d bytes", ErrInvalidAttributeValue, maxValueBytes)
	}
	return nil
}
