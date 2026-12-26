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

type fakeResourceAttributesGetter struct {
	attributes *domain.ResourceAttributes
	err        error
	gotQuery   app.GetResourceAttributesQuery
	called     bool
}

func (f *fakeResourceAttributesGetter) Execute(_ context.Context, query app.GetResourceAttributesQuery) (*domain.ResourceAttributes, error) {
	f.called = true
	f.gotQuery = query
	if f.err != nil {
		return nil, f.err
	}
	return f.attributes, nil
}

type fakeResourceAttributesUpdater struct {
	attributes *domain.ResourceAttributes
	err        error
	gotCommand app.UpdateResourceAttributesCommand
	called     bool
}

func (f *fakeResourceAttributesUpdater) Execute(_ context.Context, command app.UpdateResourceAttributesCommand) (*domain.ResourceAttributes, error) {
	f.called = true
	f.gotCommand = command
	if f.err != nil {
		return nil, f.err
	}
	return f.attributes, nil
}

func mustTestAttributeName(t *testing.T, raw string) domain.AttributeName {
	t.Helper()
	name, err := domain.NewAttributeName(raw)
	if err != nil {
		t.Fatalf("NewAttributeName(%q): %v", raw, err)
	}
	return name
}

func mustTestStringValue(t *testing.T, text string) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewStringValue(text)
	if err != nil {
		t.Fatalf("NewStringValue(%q): %v", text, err)
	}
	return value
}

func mustTestLongValue(t *testing.T, n int64) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewLongValue(n)
	if err != nil {
		t.Fatalf("NewLongValue(%d): %v", n, err)
	}
	return value
}

func mustTestSetValue(t *testing.T, elements ...domain.AttributeValue) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewSetValue(elements...)
	if err != nil {
		t.Fatalf("NewSetValue: %v", err)
	}
	return value
}

func mustTestRecordValue(t *testing.T, fields map[domain.AttributeName]domain.AttributeValue) domain.AttributeValue {
	t.Helper()
	value, err := domain.NewRecordValue(fields)
	if err != nil {
		t.Fatalf("NewRecordValue: %v", err)
	}
	return value
}

func mustTestResourceAttributes(t *testing.T, tenant, resourceType, id string,
	values map[domain.AttributeName]domain.AttributeValue) *domain.ResourceAttributes {
	t.Helper()
	attributes, err := domain.NewResourceAttributes(mustTestURN(t, tenant, resourceType, id), values)
	if err != nil {
		t.Fatalf("NewResourceAttributes: %v", err)
	}
	return attributes
}

func newAttributesTestMux(getter *fakeResourceAttributesGetter, updater *fakeResourceAttributesUpdater,
	logger *slog.Logger) *http.ServeMux {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	mux := http.NewServeMux()
	authzhttp.NewResourceHandler(&fakeGetter{}, &fakeLister{}, &fakeAdder{}, &fakeDeleter{}, logger).Register(mux)
	authzhttp.NewResourceAttributesHandler(getter, updater, logger).Register(mux)
	return mux
}

// TestAttributesFields verifies the attributes of a resource are represented as one JSON member
// per attribute, sorted by name, with canonical values.
func TestAttributesFields(t *testing.T) {
	// Setup
	attributes := mustTestResourceAttributes(t, "acme", "document", "42",
		map[domain.AttributeName]domain.AttributeValue{
			mustTestAttributeName(t, "team"):  mustTestStringValue(t, "B"),
			mustTestAttributeName(t, "level"): mustTestLongValue(t, 3),
			mustTestAttributeName(t, "draft"): domain.NewBooleanValue(false),
			mustTestAttributeName(t, "tags"): mustTestSetValue(t,
				mustTestStringValue(t, "x"), mustTestStringValue(t, "a")),
			mustTestAttributeName(t, "geo"): mustTestRecordValue(t,
				map[domain.AttributeName]domain.AttributeValue{
					mustTestAttributeName(t, "country"): mustTestStringValue(t, "IT"),
				}),
		})
	getter := &fakeResourceAttributesGetter{attributes: attributes}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	assertJSON(t, rec, http.StatusOK,
		`{"draft":false,"geo":{"country":"IT"},"level":3,"tags":["a","x"],"team":"B"}`)
	if !getter.called {
		t.Error("getter was not called")
	}
}

