package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func assertInvalidPart(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if !errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("error %q does not wrap ErrInvalidResourceURN", err)
	}
	if want := "invalid resource URN: " + part + ":"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not name %q", err, part)
	}
}

func TestResourceURN_ValidPartsAreAccepted(t *testing.T) {
	urn, err := domain.NewResourceURN("acme", "document", "Q3-report-2026")
	if err != nil {
		t.Fatalf("NewResourceURN: %v", err)
	}
	if urn.Tenant() != "acme" {
		t.Errorf("Tenant() = %q, want acme", urn.Tenant())
	}
	if urn.Type() != "document" {
		t.Errorf("Type() = %q, want document", urn.Type())
	}
	if urn.ID() != "Q3-report-2026" {
		t.Errorf("ID() = %q, want Q3-report-2026", urn.ID())
	}
}

func TestResourceURN_PartsOfMaximumLengthAreAccepted(t *testing.T) {
	long := strings.Repeat("a", 64)
	urn, err := domain.NewResourceURN(long, long, long)
	if err != nil {
		t.Fatalf("NewResourceURN with 64-character parts: %v", err)
	}
	if urn.Tenant() != long || urn.Type() != long || urn.ID() != long {
		t.Error("parts were not kept unchanged")
	}
}

func TestResourceURN_UnknownTenantAndTypeAreAccepted(t *testing.T) {
	_, err := domain.NewResourceURN("t-never-seen", "x-unknown-kind", "1")
	if err != nil {
		t.Fatalf("NewResourceURN with unknown tenant and type: %v", err)
	}
}

func TestResourceURN_EmptyPartIsRejected(t *testing.T) {
	cases := []struct {
		name                 string
		tenant, typeName, id string
		part                 string
	}{
		{"tenant", "", "document", "42", "tenant"},
		{"type", "acme", "", "42", "type"},
		{"id", "acme", "document", "", "id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewResourceURN(tc.tenant, tc.typeName, tc.id)
			assertInvalidPart(t, err, tc.part)
		})
	}
}

func TestResourceURN_PartLongerThan64CharactersIsRejected(t *testing.T) {
	long := strings.Repeat("a", 65)
	cases := []struct {
		name                 string
		tenant, typeName, id string
		part                 string
	}{
		{"tenant", long, "document", "42", "tenant"},
		{"type", "acme", long, "42", "type"},
		{"id", "acme", "document", long, "id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewResourceURN(tc.tenant, tc.typeName, tc.id)
			assertInvalidPart(t, err, tc.part)
		})
	}
}

func TestResourceURN_PartWithAForbiddenCharacterIsRejected(t *testing.T) {
	forbidden := []string{":", "_", ".", "/", " ", "é"}
	for _, c := range forbidden {
		for _, placement := range []struct {
			name                 string
			tenant, typeName, id string
			part                 string
		}{
			{"tenant", "a" + c + "b", "document", "42", "tenant"},
			{"type", "acme", "a" + c + "b", "42", "type"},
			{"id", "acme", "document", "a" + c + "b", "id"},
		} {
			t.Run(placement.name+"/"+c, func(t *testing.T) {
				_, err := domain.NewResourceURN(placement.tenant, placement.typeName, placement.id)
				assertInvalidPart(t, err, placement.part)
			})
		}
	}
}

func TestResourceURN_FirstInvalidPartIsNamed(t *testing.T) {
	_, err := domain.NewResourceURN("", "document", "bad_id")
	assertInvalidPart(t, err, "tenant")
}

func mustURN(t *testing.T, tenant, resourceType, id string) domain.ResourceURN {
	t.Helper()
	urn, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		t.Fatalf("NewResourceURN(%q, %q, %q): %v", tenant, resourceType, id, err)
	}
	return urn
}

func TestResourceURN_SamePartsAreEqual(t *testing.T) {
	a := mustURN(t, "acme", "document", "42")
	b := mustURN(t, "acme", "document", "42")
	if a != b {
		t.Errorf("%v != %v; want equal", a, b)
	}
}

func TestResourceURN_DifferentPartIsNotEqual(t *testing.T) {
	base := mustURN(t, "acme", "document", "42")
	cases := map[string]domain.ResourceURN{
		"tenant": mustURN(t, "other", "document", "42"),
		"type":   mustURN(t, "acme", "folder", "42"),
		"id":     mustURN(t, "acme", "document", "43"),
	}
	for part, other := range cases {
		if base == other {
			t.Errorf("%v == %v; want unequal when %s differs", base, other, part)
		}
	}
}

func TestResourceURN_CaseMatters(t *testing.T) {
	lower := mustURN(t, "acme", "document", "42")
	upper := mustURN(t, "acme", "Document", "42")
	if lower == upper {
		t.Errorf("%v == %v; want unequal", lower, upper)
	}
}

func TestResourceURN_CanonicalTextForm(t *testing.T) {
	urn := mustURN(t, "acme", "document", "Q3-report")
	if got, want := urn.String(), "urn:gac:acme:document:Q3-report"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestResourceURN_ValidTextIsParsed(t *testing.T) {
	urn, err := domain.ParseResourceURN("urn:gac:acme:document:42")
	if err != nil {
		t.Fatalf("ParseResourceURN: %v", err)
	}
	if urn.Tenant() != "acme" || urn.Type() != "document" || urn.ID() != "42" {
		t.Errorf("parsed URN = %q/%q/%q, want acme/document/42", urn.Tenant(), urn.Type(), urn.ID())
	}
}

func TestResourceURN_RoundTrip(t *testing.T) {
	original := mustURN(t, "acme", "document", "Q3-report-2026")
	parsed, err := domain.ParseResourceURN(original.String())
	if err != nil {
		t.Fatalf("ParseResourceURN: %v", err)
	}
	if parsed != original {
		t.Errorf("parsed %v != original %v", parsed, original)
	}
}

func TestResourceURN_WrongPrefixIsRejected(t *testing.T) {
	for _, text := range []string{
		"urn:other:acme:document:42",
		"URN:GAC:acme:document:42",
		"acme:document:42",
	} {
		t.Run(text, func(t *testing.T) {
			_, err := domain.ParseResourceURN(text)
			assertInvalidPart(t, err, "prefix")
		})
	}
}

func TestResourceURN_MissingPartIsRejected(t *testing.T) {
	_, err := domain.ParseResourceURN("urn:gac:acme:document")
	assertInvalidPart(t, err, "id")
}

func TestResourceURN_EmptyPartIsRejectedWhenParsing(t *testing.T) {
	_, err := domain.ParseResourceURN("urn:gac::document:42")
	assertInvalidPart(t, err, "tenant")
}

func TestResourceURN_ExtraSegmentIsRejected(t *testing.T) {
	_, err := domain.ParseResourceURN("urn:gac:acme:document:42:extra")
	assertInvalidPart(t, err, "id")
}

func TestResourceURN_InvalidPartIsRejectedWhenParsing(t *testing.T) {
	_, err := domain.ParseResourceURN("urn:gac:acme:my_doc:42")
	assertInvalidPart(t, err, "type")
}
