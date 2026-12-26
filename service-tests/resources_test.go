//go:build servicetest

package servicetests

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// TestGetResourceByURN verifies a resource created over HTTP is returned by the get endpoint,
// proving the repository, use case and handler are wired.
func TestGetResourceByURN(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")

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
	createResource(t, gac, "beta", "document", "1")
	createResource(t, gac, "acme", "document", "2")
	createResource(t, gac, "acme", "Document", "3")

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
	createResource(t, gac, "acme", "document", "42")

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
		createResource(t, gac, "acme", "document", strconv.Itoa(i))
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

// TestCreatedResourceCanBeReadBack verifies a resource created over HTTP can be fetched at its
// Location and appears in the listing.
func TestCreatedResourceCanBeReadBack(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	body := `{"tenant":"acme","type":"document","id":"42"}`
	status, header, _ := gac.send(t, http.MethodPost, "/api/v1/resources", body)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", status)
	}
	location := header.Get("Location")

	// SUT
	getStatus, getBody := gac.get(t, location)
	listStatus, listBody := gac.get(t, "/api/v1/resources")

	// Assert
	if getStatus != http.StatusOK {
		t.Errorf("GET %s status = %d, want 200", location, getStatus)
	}
	wantResource := `{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`
	if getBody != wantResource {
		t.Errorf("GET %s body = %s, want %s", location, getBody, wantResource)
	}
	if listStatus != http.StatusOK {
		t.Errorf("list status = %d, want 200", listStatus)
	}
	wantList := `{"resources":[` + wantResource + `],"page":1,"page_size":100,"total_count":1}`
	if listBody != wantList {
		t.Errorf("list body = %s, want %s", listBody, wantList)
	}
}

// TestStoredURNIsAConflict verifies creating an already stored URN answers 409 with the conflict
// error and leaves the stored resource listed once.
func TestStoredURNIsAConflict(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	createResource(t, gac, "acme", "document", "42")

	// SUT
	status, header, body := gac.send(t, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"document","id":"42"}`)

	// Assert
	if status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"resource already exists"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
	listStatus, listBody := gac.get(t, "/api/v1/resources")
	if listStatus != http.StatusOK {
		t.Errorf("list status = %d, want 200", listStatus)
	}
	wantList := `{"resources":[` +
		`{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}],` +
		`"page":1,"page_size":100,"total_count":1}`
	if listBody != wantList {
		t.Errorf("list body = %s, want %s", listBody, wantList)
	}
}

// TestPartsDifferingOnlyInCaseCreateDistinctResources verifies resource URN parts are
// case-sensitive, so creating a resource whose type differs only in case adds a second resource.
func TestPartsDifferingOnlyInCaseCreateDistinctResources(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	createResource(t, gac, "acme", "document", "42")

	// SUT
	status, _, body := gac.send(t, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"Document","id":"42"}`)

	// Assert
	if status != http.StatusCreated {
		t.Errorf("status = %d, want 201 (body %s)", status, body)
	}
	for _, path := range []string{
		"/api/v1/resources/acme/document/42",
		"/api/v1/resources/acme/Document/42",
	} {
		if getStatus, getBody := gac.get(t, path); getStatus != http.StatusOK {
			t.Errorf("GET %s = %d %s, want 200", path, getStatus, getBody)
		}
	}
}

