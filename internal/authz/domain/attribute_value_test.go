package domain_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func mustAttributeName(t *testing.T, raw string) domain.AttributeName {
	t.Helper()
	name, err := domain.NewAttributeName(raw)
	if err != nil {
		t.Fatalf("NewAttributeName(%q): %v", raw, err)
	}
	return name
}

func mustStringValue(t *testing.T, text string) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewStringValue(text)
	if err != nil {
		t.Fatalf("NewStringValue(%q): %v", text, err)
	}
	return value
}

func mustLongValue(t *testing.T, n int64) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewLongValue(n)
	if err != nil {
		t.Fatalf("NewLongValue(%d): %v", n, err)
	}
	return value
}

func mustSetValue(t *testing.T, elements ...domain.AttributeValue) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewSetValue(elements...)
	if err != nil {
		t.Fatalf("NewSetValue: %v", err)
	}
	return value
}

func mustRecordValue(t *testing.T, fields map[domain.AttributeName]domain.AttributeValue) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewRecordValue(fields)
	if err != nil {
		t.Fatalf("NewRecordValue: %v", err)
	}
	return value
}

// TestAttributeValue_ScalarsWithinTheRulesAreAccepted verifies every scalar kind holds a value
// inside its domain rules, so callers never see a truncated or coerced scalar.
func TestAttributeValue_ScalarsWithinTheRulesAreAccepted(t *testing.T) {
	// Setup
	values := []struct {
		name     string
		build    func() (domain.AttributeValue, error)
		wantKind domain.AttributeKind
		check    func(domain.AttributeValue) bool
	}{
		{
			name:     "empty string",
			build:    func() (domain.AttributeValue, error) { return domain.NewStringValue("") },
			wantKind: domain.KindString,
			check: func(v domain.AttributeValue) bool {
				text, ok := v.Text()
				return ok && text == ""
			},
		},
		{
			name:     "string R&D",
			build:    func() (domain.AttributeValue, error) { return domain.NewStringValue("R&D") },
			wantKind: domain.KindString,
			check: func(v domain.AttributeValue) bool {
				text, ok := v.Text()
				return ok && text == "R&D"
			},
		},
		{
			name:     "maximum long",
			build:    func() (domain.AttributeValue, error) { return domain.NewLongValue(9007199254740991) },
			wantKind: domain.KindLong,
			check: func(v domain.AttributeValue) bool {
				n, ok := v.Long()
				return ok && n == 9007199254740991
			},
		},
		{
			name:     "minimum long",
			build:    func() (domain.AttributeValue, error) { return domain.NewLongValue(-9007199254740991) },
			wantKind: domain.KindLong,
			check: func(v domain.AttributeValue) bool {
				n, ok := v.Long()
				return ok && n == -9007199254740991
			},
		},
		{
			name:     "boolean false",
			build:    func() (domain.AttributeValue, error) { return domain.NewBooleanValue(false), nil },
			wantKind: domain.KindBoolean,
			check: func(v domain.AttributeValue) bool {
				b, ok := v.Boolean()
				return ok && !b
			},
		},
	}
	for _, tc := range values {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			build := tc.build

			// SUT
			value, err := build()

			// Assert
			if err != nil {
				t.Fatalf("building value: %v", err)
			}
			if value.Kind() != tc.wantKind {
				t.Errorf("Kind() = %v, want %v", value.Kind(), tc.wantKind)
			}
			if !tc.check(value) {
				t.Errorf("value accessor did not return the built scalar")
			}
		})
	}
}

// TestAttributeValue_LongOutOfRangeIsRejected verifies longs beyond ±(2^53-1) are refused so every
// JSON client can read a stored value exactly.
func TestAttributeValue_LongOutOfRangeIsRejected(t *testing.T) {
	for _, n := range []int64{9007199254740992, -9007199254740992} {
		t.Run("long", func(t *testing.T) {
			// Setup
			input := n

			// SUT
			_, err := domain.NewLongValue(input)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("NewLongValue(%d) error = %v, want ErrInvalidAttributeValue", input, err)
			}
		})
	}
}

// TestAttributeValue_StringWithU0000OrInvalidUTF8IsRejected verifies strings that cannot be stored
// faithfully as JSON text are refused.
func TestAttributeValue_StringWithU0000OrInvalidUTF8IsRejected(t *testing.T) {
	for _, input := range []string{"a\x00b", string([]byte{0xff, 0xfe})} {
		t.Run("string", func(t *testing.T) {
			// Setup
			text := input

			// SUT
			_, err := domain.NewStringValue(text)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("NewStringValue with invalid text error = %v, want ErrInvalidAttributeValue", err)
			}
		})
	}
}

