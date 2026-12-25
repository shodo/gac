//go:build servicetest

package servicetests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// TestAttributesAreSetAndReadBack verifies a PATCH sets several attributes atomically and answers
// the canonical representation, which GET then returns as well.
func TestAttributesAreSetAndReadBack(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")

	// SUT
	status, header, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes",
		`{"team":"A","level":3,"tags":["x","a"]}`)
	getStatus, getBody := gac.get(t, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	if status != http.StatusOK {
		t.Errorf("PATCH status = %d, want 200", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("PATCH Content-Type = %q, want application/json", ct)
	}
	want := `{"level":3,"tags":["a","x"],"team":"A"}`
	if body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
	if getStatus != http.StatusOK {
		t.Errorf("GET status = %d, want 200", getStatus)
	}
	if getBody != want {
		t.Errorf("GET body = %s, want %s", getBody, want)
	}
}

// TestSeveralAttributesChangeInOneRequest verifies one PATCH sets, updates and removes attributes
// and answers the state after the change.
func TestSeveralAttributesChangeInOneRequest(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	initialStatus, _, initialBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes",
		`{"team":"A","classification":"confidential","draft":true}`)
	if initialStatus != http.StatusOK {
		t.Fatalf("initial PATCH status = %d, want 200 (body %s)", initialStatus, initialBody)
	}

	// SUT
	status, _, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes",
		`{"team":"B","classification":"public","draft":null}`)

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if want := `{"classification":"public","team":"B"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestEmptyPatchChangesNothing verifies an empty patch object leaves the stored attributes
// unchanged and answers them.
func TestEmptyPatchChangesNothing(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	initialStatus, _, initialBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{"team":"A"}`)
	if initialStatus != http.StatusOK {
		t.Fatalf("initial PATCH status = %d, want 200 (body %s)", initialStatus, initialBody)
	}

	// SUT
	status, _, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{}`)

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if want := `{"team":"A"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestAttributeNamesAreCaseSensitiveOverHTTP verifies names differing only in case are distinct
// attributes.
func TestAttributeNamesAreCaseSensitiveOverHTTP(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	initialStatus, _, initialBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{"owner":"alice"}`)
	if initialStatus != http.StatusOK {
		t.Fatalf("initial PATCH status = %d, want 200 (body %s)", initialStatus, initialBody)
	}

	// SUT
	status, _, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{"Owner":"bob"}`)

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if want := `{"Owner":"bob","owner":"alice"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestOneInvalidChangeRejectsTheWholePatch verifies a patch with one invalid value answers 400
// and leaves every stored attribute unchanged.
func TestOneInvalidChangeRejectsTheWholePatch(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	initialStatus, _, initialBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{"team":"A"}`)
	if initialStatus != http.StatusOK {
		t.Fatalf("initial PATCH status = %d, want 200 (body %s)", initialStatus, initialBody)
	}

	// SUT
	status, header, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes",
		`{"team":"B","level":1.5}`)
	getStatus, getBody := gac.get(t, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if want := `{"error":"invalid attribute value"}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
	if getStatus != http.StatusOK {
		t.Errorf("GET status = %d, want 200", getStatus)
	}
	if want := `{"team":"A"}`; getBody != want {
		t.Errorf("GET body = %s, want %s", getBody, want)
	}
}

// TestLargeAttributeValuesAreAccepted verifies a set of 1000 distinct strings is stored and read
// back unchanged in canonical order.
func TestLargeAttributeValuesAreAccepted(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	courses := make([]string, 1000)
	for i := range courses {
		courses[i] = fmt.Sprintf("course%04d", i)
	}
	encodedCourses, err := json.Marshal(courses)
	if err != nil {
		t.Fatalf("marshaling courses: %v", err)
	}
	body := fmt.Sprintf(`{"courses":%s}`, encodedCourses)
	want := body

	// SUT
	status, _, responseBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", body)
	getStatus, getBody := gac.get(t, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	if status != http.StatusOK {
		t.Errorf("PATCH status = %d, want 200", status)
	}
	if wantResponse := `{"courses":` + string(encodedCourses) + `}`; responseBody != wantResponse {
		t.Errorf("PATCH body differs from expected %d-byte set response", len(wantResponse))
	}
	if getStatus != http.StatusOK {
		t.Errorf("GET status = %d, want 200", getStatus)
	}
	if getBody != want {
		t.Errorf("GET body differs from expected %d-byte set body", len(want))
	}
}

// TestChangingTheAttributesOfAnUnknownResourceIsNotFoundOverHTTP verifies a PATCH of a resource
// that is not stored answers 404 with the not-found error.
func TestChangingTheAttributesOfAnUnknownResourceIsNotFoundOverHTTP(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)

	// SUT
	status, header, body := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/404/attributes", `{"team":"A"}`)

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

// TestRecreatedResourceHasNoAttributes verifies deleting a resource and creating it again leaves
// it without the attributes it had before.
func TestRecreatedResourceHasNoAttributes(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	createResource(t, gac, "acme", "document", "42")
	patchStatus, _, patchBody := gac.send(t, http.MethodPatch,
		"/api/v1/resources/acme/document/42/attributes", `{"team":"A"}`)
	if patchStatus != http.StatusOK {
		t.Fatalf("PATCH status = %d, want 200 (body %s)", patchStatus, patchBody)
	}
	deleteStatus, _, deleteBody := gac.do(t, http.MethodDelete,
		"/api/v1/resources/acme/document/42")
	if deleteStatus != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204 (body %s)", deleteStatus, deleteBody)
	}
	createResource(t, gac, "acme", "document", "42")

	// SUT
	status, body := gac.get(t, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if want := `{}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// TestOtherMethodOnAnAttributesPathIsRejected verifies the deployed attributes route rejects
// other methods with the JSON 405 body and the attributes path's Allow header.
func TestOtherMethodOnAnAttributesPathIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	db := newDatabase(t)
	gac := startReadyGac(t, db)
	cases := []struct {
		name   string
		method string
	}{
		{"put", http.MethodPut},
		{"post", http.MethodPost},
		{"delete", http.MethodDelete},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// SUT
			status, header, body := gac.do(t, tc.method,
				"/api/v1/resources/acme/document/42/attributes")

			// Assert
			if status != http.StatusMethodNotAllowed {
				t.Errorf("status = %d, want 405", status)
			}
			if allow := header.Get("Allow"); allow != "GET, HEAD, PATCH" {
				t.Errorf("Allow = %q, want \"GET, HEAD, PATCH\"", allow)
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
