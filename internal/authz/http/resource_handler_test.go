package http_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
	authzhttp "github.com/shodo/gac/internal/authz/http"
)

type fakeGetter struct {
	resource *domain.Resource
	err      error
	gotQuery app.GetResourceQuery
	called   bool
}

func (f *fakeGetter) Execute(_ context.Context, query app.GetResourceQuery) (*domain.Resource, error) {
	f.called = true
	f.gotQuery = query
	if f.err != nil {
		return nil, f.err
	}
	return f.resource, nil
}

type fakeLister struct {
	result   app.ListResourcesResult
	err      error
	gotQuery app.ListResourcesQuery
	called   bool
}

func (f *fakeLister) Execute(_ context.Context, query app.ListResourcesQuery) (app.ListResourcesResult, error) {
	f.called = true
	f.gotQuery = query
	return f.result, f.err
}

type fakeAdder struct {
	resource   *domain.Resource
	err        error
	gotCommand app.AddResourceCommand
	called     bool
}

func (f *fakeAdder) Execute(_ context.Context, command app.AddResourceCommand) (*domain.Resource, error) {
	f.called = true
	f.gotCommand = command
	if f.err != nil {
		return nil, f.err
	}
	return f.resource, nil
}

type fakeDeleter struct {
	err        error
	gotCommand app.DeleteResourceCommand
	called     bool
}

func (f *fakeDeleter) Execute(_ context.Context, command app.DeleteResourceCommand) error {
	f.called = true
	f.gotCommand = command
	return f.err
}

func mustTestURN(t *testing.T, tenant, resourceType, id string) domain.ResourceURN {
	t.Helper()
	urn, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		t.Fatalf("NewResourceURN(%q, %q, %q): %v", tenant, resourceType, id, err)
	}
	return urn
}

func mustTestResource(t *testing.T, tenant, resourceType, id string) *domain.Resource {
	t.Helper()
	resource, err := domain.NewResource(mustTestURN(t, tenant, resourceType, id))
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	return resource
}

func mustTestAppError(t *testing.T, kind app.ErrorKind, message string) *app.Error {
	t.Helper()
	appErr, err := app.NewError(kind, message, nil)
	if err != nil {
		t.Fatalf("NewError: %v", err)
	}
	return appErr
}

func testListResult(t *testing.T, resources []*domain.Resource, page, pageSize int, totalCount int64) app.ListResourcesResult {
	t.Helper()
	result, err := domain.NewResourcePage(resources, totalCount)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	return app.ListResourcesResult{
		Resources:  result.Resources(),
		Page:       page,
		PageSize:   pageSize,
		TotalCount: result.TotalCount(),
	}
}

func newTestMux(getter *fakeGetter, lister *fakeLister, logger *slog.Logger) *http.ServeMux {
	return newTestMuxWithWrites(getter, lister, &fakeAdder{}, &fakeDeleter{}, logger)
}

func newTestMuxWithWrites(getter *fakeGetter, lister *fakeLister, adder *fakeAdder,
	deleter *fakeDeleter, logger *slog.Logger) *http.ServeMux {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	mux := http.NewServeMux()
	authzhttp.NewResourceHandler(getter, lister, adder, deleter, logger).Register(mux)
	return mux
}

func serve(mux *http.ServeMux, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func serveBody(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func assertJSON(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d", rec.Code, status)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got := rec.Body.String(); got != body {
		t.Errorf("body = %s, want %s", got, body)
	}
}

func assertStringPointer(t *testing.T, name string, got, want *string) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	if got != nil && *got != *want {
		t.Errorf("%s = %q, want %q", name, *got, *want)
	}
}