// TestAttributeValue_SetOfOneScalarKindIsAccepted verifies homogeneous scalar sets in any order and
// the empty set are accepted.
func TestAttributeValue_SetOfOneScalarKindIsAccepted(t *testing.T) {
	// Setup
	stringSet := []domain.AttributeValue{mustStringValue(t, "a"), mustStringValue(t, "b")}
	longSet := []domain.AttributeValue{mustLongValue(t, 1), mustLongValue(t, 2)}
	cases := []struct {
		name     string
		elements []domain.AttributeValue
	}{
		{"strings", stringSet},
		{"longs", longSet},
		{"empty", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			elements := tc.elements

			// SUT
			value, err := domain.NewSetValue(elements...)

			// Assert
			if err != nil {
				t.Fatalf("NewSetValue: %v", err)
			}
			if value.Kind() != domain.KindSet {
				t.Errorf("Kind() = %v, want set", value.Kind())
			}
			if got := len(value.Elements()); got != len(elements) {
				t.Errorf("Elements() has %d entries, want %d", got, len(elements))
			}
		})
	}
}

// TestAttributeValue_MixedOrNestedSetIsRejected verifies a set only holds scalars of one kind.
func TestAttributeValue_MixedOrNestedSetIsRejected(t *testing.T) {
	// Setup
	emptySet := mustSetValue(t)
	emptyRecord := mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{})
	cases := []struct {
		name     string
		elements []domain.AttributeValue
	}{
		{"mixed kinds", []domain.AttributeValue{mustStringValue(t, "a"), mustLongValue(t, 1)}},
		{"nested set", []domain.AttributeValue{emptySet}},
		{"nested record", []domain.AttributeValue{emptyRecord}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			elements := tc.elements

			// SUT
			_, err := domain.NewSetValue(elements...)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("NewSetValue error = %v, want ErrInvalidAttributeValue", err)
			}
		})
	}
}

// TestAttributeValue_DuplicateSetElementsAreRejected verifies a set holds distinct elements, so
// the size of a set counts distinct values.
func TestAttributeValue_DuplicateSetElementsAreRejected(t *testing.T) {
	// Setup
	element := mustStringValue(t, "a")

	// SUT
	_, err := domain.NewSetValue(element, element)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("NewSetValue with duplicate element error = %v, want ErrInvalidAttributeValue", err)
	}
}

// TestAttributeValue_SetOfManyElementsIsAccepted verifies a set has no element limit, so a set of
// 1000 distinct strings is created.
func TestAttributeValue_SetOfManyElementsIsAccepted(t *testing.T) {
	// Setup
	elements := make([]domain.AttributeValue, 1000)
	for i := range elements {
		elements[i] = mustStringValue(t, fmt.Sprintf("element%d", i))
	}

	// SUT
	value, err := domain.NewSetValue(elements...)

	// Assert
	if err != nil {
		t.Fatalf("NewSetValue with 1000 elements: %v", err)
	}
	if got := len(value.Elements()); got != len(elements) {
		t.Errorf("Elements() has %d entries, want %d", got, len(elements))
	}
}

// TestAttributeValue_SetOrderDoesNotMatter verifies two sets holding the same elements compare
// equal whatever order they were built in.
func TestAttributeValue_SetOrderDoesNotMatter(t *testing.T) {
	// Setup
	a := mustStringValue(t, "a")
	b := mustStringValue(t, "b")
	first := mustSetValue(t, b, a)
	second := mustSetValue(t, a, b)

	// SUT
	equal := first.Equal(second)

	// Assert
	if !equal {
		t.Error("sets built in different orders are not equal")
	}
}

// TestAttributeValue_NestedRecordIsAccepted verifies a record can hold nested records and sets of
// scalars of any valid name.
func TestAttributeValue_NestedRecordIsAccepted(t *testing.T) {
	// Setup
	geo := mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "country"): mustStringValue(t, "IT"),
	})
	zones := mustSetValue(t, mustStringValue(t, "eu"))
	fields := map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "geo"):   geo,
		mustAttributeName(t, "zones"): zones,
	}

	// SUT
	value, err := domain.NewRecordValue(fields)

	// Assert
	if err != nil {
		t.Fatalf("NewRecordValue: %v", err)
	}
	if value.Kind() != domain.KindRecord {
		t.Fatalf("Kind() = %v, want record", value.Kind())
	}
	gotGeo, ok := value.Fields()[mustAttributeName(t, "geo")]
	if !ok || !gotGeo.Equal(geo) {
		t.Errorf("geo field = %v, present %v; want %v", gotGeo, ok, geo)
	}
	gotZones, ok := value.Fields()[mustAttributeName(t, "zones")]
	if !ok || !gotZones.Equal(zones) {
		t.Errorf("zones field = %v, present %v; want %v", gotZones, ok, zones)
	}
}

// TestAttributeValue_EmptyRecordIsAccepted verifies a record with no fields is a valid value.
func TestAttributeValue_EmptyRecordIsAccepted(t *testing.T) {
	// Setup
	fields := map[domain.AttributeName]domain.AttributeValue{}

	// SUT
	value, err := domain.NewRecordValue(fields)

	// Assert
	if err != nil {
		t.Fatalf("NewRecordValue: %v", err)
	}
	if value.Kind() != domain.KindRecord || len(value.Fields()) != 0 {
		t.Errorf("Kind() = %v with %d fields, want empty record", value.Kind(), len(value.Fields()))
	}
}

