//go:build servicetest

package servicetests

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// TestGetResourceByURN verifies a resource inserted into the database is returned by the get
// endpoint, proving the repository, use case and handler are wired.
func TestGetResourceByURN(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	insertResource(t, db, "acme", "document", "42")

	// SUT
	status, header, body := gac.do(t, http.MethodGet, "/api/v1/resources/acme/document/42")

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	want := `{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`
	if body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestResourcesAreListedInURNOrder verifies the list endpoint returns every resource ordered by
// tenant, type and id, compared byte by byte.
func TestResourcesAreListedInURNOrder(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	insertResource(t, db, "beta", "document", "1")
	insertResource(t, db, "acme", "document", "2")
	insertResource(t, db, "acme", "Document", "3")

	// SUT
	status, body := gac.get(t, "/api/v1/resources")

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	want := `{"resources":[` +
		`{"urn":"urn:gac:acme:Document:3","tenant":"acme","type":"Document","id":"3"},` +
		`{"urn":"urn:gac:acme:document:2","tenant":"acme","type":"document","id":"2"},` +
		`{"urn":"urn:gac:beta:document:1","tenant":"beta","type":"document","id":"1"}],` +
		`"page":1,"page_size":100,"total_count":3}`
	if body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestPathPartsAreCaseSensitive verifies a resource path whose type differs in case from the
// stored resource is not found.
func TestPathPartsAreCaseSensitive(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	insertResource(t, db, "acme", "document", "42")

	// SUT
	status, body := gac.get(t, "/api/v1/resources/acme/Document/42")

	// Assert
	if status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", status)
	}
	if want := `{"error":"resource not found"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestWalkingEveryPageListsEveryResourceOnce verifies listing pages of size 2 walks every stored
// resource in order, each with the full total count.
func TestWalkingEveryPageListsEveryResourceOnce(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	for i := 1; i <= 5; i++ {
		insertResource(t, db, "acme", "document", strconv.Itoa(i))
	}
	pages := []struct {
		page string
		body string
	}{
		{"1", `{"resources":[` +
			`{"urn":"urn:gac:acme:document:1","tenant":"acme","type":"document","id":"1"},` +
			`{"urn":"urn:gac:acme:document:2","tenant":"acme","type":"document","id":"2"}],` +
			`"page":1,"page_size":2,"total_count":5}`},
		{"2", `{"resources":[` +
			`{"urn":"urn:gac:acme:document:3","tenant":"acme","type":"document","id":"3"},` +
			`{"urn":"urn:gac:acme:document:4","tenant":"acme","type":"document","id":"4"}],` +
			`"page":2,"page_size":2,"total_count":5}`},
		{"3", `{"resources":[` +
			`{"urn":"urn:gac:acme:document:5","tenant":"acme","type":"document","id":"5"}],` +
			`"page":3,"page_size":2,"total_count":5}`},
	}

	for _, tc := range pages {
		t.Run("page "+tc.page, func(t *testing.T) {
			// SUT
			status, body := gac.get(t, "/api/v1/resources?page_size=2&page="+tc.page)

			// Assert
			if status != http.StatusOK {
				t.Errorf("status = %d, want 200", status)
			}
			if body != tc.body {
				t.Errorf("body = %s, want %s", body, tc.body)
			}
		})
	}
}

// TestPathWithAMissingSegmentIsNotFound verifies the API catch-all is wired in the service, so a
// resource path with a missing segment answers the JSON not-found error.
func TestPathWithAMissingSegmentIsNotFound(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))

	// SUT
	status, body := gac.get(t, "/api/v1/resources/acme/document")

	// Assert
	if status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", status)
	}
	if want := `{"error":"not found"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestPostToAResourceEndpointIsRejected verifies deployed resource endpoints reject other methods
// with the JSON 405 body and Allow header.
func TestPostToAResourceEndpointIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	cases := []struct {
		name   string
		method string
		path   string
	}{
		{"list route", http.MethodPost, "/api/v1/resources"},
		{"get route", http.MethodDelete, "/api/v1/resources/acme/document/42"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// SUT
			status, header, body := gac.do(t, tc.method, tc.path)

			// Assert
			if status != http.StatusMethodNotAllowed {
				t.Errorf("status = %d, want 405", status)
			}
			if allow := header.Get("Allow"); allow != "GET, HEAD" {
				t.Errorf("Allow = %q, want \"GET, HEAD\"", allow)
			}
			if ct := header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			if want := `{"error":"method not allowed"}`; body != want {
				t.Errorf("body = %s, want %s", body, want)
			}
		})
	}
}

// TestDatabaseFailureIsReportedAsAnInternalError verifies both resource endpoints answer the JSON
// internal error when the database is gone and that the container logs an error entry.
func TestDatabaseFailureIsReportedAsAnInternalError(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	dropDatabase(t, db.name)

	for _, path := range []string{"/api/v1/resources/acme/document/42", "/api/v1/resources"} {
		t.Run(path, func(t *testing.T) {
			// SUT
			status, header, body := gac.do(t, http.MethodGet, path)

			// Assert
			if status != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", status)
			}
			if ct := header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			if want := `{"error":"internal error"}`; body != want {
				t.Errorf("body = %s, want %s", body, want)
			}
		})
	}

	// Assert
	_, stderr := gac.logs(t)
	if !strings.Contains(stderr, `"level":"ERROR"`) {
		t.Errorf("stderr has no error entry:\n%s", stderr)
	}
}