// TestResourceFields verifies a resource is represented with its canonical URN and its three
// parts.
func TestResourceFields(t *testing.T) {
	// Setup
	resource := mustTestResource(t, "acme", "document", "Q3-report")
	getter := &fakeGetter{resource: resource}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/Q3-report")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:Q3-report","tenant":"acme","type":"document","id":"Q3-report"}`)
	if got := getter.gotQuery; got != (app.GetResourceQuery{Tenant: "acme", Type: "document", ID: "Q3-report"}) {
		t.Errorf("getter got query %+v, want acme/document/Q3-report", got)
	}
}

// TestStoredResourceIsReturned verifies getting a stored resource returns that resource.
func TestStoredResourceIsReturned(t *testing.T) {
	// Setup
	second := mustTestResource(t, "acme", "document", "2")
	getter := &fakeGetter{resource: second}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/2")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:2","tenant":"acme","type":"document","id":"2"}`)
	if got := getter.gotQuery; got != (app.GetResourceQuery{Tenant: "acme", Type: "document", ID: "2"}) {
		t.Errorf("getter got query %+v, want acme/document/2", got)
	}
}

// TestPathValuesReachTheGetterDecoded verifies percent-encoded path segments reach the getter
// percent-decoded.
func TestPathValuesReachTheGetterDecoded(t *testing.T) {
	// Setup
	getter := &fakeGetter{resource: mustTestResource(t, "acme", "document", "42")}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	serve(mux, http.MethodGet, "/api/v1/resources/acme/my%3Adoc/42")

	// Assert
	want := app.GetResourceQuery{Tenant: "acme", Type: "my:doc", ID: "42"}
	if getter.gotQuery != want {
		t.Errorf("getter got query %+v, want %+v", getter.gotQuery, want)
	}
}

// TestUnknownResourceIsNotFound verifies a missing resource is answered 404 with the error's
// public message.
func TestUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	getter := &fakeGetter{err: mustTestAppError(t, app.KindNotFound, "resource not found")}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/404")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"resource not found"}`)
}

// TestPageAndPageSizeReachTheLister verifies page and page_size arrive at the lister as nil when
// absent and as a pointer to the first value when present, empty values included.
func TestPageAndPageSizeReachTheLister(t *testing.T) {
	three := "3"
	twentyFive := "25"
	two := "2"
	fifty := "50"
	empty := ""
	cases := []struct {
		name     string
		path     string
		wantPage *string
		wantSize *string
	}{
		{"absent", "/api/v1/resources", nil, nil},
		{"both present", "/api/v1/resources?page=3&page_size=25", &three, &twentyFive},
		{"only page", "/api/v1/resources?page=2", &two, nil},
		{"only page size", "/api/v1/resources?page_size=50", nil, &fifty},
		{"empty values", "/api/v1/resources?page=&page_size=", &empty, &empty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			lister := &fakeLister{result: testListResult(t, nil, 1, 100, 0)}
			mux := newTestMux(&fakeGetter{}, lister, nil)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			assertStringPointer(t, "page", lister.gotQuery.Page, tc.wantPage)
			assertStringPointer(t, "page_size", lister.gotQuery.PageSize, tc.wantSize)
		})
	}
}

// TestInvalidInputErrorIsMappedToBadRequest verifies an invalid-input error from either use case
// answers 400 with the public message and is not logged.
func TestInvalidInputErrorIsMappedToBadRequest(t *testing.T) {
	cases := []struct {
		name    string
		path    string
		message string
	}{
		{"get", "/api/v1/resources/acme/document/42", "invalid resource URN"},
		{"list", "/api/v1/resources", "invalid page"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			getter := &fakeGetter{err: mustTestAppError(t, app.KindInvalidInput, tc.message)}
			lister := &fakeLister{err: mustTestAppError(t, app.KindInvalidInput, tc.message)}
			mux := newTestMux(getter, lister, logger)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			assertJSON(t, rec, http.StatusBadRequest, `{"error":"`+tc.message+`"}`)
			if logs.Len() != 0 {
				t.Errorf("client error was logged: %s", logs.String())
			}
		})
	}
}