// TestAttributeValue_InvalidRecordFieldNameIsRejected verifies a record cannot hold a zero field
// name, which breaks the attribute name rules.
func TestAttributeValue_InvalidRecordFieldNameIsRejected(t *testing.T) {
	// Setup
	fields := map[domain.AttributeName]domain.AttributeValue{
		{}: mustStringValue(t, "value"),
	}

	// SUT
	_, err := domain.NewRecordValue(fields)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("NewRecordValue error = %v, want ErrInvalidAttributeValue", err)
	}
}

func nestedRecord(t *testing.T, levels int) domain.AttributeValue {
	t.Helper()
	value := mustStringValue(t, "leaf")
	field := mustAttributeName(t, "field")
	for range levels {
		value = mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{field: value})
	}
	return value
}

// TestAttributeValue_DeeplyNestedRecordIsAccepted verifies a record nested 32 levels deep is
// created, the deepest record the domain accepts.
func TestAttributeValue_DeeplyNestedRecordIsAccepted(t *testing.T) {
	// SUT
	value := nestedRecord(t, 32)

	// Assert
	field := mustAttributeName(t, "field")
	current := value
	for level := range 32 {
		if current.Kind() != domain.KindRecord {
			t.Fatalf("level %d Kind() = %v, want record", level, current.Kind())
		}
		fields := current.Fields()
		if len(fields) != 1 {
			t.Fatalf("level %d has %d fields, want 1", level, len(fields))
		}
		next, ok := fields[field]
		if !ok {
			t.Fatalf("level %d is missing field %q", level, field)
		}
		current = next
	}
	if current.Kind() != domain.KindString {
		t.Fatalf("leaf Kind() = %v, want string", current.Kind())
	}
	if text, ok := current.Text(); !ok || text != "leaf" {
		t.Errorf("leaf Text() = %q, %v; want \"leaf\", true", text, ok)
	}
}

// TestAttributeValue_RecordNestedTooDeepIsRejected verifies a record nested 33 levels deep is
// rejected with the depth rule, so recursion stays bounded.
func TestAttributeValue_RecordNestedTooDeepIsRejected(t *testing.T) {
	// Setup
	fields := map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "field"): nestedRecord(t, 32),
	}

	// SUT
	_, err := domain.NewRecordValue(fields)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("NewRecordValue error = %v, want ErrInvalidAttributeValue", err)
	}
	if !strings.Contains(err.Error(), "32 levels") {
		t.Errorf("NewRecordValue error = %v, want the depth rule message", err)
	}
}

// TestAttributeValue_CanonicalFormFromConstructors verifies values built through constructors are
// written in canonical order: set elements sorted and record fields sorted by name.
func TestAttributeValue_CanonicalFormFromConstructors(t *testing.T) {
	// Setup
	set := mustSetValue(t, mustStringValue(t, "y"), mustStringValue(t, "x"))
	long := mustLongValue(t, 1)
	record := mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "b"): set,
		mustAttributeName(t, "a"): long,
	})
	booleans := mustSetValue(t, domain.NewBooleanValue(true), domain.NewBooleanValue(false))
	cases := []struct {
		name  string
		value domain.AttributeValue
		want  string
	}{
		{"record with sorted fields and sorted set", record, `{"a":1,"b":["x","y"]}`},
		{"set of booleans", booleans, `[false,true]`},
		{
			name:  "set of longs",
			value: mustSetValue(t, mustLongValue(t, 2), mustLongValue(t, 1)),
			want:  `[1,2]`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			value := tc.value

			// SUT
			data, err := json.Marshal(value)

			// Assert
			if err != nil {
				t.Fatalf("MarshalJSON: %v", err)
			}
			if got := string(data); got != tc.want {
				t.Errorf("JSON = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestAttributeValue_ElementsReturnsACopy verifies changing the slice returned by Elements does
// not change the immutable value, compared with a value built independently.
func TestAttributeValue_ElementsReturnsACopy(t *testing.T) {
	// Setup
	set := mustSetValue(t, mustStringValue(t, "a"), mustStringValue(t, "b"))
	want := mustSetValue(t, mustStringValue(t, "a"), mustStringValue(t, "b"))
	elements := set.Elements()

	// SUT
	elements[0] = mustStringValue(t, "changed")

	// Assert
	if !set.Equal(want) {
		t.Error("set changed after mutating the slice returned by Elements()")
	}
}

// TestAttributeValue_FieldsReturnsACopy verifies changing the map returned by Fields does not
// change the immutable value.
func TestAttributeValue_FieldsReturnsACopy(t *testing.T) {
	// Setup
	name := mustAttributeName(t, "team")
	record := mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{
		name: mustStringValue(t, "A"),
	})
	original := record.Fields()[name]
	fields := record.Fields()

	// SUT
	fields[name] = mustStringValue(t, "B")

	// Assert
	if got := record.Fields()[name]; !got.Equal(original) {
		t.Errorf("record field changed to %v, want %v unchanged", got, original)
	}
}
