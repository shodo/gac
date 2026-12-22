package domain_test

import (
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

func mustPageResource(t *testing.T, tenant, resourceType, id string) *domain.Resource {
	t.Helper()
	urn, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		t.Fatalf("NewResourceURN: %v", err)
	}
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	return resource
}

// TestPageSizeOutOfRangeIsRejected verifies a page size outside the domain bounds is rejected with
// an "invalid page size" error while the limits themselves are accepted.
func TestPageSizeOutOfRangeIsRejected(t *testing.T) {
	cases := []struct {
		name  string
		size  int
		valid bool
	}{
		{"zero", 0, false},
		{"above maximum", 1001, false},
		{"minimum", 1, true},
		{"maximum", 1000, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// SUT
			request, err := domain.NewResourcePageRequest(1, tc.size)

			// Assert
			if tc.valid {
				if err != nil {
					t.Fatalf("NewResourcePageRequest(1, %d): %v", tc.size, err)
				}
				if request.Size() != tc.size {
					t.Errorf("Size() = %d, want %d", request.Size(), tc.size)
				}
				return
			}
			if !errors.Is(err, domain.ErrInvalidPageSize) {
				t.Fatalf("error = %v, want ErrInvalidPageSize", err)
			}
		})
	}
}

// TestPageNumberOutOfRangeIsRejected verifies a page number outside the domain bounds is rejected
// with an "invalid page number" error while the limits themselves are accepted.
func TestPageNumberOutOfRangeIsRejected(t *testing.T) {
	cases := []struct {
		name   string
		number int
		valid  bool
	}{
		{"zero", 0, false},
		{"above maximum", 1000001, false},
		{"minimum", 1, true},
		{"maximum", 1000000, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// SUT
			request, err := domain.NewResourcePageRequest(tc.number, 10)

			// Assert
			if tc.valid {
				if err != nil {
					t.Fatalf("NewResourcePageRequest(%d, 10): %v", tc.number, err)
				}
				if request.Number() != tc.number {
					t.Errorf("Number() = %d, want %d", request.Number(), tc.number)
				}
				return
			}
			if !errors.Is(err, domain.ErrInvalidPageNumber) {
				t.Fatalf("error = %v, want ErrInvalidPageNumber", err)
			}
		})
	}
}

// TestPageNumberIsCheckedBeforePageSize verifies both invalid bounds report the page number error,
// so clients learn the first invalid parameter in order.
func TestPageNumberIsCheckedBeforePageSize(t *testing.T) {
	// SUT
	_, err := domain.NewResourcePageRequest(0, 0)

	// Assert
	if !errors.Is(err, domain.ErrInvalidPageNumber) {
		t.Fatalf("error = %v, want ErrInvalidPageNumber", err)
	}
	if errors.Is(err, domain.ErrInvalidPageSize) {
		t.Errorf("error = %v, must not match ErrInvalidPageSize", err)
	}
}

// TestResourcePageRequestOffset verifies the offset skips every resource before the requested
// page, including at the maximum page number without overflowing.
func TestResourcePageRequestOffset(t *testing.T) {
	cases := []struct {
		name         string
		number, size int
		want         int64
	}{
		{"first page", 1, 100, 0},
		{"later page", 3, 50, 100},
		{"maximum page", 1000000, 1000, 999999000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			request, err := domain.NewResourcePageRequest(tc.number, tc.size)
			if err != nil {
				t.Fatalf("NewResourcePageRequest: %v", err)
			}

			// SUT
			offset := request.Offset()

			// Assert
			if offset != tc.want {
				t.Errorf("Offset() = %d, want %d", offset, tc.want)
			}
		})
	}
}

// TestNewResourcePageRejectsANilEntry verifies a page may not contain a missing resource, so
// callers never have to check entries from a page.
func TestNewResourcePageRejectsANilEntry(t *testing.T) {
	// Setup
	resources := []*domain.Resource{mustPageResource(t, "acme", "document", "1"), nil}

	// SUT
	page, err := domain.NewResourcePage(resources, 2)

	// Assert
	if err == nil {
		t.Fatal("NewResourcePage accepted a nil entry")
	}
	if len(page.Resources()) != 0 || page.TotalCount() != 0 {
		t.Errorf("NewResourcePage returned a page alongside the error: %v resources, total %d", len(page.Resources()), page.TotalCount())
	}
}

// TestNewResourcePageRejectsANegativeTotal verifies a page may not report a negative total count,
// which cannot come from a store.
func TestNewResourcePageRejectsANegativeTotal(t *testing.T) {
	// SUT
	_, err := domain.NewResourcePage(nil, -1)

	// Assert
	if err == nil {
		t.Fatal("NewResourcePage accepted a negative total count")
	}
}

// TestNewResourcePageRejectsMoreResourcesThanTotal verifies a page may not hold more resources than
// the total count says are stored.
func TestNewResourcePageRejectsMoreResourcesThanTotal(t *testing.T) {
	// Setup
	resources := []*domain.Resource{
		mustPageResource(t, "acme", "document", "1"),
		mustPageResource(t, "acme", "document", "2"),
	}

	// SUT
	_, err := domain.NewResourcePage(resources, 1)

	// Assert
	if err == nil {
		t.Fatal("NewResourcePage accepted more resources than the total count")
	}
}

// TestResourcePageResourcesReturnsACopy verifies changing the slice returned by Resources does not
// change the page, so the value stays immutable.
func TestResourcePageResourcesReturnsACopy(t *testing.T) {
	// Setup
	first := mustPageResource(t, "acme", "document", "1")
	page, err := domain.NewResourcePage([]*domain.Resource{first}, 1)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	resources := page.Resources()

	// SUT
	resources[0] = mustPageResource(t, "acme", "document", "2")

	// Assert
	if got := page.Resources()[0]; got != first {
		t.Errorf("page resource = %v, want %v unchanged", got.URN(), first.URN())
	}
}