// TestNotFoundErrorIsMappedToNotFound verifies a not-found error from either use case answers 404
// with the public message and is not logged.
func TestNotFoundErrorIsMappedToNotFound(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"get", "/api/v1/resources/acme/document/42"},
		{"list", "/api/v1/resources"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			getter := &fakeGetter{err: mustTestAppError(t, app.KindNotFound, "resource not found")}
			lister := &fakeLister{err: mustTestAppError(t, app.KindNotFound, "resource not found")}
			mux := newTestMux(getter, lister, logger)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			assertJSON(t, rec, http.StatusNotFound, `{"error":"resource not found"}`)
			if logs.Len() != 0 {
				t.Errorf("client error was logged: %s", logs.String())
			}
		})
	}
}

// TestEmptyStoreListsNoResources verifies listing an empty store returns an empty JSON array and
// the page values the use case reported.
func TestEmptyStoreListsNoResources(t *testing.T) {
	// Setup
	lister := &fakeLister{result: testListResult(t, nil, 1, 100, 0)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"resources":[],"page":1,"page_size":100,"total_count":0}`)
}

// TestUnknownQueryParametersAreIgnored verifies query parameters other than page and page_size
// do not filter or reject the listing.
func TestUnknownQueryParametersAreIgnored(t *testing.T) {
	// Setup
	first := mustTestResource(t, "acme", "document", "1")
	second := mustTestResource(t, "beta", "document", "1")
	lister := &fakeLister{result: testListResult(t, []*domain.Resource{first, second}, 1, 100, 2)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?tenant=acme")

	// Assert
	assertJSON(t, rec, http.StatusOK,
		`{"resources":[{"urn":"urn:gac:acme:document:1","tenant":"acme","type":"document","id":"1"},`+
			`{"urn":"urn:gac:beta:document:1","tenant":"beta","type":"document","id":"1"}],`+
			`"page":1,"page_size":100,"total_count":2}`)
	assertStringPointer(t, "page", lister.gotQuery.Page, nil)
	assertStringPointer(t, "page_size", lister.gotQuery.PageSize, nil)
}

// TestPageAfterTheLastOneIsEmpty verifies a page past the end is a 200 with no resources and the
// real total count.
func TestPageAfterTheLastOneIsEmpty(t *testing.T) {
	// Setup
	lister := &fakeLister{result: testListResult(t, nil, 3, 2, 3)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?page=3&page_size=2")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"resources":[],"page":3,"page_size":2,"total_count":3}`)
}

// TestResourceIsCreated verifies creating a resource forwards the three body fields to the add
// use case and answers 201 with the representation and the resource's Location.
func TestResourceIsCreated(t *testing.T) {
	// Setup
	resource := mustTestResource(t, "acme", "document", "42")
	adder := &fakeAdder{resource: resource}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, nil)

	// SUT
	rec := serveBody(mux, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"document","id":"42"}`)

	// Assert
	assertJSON(t, rec, http.StatusCreated,
		`{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`)
	if location := rec.Header().Get("Location"); location != "/api/v1/resources/acme/document/42" {
		t.Errorf("Location = %q, want \"/api/v1/resources/acme/document/42\"", location)
	}
	want := app.AddResourceCommand{Tenant: "acme", Type: "document", ID: "42"}
	if adder.gotCommand != want {
		t.Errorf("adder got command %+v, want %+v", adder.gotCommand, want)
	}
}

// TestMissingOrNullPartIsRejectedAtTranslation verifies a missing or null field reaches the add
// use case as an empty string, leaving the URN rule to the use case.
func TestMissingOrNullPartIsRejectedAtTranslation(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"missing id", `{"tenant":"acme","type":"document"}`},
		{"null id", `{"tenant":"acme","type":"document","id":null}`},
		{"missing tenant", `{"type":"document","id":"42"}`},
		{"null tenant", `{"tenant":null,"type":"document","id":"42"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			adder := &fakeAdder{resource: mustTestResource(t, "acme", "document", "42")}
			mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, nil)

			// SUT
			serveBody(mux, http.MethodPost, "/api/v1/resources", tc.body)

			// Assert
			if !adder.called {
				t.Fatal("adder was not called")
			}
			want := app.AddResourceCommand{Tenant: "acme", Type: "document", ID: "42"}
			if strings.Contains(tc.name, "id") {
				want.ID = ""
			}
			if strings.Contains(tc.name, "tenant") {
				want.Tenant = ""
			}
			if adder.gotCommand != want {
				t.Errorf("adder got command %+v, want %+v", adder.gotCommand, want)
			}
		})
	}
}

