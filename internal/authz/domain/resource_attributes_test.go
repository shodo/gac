package domain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func mustResourceAttributes(t *testing.T, urn domain.ResourceURN, values map[domain.AttributeName]domain.AttributeValue) *domain.ResourceAttributes {
	t.Helper()
	attributes, err := domain.NewResourceAttributes(urn, values)
	if err != nil {
		t.Fatalf("NewResourceAttributes: %v", err)
	}
	return attributes
}

func mustAttributeChanges(t *testing.T, changes ...domain.AttributeChange) domain.AttributeChanges {
	t.Helper()
	set, err := domain.NewAttributeChanges(changes...)
	if err != nil {
		t.Fatalf("NewAttributeChanges: %v", err)
	}
	return set
}

func attributeMap(attributes *domain.ResourceAttributes) map[string]string {
	values := make(map[string]string, len(attributes.Names()))
	for _, name := range attributes.Names() {
		value, _ := attributes.Value(name)
		switch value.Kind() {
		case domain.KindString:
			text, _ := value.Text()
			values[name.String()] = "string:" + text
		case domain.KindLong:
			n, _ := value.Long()
			values[name.String()] = fmt.Sprintf("long:%d", n)
		case domain.KindBoolean:
			b, _ := value.Boolean()
			values[name.String()] = fmt.Sprintf("boolean:%t", b)
		default:
			values[name.String()] = value.Kind().String()
		}
	}
	return values
}

// TestResourceAttributes_SeveralAttributesChangeAtOnce verifies applying a set of changes replaces,
// updates and ignores absent removals atomically.
func TestResourceAttributes_SeveralAttributesChangeAtOnce(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	team := mustAttributeName(t, "team")
	classification := mustAttributeName(t, "classification")
	draft := mustAttributeName(t, "draft")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team:           mustStringValue(t, "A"),
		classification: mustStringValue(t, "confidential"),
	})
	changes := mustAttributeChanges(t,
		domain.SetAttribute(team, mustStringValue(t, "B")),
		domain.SetAttribute(classification, mustStringValue(t, "public")),
		domain.RemoveAttribute(draft),
	)

	// SUT
	err := attributes.Apply(changes)

	// Assert
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := attributeMap(attributes)
	want := map[string]string{
		"team":           "string:B",
		"classification": "string:public",
	}
	if len(got) != len(want) {
		t.Fatalf("attributes = %v, want %v", got, want)
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("attribute %s = %q, want %q", name, got[name], value)
		}
	}
}

// TestResourceAttributes_RemovingAnAttribute verifies a remove change deletes only the named
// attribute.
func TestResourceAttributes_RemovingAnAttribute(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	team := mustAttributeName(t, "team")
	draft := mustAttributeName(t, "draft")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team:  mustStringValue(t, "A"),
		draft: domain.NewBooleanValue(true),
	})
	changes := mustAttributeChanges(t, domain.RemoveAttribute(draft))

	// SUT
	err := attributes.Apply(changes)

	// Assert
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := attributeMap(attributes)
	want := map[string]string{"team": "string:A"}
	if len(got) != len(want) || got["team"] != want["team"] {
		t.Errorf("attributes = %v, want %v", got, want)
	}
}

// TestResourceAttributes_ChangingManyAttributesAtOnce verifies a resource has no attribute limit,
// so changes setting 1000 distinct names are all applied.
func TestResourceAttributes_ChangingManyAttributesAtOnce(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{})
	names := make([]domain.AttributeName, 1000)
	rawChanges := make([]domain.AttributeChange, 1000)
	for i := range names {
		names[i] = mustAttributeName(t, fmt.Sprintf("attribute%d", i))
		rawChanges[i] = domain.SetAttribute(names[i], mustStringValue(t, "value"))
	}
	changes := mustAttributeChanges(t, rawChanges...)

	// SUT
	err := attributes.Apply(changes)

	// Assert
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := len(attributes.Names()); got != 1000 {
		t.Fatalf("attributes count = %d, want 1000", got)
	}
	for _, name := range names {
		if _, ok := attributes.Value(name); !ok {
			t.Fatalf("attribute %q is missing", name)
		}
	}
}

// TestResourceAttributes_NameChangedTwiceIsRejected verifies a change set naming one attribute twice
// is rejected with "invalid attribute name", since its outcome would depend on order.
func TestResourceAttributes_NameChangedTwiceIsRejected(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	team := mustAttributeName(t, "team")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team: mustStringValue(t, "A"),
	})
	cases := []struct {
		name    string
		changes []domain.AttributeChange
	}{
		{
			name: "set and remove",
			changes: []domain.AttributeChange{
				domain.SetAttribute(team, mustStringValue(t, "B")),
				domain.RemoveAttribute(team),
			},
		},
		{
			name: "set twice",
			changes: []domain.AttributeChange{
				domain.SetAttribute(team, mustStringValue(t, "B")),
				domain.SetAttribute(team, mustStringValue(t, "C")),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			changes := tc.changes

			// SUT
			_, err := domain.NewAttributeChanges(changes...)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeName) {
				t.Fatalf("NewAttributeChanges error = %v, want ErrInvalidAttributeName", err)
			}
			value, ok := attributes.Value(team)
			if !ok {
				t.Fatal("team attribute disappeared")
			}
			if text, _ := value.Text(); text != "A" {
				t.Errorf("team = %q, want A unchanged", text)
			}
		})
	}
}