// TestResourceWithoutAttributes verifies getting the attributes of a resource without any answers
// an empty JSON object.
func TestResourceWithoutAttributes(t *testing.T) {
	// Setup
	attributes := mustTestResourceAttributes(t, "acme", "document", "42",
		map[domain.AttributeName]domain.AttributeValue{})
	getter := &fakeResourceAttributesGetter{attributes: attributes}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{}`)
}

// TestPathValuesReachTheAttributeGetterDecoded verifies percent-encoded path segments reach the
// getter percent-decoded.
func TestPathValuesReachTheAttributeGetterDecoded(t *testing.T) {
	// Setup
	getter := &fakeResourceAttributesGetter{
		attributes: mustTestResourceAttributes(t, "acme", "document", "42", nil),
	}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, nil)

	// SUT
	serve(mux, http.MethodGet, "/api/v1/resources/acme/my%3Adoc/42/attributes")

	// Assert
	want := app.GetResourceAttributesQuery{Tenant: "acme", Type: "my:doc", ID: "42"}
	if getter.gotQuery != want {
		t.Errorf("getter got query %+v, want %+v", getter.gotQuery, want)
	}
}

// TestAttributesPathInvalidURNErrorIsMappedToBadRequest verifies an invalid-input error from the
// get use case answers 400 with the public message and is not logged.
func TestAttributesPathInvalidURNErrorIsMappedToBadRequest(t *testing.T) {
	// Setup
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	getter := &fakeResourceAttributesGetter{
		err: mustTestAppError(t, app.KindInvalidInput, "invalid resource URN"),
	}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, logger)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/my_doc/42/attributes")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid resource URN"}`)
	if logs.Len() != 0 {
		t.Errorf("client error was logged: %s", logs.String())
	}
}

// TestAttributesPathNotFoundErrorIsMappedToNotFound verifies a not-found error from the get use
// case answers 404 with the public message and is not logged.
func TestAttributesPathNotFoundErrorIsMappedToNotFound(t *testing.T) {
	// Setup
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	getter := &fakeResourceAttributesGetter{
		err: mustTestAppError(t, app.KindNotFound, "resource not found"),
	}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, logger)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/404/attributes")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"resource not found"}`)
	if logs.Len() != 0 {
		t.Errorf("client error was logged: %s", logs.String())
	}
}

// TestOtherMethodOnAnAttributesPathIsRejected verifies other methods on an attributes path answer
// 405 with the attributes path's Allow header and a JSON error body.
func TestOtherMethodOnAnAttributesPathIsRejected(t *testing.T) {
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
			// Setup
			getter := &fakeResourceAttributesGetter{}
			updater := &fakeResourceAttributesUpdater{}
			mux := newAttributesTestMux(getter, updater, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources/acme/document/42/attributes")

			// Assert
			if allow := rec.Header().Get("Allow"); allow != "GET, HEAD, PATCH" {
				t.Errorf("Allow = %q, want \"GET, HEAD, PATCH\"", allow)
			}
			assertJSON(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
			if getter.called {
				t.Error("getter was called for a rejected method")
			}
			if updater.called {
				t.Error("updater was called for a rejected method")
			}
		})
	}
}

// TestAttributesPathStillAcceptsGetAndHead verifies GET and HEAD on the attributes path reach the
// get use case.
func TestAttributesPathStillAcceptsGetAndHead(t *testing.T) {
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
			getter := &fakeResourceAttributesGetter{
				attributes: mustTestResourceAttributes(t, "acme", "document", "42", nil),
			}
			mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, nil)

			// SUT
			rec := serve(mux, tc.method, "/api/v1/resources/acme/document/42/attributes")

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