// TestMalformedBodyIsRejected verifies every malformed create body answers 400 with the JSON error
// body without calling the add use case.
func TestMalformedBodyIsRejected(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"truncated object", "{"},
		{"array", "[]"},
		{"string", `"acme"`},
		{"number field", `{"tenant":"acme","type":"document","id":42}`},
		{"unknown field", `{"tenant":"acme","type":"document","id":"42","owner":"bob"}`},
		{"second object", `{"tenant":"acme","type":"document","id":"42"}{}`},
		{"null", "null"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			adder := &fakeAdder{}
			mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, nil)

			// SUT
			rec := serveBody(mux, http.MethodPost, "/api/v1/resources", tc.body)

			// Assert
			assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid request body"}`)
			if adder.called {
				t.Error("adder was called for a malformed body")
			}
		})
	}
}

// TestOversizedBodyIsRejected verifies a create body above the size limit answers 413 without
// calling the add use case.
func TestOversizedBodyIsRejected(t *testing.T) {
	// Setup
	valid := `{"tenant":"acme","type":"document","id":"42"}`
	body := valid + strings.Repeat(" ", 4097-len(valid))
	adder := &fakeAdder{}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, nil)

	// SUT
	rec := serveBody(mux, http.MethodPost, "/api/v1/resources", body)

	// Assert
	assertJSON(t, rec, http.StatusRequestEntityTooLarge, `{"error":"request body too large"}`)
	if adder.called {
		t.Error("adder was called for an oversized body")
	}
}

// TestBodyAtTheLimitIsAccepted verifies a create body of exactly the size limit is accepted.
func TestBodyAtTheLimitIsAccepted(t *testing.T) {
	// Setup
	valid := `{"tenant":"acme","type":"document","id":"42"}`
	body := valid + strings.Repeat(" ", 4096-len(valid))
	adder := &fakeAdder{resource: mustTestResource(t, "acme", "document", "42")}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, nil)

	// SUT
	rec := serveBody(mux, http.MethodPost, "/api/v1/resources", body)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want 201", rec.Code)
	}
	if !adder.called {
		t.Error("adder was not called")
	}
}

// TestStoredURNIsAConflict verifies an already-exists error from the add use case answers 409
// with its public message and is not logged.
func TestStoredURNIsAConflict(t *testing.T) {
	// Setup
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	adder := &fakeAdder{err: mustTestAppError(t, app.KindAlreadyExists, "resource already exists")}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, &fakeDeleter{}, logger)

	// SUT
	rec := serveBody(mux, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"document","id":"42"}`)

	// Assert
	assertJSON(t, rec, http.StatusConflict, `{"error":"resource already exists"}`)
	if logs.Len() != 0 {
		t.Errorf("client error was logged: %s", logs.String())
	}
}

// TestOtherMethodOnTheListPathIsRejected verifies other methods on the list path answer 405 with
// the list path's Allow header and a JSON error body.
func TestOtherMethodOnTheListPathIsRejected(t *testing.T) {
	cases := []struct {
		name   string
		method string
	}{
		{"put", http.MethodPut},
		{"delete", http.MethodDelete},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources")

			// Assert
			if allow := rec.Header().Get("Allow"); allow != "GET, HEAD, POST" {
				t.Errorf("Allow = %q, want \"GET, HEAD, POST\"", allow)
			}
			assertJSON(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
		})
	}
}

// TestListPathStillAcceptsGetAndHead verifies GET and HEAD on the list path still reach the list
// use case after adding the create route.
func TestListPathStillAcceptsGetAndHead(t *testing.T) {
	cases := []struct {
		name   string
		method string
	}{
		{"get", http.MethodGet},
		{"head", http.MethodHead},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			lister := &fakeLister{result: testListResult(t, nil, 1, 100, 0)}
			mux := newTestMux(&fakeGetter{}, lister, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources")

			// Assert
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			if !lister.called {
				t.Error("lister was not called")
			}
		})
	}
}

// TestResourceIsDeleted verifies deleting a resource forwards decoded path values to the delete
// use case and answers 204 with no body.
func TestResourceIsDeleted(t *testing.T) {
	// Setup
	deleter := &fakeDeleter{}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, &fakeAdder{}, deleter, nil)

	// SUT
	rec := serve(mux, http.MethodDelete, "/api/v1/resources/acme/my%3Adoc/42")

	// Assert
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		t.Errorf("Content-Type = %q, want empty", ct)
	}
	want := app.DeleteResourceCommand{Tenant: "acme", Type: "my:doc", ID: "42"}
	if !deleter.called {
		t.Fatal("deleter was not called")
	}
	if deleter.gotCommand != want {
		t.Errorf("deleter got command %+v, want %+v", deleter.gotCommand, want)
	}
}

// TestDeletingAnUnknownResourceIsNotFound verifies a not-found error from the delete use case
// answers 404 with its public message.
func TestDeletingAnUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	deleter := &fakeDeleter{err: mustTestAppError(t, app.KindNotFound, "resource not found")}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, &fakeAdder{}, deleter, nil)

	// SUT
	rec := serve(mux, http.MethodDelete, "/api/v1/resources/acme/document/404")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"resource not found"}`)
}