// TestResourceAttributes_RemovingAnAbsentNameIsAccepted verifies removing a name the resource does
// not have succeeds and changes nothing.
func TestResourceAttributes_RemovingAnAbsentNameIsAccepted(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	team := mustAttributeName(t, "team")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team: mustStringValue(t, "A"),
	})
	changes := mustAttributeChanges(t, domain.RemoveAttribute(mustAttributeName(t, "draft")))

	// SUT
	err := attributes.Apply(changes)

	// Assert
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := len(attributes.Names()); got != 1 {
		t.Errorf("attributes count = %d, want 1", got)
	}
	if value, ok := attributes.Value(team); !ok || attributeMap(attributes)["team"] != "string:A" {
		t.Errorf("team attribute = %v, present %v; want A unchanged", value, ok)
	}
}

// TestNewResourceAttributes_ZeroURNIsRejected verifies an aggregate cannot exist without the
// identity of the resource it belongs to.
func TestNewResourceAttributes_ZeroURNIsRejected(t *testing.T) {
	// SUT
	attributes, err := domain.NewResourceAttributes(domain.ResourceURN{}, nil)

	// Assert
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Fatalf("NewResourceAttributes error = %v, want ErrInvalidResourceURN", err)
	}
	if attributes != nil {
		t.Errorf("NewResourceAttributes returned attributes alongside the error: %v", attributes)
	}
}

// TestNewResourceAttributes_ZeroValueIsRejected verifies a loaded aggregate cannot hold an invalid
// zero attribute value.
func TestNewResourceAttributes_ZeroValueIsRejected(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	values := map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "team"): {},
	}

	// SUT
	_, err := domain.NewResourceAttributes(urn, values)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("NewResourceAttributes error = %v, want ErrInvalidAttributeValue", err)
	}
}

// TestResourceAttributes_ApplyRejectsAZeroValue verifies a zero value written as a literal is
// refused by Apply with "invalid attribute value" and leaves the aggregate unchanged.
func TestResourceAttributes_ApplyRejectsAZeroValue(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	team := mustAttributeName(t, "team")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		team: mustStringValue(t, "A"),
	})
	changes := mustAttributeChanges(t,
		domain.SetAttribute(team, mustStringValue(t, "B")),
		domain.SetAttribute(mustAttributeName(t, "draft"), domain.AttributeValue{}),
	)

	// SUT
	err := attributes.Apply(changes)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("Apply error = %v, want ErrInvalidAttributeValue", err)
	}
	if got := attributeMap(attributes); len(got) != 1 || got["team"] != "string:A" {
		t.Errorf("attributes = %v, want team A unchanged", got)
	}
}

// TestResourceAttributes_NamesAreSorted verifies Names returns every attribute name in byte order,
// not in map iteration order.
func TestResourceAttributes_NamesAreSorted(t *testing.T) {
	// Setup
	urn := mustURN(t, "acme", "document", "42")
	a := mustAttributeName(t, "a")
	b := mustAttributeName(t, "b")
	upper := mustAttributeName(t, "B")
	attributes := mustResourceAttributes(t, urn, map[domain.AttributeName]domain.AttributeValue{
		b:     mustStringValue(t, "b"),
		upper: mustStringValue(t, "B"),
		a:     mustStringValue(t, "a"),
	})

	// SUT
	names := attributes.Names()

	// Assert
	want := []domain.AttributeName{upper, a, b}
	if len(names) != len(want) {
		t.Fatalf("Names() has %d entries, want %d", len(names), len(want))
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("Names()[%d] = %q, want %q", i, names[i], want[i])
		}
	}
}

// TestResourceAttributes_ErrorsAreNotMixed verifies each failing attribute operation matches its
// own error kind and none of the other sentinels, so callers can map one outcome per failure.
func TestResourceAttributes_ErrorsAreNotMixed(t *testing.T) {
	// Setup
	sentinels := []struct {
		name string
		err  error
	}{
		{"invalid resource URN", domain.ErrInvalidResourceURN},
		{"resource not found", domain.ErrResourceNotFound},
		{"invalid attribute name", domain.ErrInvalidAttributeName},
		{"invalid attribute value", domain.ErrInvalidAttributeValue},
	}
	cases := []struct {
		name string
		run  func() error
		want error
	}{
		{
			name: "build the name 1team",
			run: func() error {
				_, err := domain.NewAttributeName("1team")
				return err
			},
			want: domain.ErrInvalidAttributeName,
		},
		{
			name: "parse the JSON 3.0",
			run: func() error {
				_, err := domain.ParseAttributeValue([]byte("3.0"))
				return err
			},
			want: domain.ErrInvalidAttributeValue,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			run := tc.run

			// SUT
			err := run()

			// Assert
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			for _, other := range sentinels {
				if other.err == tc.want {
					continue
				}
				if errors.Is(err, other.err) {
					t.Errorf("error = %v, must not match %s", err, other.name)
				}
			}
		})
	}
}