// TestAttributesPathWithAnExtraSegmentIsNotFound verifies an attributes path with an extra segment
// reaches the JSON catch-all 404.
func TestAttributesPathWithAnExtraSegmentIsNotFound(t *testing.T) {
	// Setup
	getter := &fakeResourceAttributesGetter{}
	mux := newAttributesTestMux(getter, &fakeResourceAttributesUpdater{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42/attributes/extra")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"not found"}`)
	if getter.called {
		t.Error("getter was called for an extra path segment")
	}
}

// TestAttributesDatabaseFailureIsReportedAsAnInternalError verifies unexpected failures on the
// attributes routes answer a JSON 500 without the cause while logging the cause at error level.
func TestAttributesDatabaseFailureIsReportedAsAnInternalError(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"get", http.MethodGet, "/api/v1/resources/acme/document/42/attributes", ""},
		{"patch", http.MethodPatch, "/api/v1/resources/acme/document/42/attributes",
			`{"team":"A"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			cause := errors.New("connection refused")
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			mux := newAttributesTestMux(&fakeResourceAttributesGetter{err: cause},
				&fakeResourceAttributesUpdater{err: cause}, logger)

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

func nestedRecordJSON(levels int) string {
	value := `"leaf"`
	for range levels {
		value = `{"field":` + value + `}`
	}
	return value
}

type expectedAttributeChange struct {
	name   string
	value  string
	remove bool
}

func assertAttributeChanges(t *testing.T, got []app.AttributeChangeInput, want []expectedAttributeChange) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("changes = %+v, want %d changes", got, len(want))
	}
	for i := range want {
		if got[i].Name != want[i].name {
			t.Errorf("changes[%d].Name = %q, want %q", i, got[i].Name, want[i].name)
		}
		if string(got[i].Value) != want[i].value {
			t.Errorf("changes[%d].Value = %s, want %s", i, got[i].Value, want[i].value)
		}
		if got[i].Remove != want[i].remove {
			t.Errorf("changes[%d].Remove = %v, want %v", i, got[i].Remove, want[i].remove)
		}
	}
}

// TestPatchMembersReachTheUpdaterInBodyOrder verifies a patch body forwards every member to the
// update use case in body order with its raw, non-canonical value bytes, maps null to Remove and
// keeps duplicates.
func TestPatchMembersReachTheUpdaterInBodyOrder(t *testing.T) {
	// Setup
	updater := &fakeResourceAttributesUpdater{
		attributes: mustTestResourceAttributes(t, "acme", "document", "42",
			map[domain.AttributeName]domain.AttributeValue{
				mustTestAttributeName(t, "team"): mustTestStringValue(t, "B"),
			}),
	}
	mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)

	// SUT
	rec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes",
		`{"team":"A","draft":null,"level":3,"team":"B","tags":[ "x", "a" ],"geo":{"a":1,"a":2}}`)

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"team":"B"}`)
	if !updater.called {
		t.Fatal("updater was not called")
	}
	wantCommand := app.UpdateResourceAttributesCommand{
		Tenant: "acme",
		Type:   "document",
		ID:     "42",
	}
	if updater.gotCommand.Tenant != wantCommand.Tenant ||
		updater.gotCommand.Type != wantCommand.Type ||
		updater.gotCommand.ID != wantCommand.ID {
		t.Errorf("updater got command %+v, want URN %+v", updater.gotCommand, wantCommand)
	}
	assertAttributeChanges(t, updater.gotCommand.Changes, []expectedAttributeChange{
		{name: "team", value: `"A"`},
		{name: "draft", value: `null`, remove: true},
		{name: "level", value: `3`},
		{name: "team", value: `"B"`},
		{name: "tags", value: `[ "x", "a" ]`},
		{name: "geo", value: `{"a":1,"a":2}`},
	})
}

// TestPatchContentTypeIsNotChecked verifies PATCH accepts a body whatever its Content-Type
// header, because the spec says the request's Content-Type is not checked.
func TestPatchContentTypeIsNotChecked(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
	}{
		{"merge patch media type", "application/merge-patch+json"},
		{"plain text", "text/plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			updater := &fakeResourceAttributesUpdater{
				attributes: mustTestResourceAttributes(t, "acme", "document", "42",
					map[domain.AttributeName]domain.AttributeValue{
						mustTestAttributeName(t, "team"): mustTestStringValue(t, "A"),
					}),
			}
			mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)
			req := httptest.NewRequest(http.MethodPatch,
				"/api/v1/resources/acme/document/42/attributes", strings.NewReader(`{"team":"A"}`))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()

			// SUT
			mux.ServeHTTP(rec, req)

			// Assert
			assertJSON(t, rec, http.StatusOK, `{"team":"A"}`)
			if !updater.called {
				t.Error("updater was not called")
			}
		})
	}
}

// TestMalformedPatchBodyIsRejected verifies every malformed patch body answers 400 with the JSON
// error body without calling the update use case.
func TestMalformedPatchBodyIsRejected(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"truncated object", "{"},
		{"array", "[]"},
		{"null", "null"},
		{"string", `"team"`},
		{"second object", `{"team":"A"}{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			updater := &fakeResourceAttributesUpdater{}
			mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)

			// SUT
			rec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes", tc.body)

			// Assert
			assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid request body"}`)
			if updater.called {
				t.Error("updater was called for a malformed body")
			}
		})
	}
}