// TestForbiddenCharacterInADeletedPartIsRejected verifies an invalid-input error from the delete
// use case answers 400 with its public message.
func TestForbiddenCharacterInADeletedPartIsRejected(t *testing.T) {
	// Setup
	deleter := &fakeDeleter{err: mustTestAppError(t, app.KindInvalidInput, "invalid resource URN")}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, &fakeAdder{}, deleter, nil)

	// SUT
	rec := serve(mux, http.MethodDelete, "/api/v1/resources/acme/my_doc/42")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid resource URN"}`)
}

// TestOtherMethodOnAResourcePathIsRejected verifies other methods on a resource path answer 405
// with the resource path's Allow header and a JSON error body.
func TestOtherMethodOnAResourcePathIsRejected(t *testing.T) {
	cases := []struct {
		name   string
		method string
	}{
		{"put", http.MethodPut},
		{"patch", http.MethodPatch},
		{"post", http.MethodPost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources/acme/document/42")

			// Assert
			if allow := rec.Header().Get("Allow"); allow != "GET, HEAD, DELETE" {
				t.Errorf("Allow = %q, want \"GET, HEAD, DELETE\"", allow)
			}
			assertJSON(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
		})
	}
}

// TestResourcePathStillAcceptsGetAndHead verifies GET and HEAD on a resource path still reach the
// get use case after adding the delete route.
func TestResourcePathStillAcceptsGetAndHead(t *testing.T) {
	cases := []struct {
		name   string
		method string
	}{
		{"get", http.MethodGet},
		{"head", http.MethodHead},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			getter := &fakeGetter{resource: mustTestResource(t, "acme", "document", "42")}
			mux := newTestMux(getter, &fakeLister{}, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources/acme/document/42")

			// Assert
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			if !getter.called {
				t.Error("getter was not called")
			}
		})
	}
}

// TestWritesWithoutCredentialsSucceed verifies creating and deleting a resource answer 201 and
// 204 without an Authorization header.
func TestWritesWithoutCredentialsSucceed(t *testing.T) {
	// Setup
	adder := &fakeAdder{resource: mustTestResource(t, "acme", "document", "42")}
	deleter := &fakeDeleter{}
	mux := newTestMuxWithWrites(&fakeGetter{}, &fakeLister{}, adder, deleter, nil)

	// SUT
	createRec := serveBody(mux, http.MethodPost, "/api/v1/resources",
		`{"tenant":"acme","type":"document","id":"42"}`)
	deleteRec := serve(mux, http.MethodDelete, "/api/v1/resources/acme/document/42")

	// Assert
	if createRec.Code != http.StatusCreated {
		t.Errorf("create status = %d, want 201", createRec.Code)
	}
	if deleteRec.Code != http.StatusNoContent {
		t.Errorf("delete status = %d, want 204", deleteRec.Code)
	}
}