// TestCreatedPartLongerThan64CharactersIsRejected verifies a part above the URN part length limit
// answers 400 with the invalid URN error and stores nothing.
func TestCreatedPartLongerThan64CharactersIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	tenant := strings.Repeat("a", 65)
	body := fmt.Sprintf(`{"tenant":%q,"type":"document","id":"42"}`, tenant)

	// SUT
	status, header, responseBody := gac.send(t, http.MethodPost, "/api/v1/resources", body)

	// Assert
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"invalid resource URN"}`; responseBody != want {
		t.Errorf("body = %s, want %s", responseBody, want)
	}
	listStatus, listBody := gac.get(t, "/api/v1/resources")
	if listStatus != http.StatusOK {
		t.Errorf("list status = %d, want 200", listStatus)
	}
	wantList := `{"resources":[],"page":1,"page_size":100,"total_count":0}`
	if listBody != wantList {
		t.Errorf("list body = %s, want %s", listBody, wantList)
	}
}

// TestResourceIsDeleted verifies deleting a resource removes only that resource and answers 204
// with an empty body.
func TestResourceIsDeleted(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	createResource(t, gac, "acme", "document", "1")
	createResource(t, gac, "acme", "document", "2")

	// SUT
	status, _, body := gac.do(t, http.MethodDelete, "/api/v1/resources/acme/document/1")

	// Assert
	if status != http.StatusNoContent {
		t.Errorf("status = %d, want 204", status)
	}
	if body != "" {
		t.Errorf("body = %q, want empty", body)
	}
	if getStatus, getBody := gac.get(t, "/api/v1/resources/acme/document/1"); getStatus != http.StatusNotFound {
		t.Errorf("GET deleted resource = %d %s, want 404", getStatus, getBody)
	}
	if getStatus, getBody := gac.get(t, "/api/v1/resources/acme/document/2"); getStatus != http.StatusOK {
		t.Errorf("GET other resource = %d %s, want 200", getStatus, getBody)
	}
}

// TestDeletedResourceCanBeCreatedAgain verifies creating a resource whose URN was just deleted
// succeeds.
func TestDeletedResourceCanBeCreatedAgain(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	createResource(t, gac, "acme", "document", "42")
	if status, _, body := gac.do(t, http.MethodDelete, "/api/v1/resources/acme/document/42"); status != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204 (body %s)", status, body)
	}

	// SUT
	status, _, body := gac.send(t, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"document","id":"42"}`)

	// Assert
	if status != http.StatusCreated {
		t.Errorf("status = %d, want 201 (body %s)", status, body)
	}
}

// TestDeletingTwiceIsNotFoundTheSecondTime verifies deleting the same resource twice answers 204
// then 404 with the not-found error.
func TestDeletingTwiceIsNotFoundTheSecondTime(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))
	createResource(t, gac, "acme", "document", "42")
	firstStatus, _, firstBody := gac.do(t, http.MethodDelete, "/api/v1/resources/acme/document/42")
	if firstStatus != http.StatusNoContent {
		t.Fatalf("first delete status = %d, want 204 (body %s)", firstStatus, firstBody)
	}

	// SUT
	status, header, body := gac.do(t, http.MethodDelete, "/api/v1/resources/acme/document/42")

	// Assert
	if status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"resource not found"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestOtherMethodOnTheListPathIsRejected verifies the deployed list route rejects other methods
// with the JSON 405 body and the list path's Allow header.
func TestOtherMethodOnTheListPathIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))

	// SUT
	status, header, body := gac.do(t, http.MethodPut, "/api/v1/resources")

	// Assert
	if status != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", status)
	}
	if allow := header.Get("Allow"); allow != "GET, HEAD, POST" {
		t.Errorf("Allow = %q, want \"GET, HEAD, POST\"", allow)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"method not allowed"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestOtherMethodOnAResourcePathIsRejected verifies the deployed resource route rejects other
// methods with the JSON 405 body and the resource path's Allow header.
func TestOtherMethodOnAResourcePathIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	gac := startReadyGac(t, newDatabase(t))

	// SUT
	status, header, body := gac.do(t, http.MethodPut, "/api/v1/resources/acme/document/42")

	// Assert
	if status != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", status)
	}
	if allow := header.Get("Allow"); allow != "GET, HEAD, DELETE" {
		t.Errorf("Allow = %q, want \"GET, HEAD, DELETE\"", allow)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"method not allowed"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestDatabaseFailureIsReportedAsAnInternalError verifies every resource endpoint answers the
// JSON internal error when the database is gone and that the container logs an error entry.
func TestDatabaseFailureIsReportedAsAnInternalError(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	dropDatabase(t, db.name)
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"get", http.MethodGet, "/api/v1/resources/acme/document/42", ""},
		{"list", http.MethodGet, "/api/v1/resources", ""},
		{"create", http.MethodPost, "/api/v1/resources",
			`{"tenant":"acme","type":"document","id":"42"}`},
		{"delete", http.MethodDelete, "/api/v1/resources/acme/document/42", ""},
		{"get attributes", http.MethodGet,
			"/api/v1/resources/acme/document/42/attributes", ""},
		{"patch attributes", http.MethodPatch,
			"/api/v1/resources/acme/document/42/attributes", `{"team":"A"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// SUT
			status, header, body := gac.send(t, tc.method, tc.path, tc.body)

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