// TestRecordAboveDomainNestingLimitReachesTheUpdaterAsRawText verifies a record nested 100 levels
// deep reaches the update use case as raw text, leaving the domain's 32-level rule to the use case.
func TestRecordAboveDomainNestingLimitReachesTheUpdaterAsRawText(t *testing.T) {
	// Setup
	raw := nestedRecordJSON(100)
	updater := &fakeResourceAttributesUpdater{
		err: mustTestAppError(t, app.KindInvalidInput, "invalid attribute value"),
	}
	mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)
	body := `{"team":` + raw + `}`

	// SUT
	rec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes", body)

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid attribute value"}`)
	if !updater.called {
		t.Fatal("updater was not called")
	}
	assertAttributeChanges(t, updater.gotCommand.Changes, []expectedAttributeChange{
		{name: "team", value: raw},
	})
}

// TestOversizedPatchBodyIsRejected verifies a patch body above the size limit answers 413 without
// calling the update use case, even when its content would otherwise be malformed or its length is
// unknown.
func TestOversizedPatchBodyIsRejected(t *testing.T) {
	cases := []struct {
		name          string
		body          string
		unknownLength bool
	}{
		{"valid body", `{"team":"A"}` + strings.Repeat(" ", 65537-len(`{"team":"A"}`)), false},
		{"malformed array", "[]" + strings.Repeat(" ", 65537-len("[]")), false},
		{"malformed token", "x" + strings.Repeat(" ", 65537-len("x")), false},
		{"unknown length", "[]" + strings.Repeat(" ", 65537-len("[]")), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			updater := &fakeResourceAttributesUpdater{}
			mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)
			req := httptest.NewRequest(http.MethodPatch,
				"/api/v1/resources/acme/document/42/attributes", strings.NewReader(tc.body))
			if tc.unknownLength {
				req.ContentLength = -1
			}
			rec := httptest.NewRecorder()

			// SUT
			mux.ServeHTTP(rec, req)

			// Assert
			assertJSON(t, rec, http.StatusRequestEntityTooLarge, `{"error":"request body too large"}`)
			if updater.called {
				t.Error("updater was called for an oversized body")
			}
		})
	}
}

// TestPatchBodyAtTheLimitIsAccepted verifies a patch body of exactly the size limit is accepted.
func TestPatchBodyAtTheLimitIsAccepted(t *testing.T) {
	// Setup
	valid := `{"team":"A"}`
	body := valid + strings.Repeat(" ", 65536-len(valid))
	updater := &fakeResourceAttributesUpdater{
		attributes: mustTestResourceAttributes(t, "acme", "document", "42",
			map[domain.AttributeName]domain.AttributeValue{
				mustTestAttributeName(t, "team"): mustTestStringValue(t, "A"),
			}),
	}
	mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, nil)

	// SUT
	rec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes", body)

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"team":"A"}`)
	if !updater.called {
		t.Error("updater was not called")
	}
}

// TestAttributeUpdaterErrorsAreMappedToStatus verifies invalid-input and not-found errors from the
// update use case answer 400 and 404 with their public message and are not logged.
func TestAttributeUpdaterErrorsAreMappedToStatus(t *testing.T) {
	cases := []struct {
		name    string
		kind    app.ErrorKind
		message string
		status  int
	}{
		{"invalid input", app.KindInvalidInput, "invalid attribute name", http.StatusBadRequest},
		{"not found", app.KindNotFound, "resource not found", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			updater := &fakeResourceAttributesUpdater{
				err: mustTestAppError(t, tc.kind, tc.message),
			}
			mux := newAttributesTestMux(&fakeResourceAttributesGetter{}, updater, logger)

			// SUT
			rec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes",
				`{"team":"A"}`)

			// Assert
			assertJSON(t, rec, tc.status, `{"error":"`+tc.message+`"}`)
			if logs.Len() != 0 {
				t.Errorf("client error was logged: %s", logs.String())
			}
		})
	}
}

// TestAttributeRequestsWithoutCredentialsSucceed verifies PATCH and GET on the attributes path
// answer 200 without an Authorization header.
func TestAttributeRequestsWithoutCredentialsSucceed(t *testing.T) {
	// Setup
	attributes := mustTestResourceAttributes(t, "acme", "document", "42", nil)
	getter := &fakeResourceAttributesGetter{attributes: attributes}
	updater := &fakeResourceAttributesUpdater{attributes: attributes}
	mux := newAttributesTestMux(getter, updater, nil)

	// SUT
	patchRec := serveBody(mux, http.MethodPatch, "/api/v1/resources/acme/document/42/attributes",
		`{"team":"A"}`)
	getRec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42/attributes")

	// Assert
	if patchRec.Code != http.StatusOK {
		t.Errorf("patch status = %d, want 200", patchRec.Code)
	}
	if getRec.Code != http.StatusOK {
		t.Errorf("get status = %d, want 200", getRec.Code)
	}
}