// TestDatabaseFailureIsReportedAsAnInternalError verifies unexpected failures on every route
// answer a JSON 500 without the cause while logging the cause at error level.
func TestDatabaseFailureIsReportedAsAnInternalError(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"get", http.MethodGet, "/api/v1/resources/acme/document/42", ""},
		{"list", http.MethodGet, "/api/v1/resources", ""},
		{"create", http.MethodPost, "/api/v1/resources", `{"tenant":"acme","type":"document","id":"42"}`},
		{"delete", http.MethodDelete, "/api/v1/resources/acme/document/42", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			cause := errors.New("connection refused")
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			mux := newTestMuxWithWrites(&fakeGetter{err: cause}, &fakeLister{err: cause},
				&fakeAdder{err: cause}, &fakeDeleter{err: cause}, logger)

			// SUT
			rec := serveBody(mux, tc.method, tc.path, tc.body)

			// Assert
			assertJSON(t, rec, http.StatusInternalServerError, `{"error":"internal error"}`)
			if bytes.Contains(rec.Body.Bytes(), []byte(cause.Error())) {
				t.Error("response exposes the failure cause")
			}
			if !bytes.Contains(logs.Bytes(), []byte("level=ERROR")) {
				t.Errorf("log has no error entry: %s", logs.String())
			}
			if !bytes.Contains(logs.Bytes(), []byte(cause.Error())) {
				t.Errorf("log does not record the cause: %s", logs.String())
			}
		})
	}
}

// TestRequestWithoutCredentialsSucceeds verifies both resource endpoints answer 200 without an
// Authorization header.
func TestRequestWithoutCredentialsSucceeds(t *testing.T) {
	// Setup
	resource := mustTestResource(t, "acme", "document", "42")
	getter := &fakeGetter{resource: resource}
	lister := &fakeLister{result: testListResult(t, []*domain.Resource{resource}, 1, 100, 1)}
	mux := newTestMux(getter, lister, nil)

	// SUT
	getRec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42")
	listRec := serve(mux, http.MethodGet, "/api/v1/resources")

	// Assert
	if getRec.Code != http.StatusOK {
		t.Errorf("get status = %d, want 200", getRec.Code)
	}
	if listRec.Code != http.StatusOK {
		t.Errorf("list status = %d, want 200", listRec.Code)
	}
}

// TestPathWithAMissingSegmentIsNotFound verifies a resource path with a missing segment gets the
// JSON catch-all 404.
func TestPathWithAMissingSegmentIsNotFound(t *testing.T) {
	// Setup
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"not found"}`)
}

// TestPathWithAnExtraSegmentIsNotFound verifies a resource path with an extra segment gets the
// JSON catch-all 404.
func TestPathWithAnExtraSegmentIsNotFound(t *testing.T) {
	// Setup
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42/extra")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"not found"}`)
}

// TestTrailingSlashOnTheListPathIsNotFound verifies the list path with a trailing slash gets the
// JSON catch-all 404.
func TestTrailingSlashOnTheListPathIsNotFound(t *testing.T) {
	// Setup
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"not found"}`)
}

// TestUnknownAPIPathIsNotFound verifies any method on an unknown path under /api/v1/ gets the
// JSON catch-all 404.
func TestUnknownAPIPathIsNotFound(t *testing.T) {
	cases := []struct {
		name   string
		method string
	}{
		{"get", http.MethodGet},
		{"post", http.MethodPost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/unknown")

			// Assert
			assertJSON(t, rec, http.StatusNotFound, `{"error":"not found"}`)
		})
	}
}

// TestKnownResourcePathStillReachesTheGetHandler verifies the catch-all does not shadow the get
// route.
func TestKnownResourcePathStillReachesTheGetHandler(t *testing.T) {
	// Setup
	resource := mustTestResource(t, "acme", "document", "42")
	getter := &fakeGetter{resource: resource}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`)
	if !getter.called {
		t.Error("get handler did not receive the request")
	}
}
