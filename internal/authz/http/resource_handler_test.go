package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
	authzhttp "github.com/shodo/gac/internal/authz/http"
)

type fakeGetter struct {
	resources map[domain.ResourceURN]*domain.Resource
	err       error
	gotURN    domain.ResourceURN
	called    bool
}

func (f *fakeGetter) Execute(_ context.Context, urn domain.ResourceURN) (*domain.Resource, error) {
	f.called = true
	f.gotURN = urn
	if f.err != nil {
		return nil, f.err
	}
	resource, ok := f.resources[urn]
	if !ok {
		return nil, domain.ErrResourceNotFound
	}
	return resource, nil
}

type fakeLister struct {
	page       domain.ResourcePage
	err        error
	gotRequest domain.ResourcePageRequest
	called     bool
}

func (f *fakeLister) Execute(_ context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error) {
	f.called = true
	f.gotRequest = request
	return f.page, f.err
}

type resourceJSON struct {
	URN    string `json:"urn"`
	Tenant string `json:"tenant"`
	Type   string `json:"type"`
	ID     string `json:"id"`
}

type listJSON struct {
	Resources  []resourceJSON `json:"resources"`
	Page       int            `json:"page"`
	PageSize   int            `json:"page_size"`
	TotalCount int64          `json:"total_count"`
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

func mustTestPage(t *testing.T, resources []*domain.Resource, totalCount int64) domain.ResourcePage {
	t.Helper()
	page, err := domain.NewResourcePage(resources, totalCount)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	return page
}

func newTestMux(getter *fakeGetter, lister *fakeLister, logger *slog.Logger) *http.ServeMux {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	mux := http.NewServeMux()
	authzhttp.NewResourceHandler(getter, lister, logger).Register(mux)
	return mux
}

func serve(mux *http.ServeMux, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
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

// TestResourceFields verifies a resource is represented with its canonical URN and its three
// parts.
func TestResourceFields(t *testing.T) {
	// Setup
	resource := mustTestResource(t, "acme", "document", "Q3-report")
	getter := &fakeGetter{resources: map[domain.ResourceURN]*domain.Resource{resource.URN(): resource}}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/Q3-report")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:Q3-report","tenant":"acme","type":"document","id":"Q3-report"}`)
}

// TestStoredResourceIsReturned verifies getting a stored resource returns that resource.
func TestStoredResourceIsReturned(t *testing.T) {
	// Setup
	first := mustTestResource(t, "acme", "document", "1")
	second := mustTestResource(t, "acme", "document", "2")
	getter := &fakeGetter{resources: map[domain.ResourceURN]*domain.Resource{
		first.URN():  first,
		second.URN(): second,
	}}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/2")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:2","tenant":"acme","type":"document","id":"2"}`)
	if getter.gotURN != second.URN() {
		t.Errorf("getter got URN %v, want %v", getter.gotURN, second.URN())
	}
}

// TestUnknownResourceIsNotFound verifies a valid URN with no stored resource answers 404 with the
// resource-not-found body.
func TestUnknownResourceIsNotFound(t *testing.T) {
	// Setup
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/404")

	// Assert
	assertJSON(t, rec, http.StatusNotFound, `{"error":"resource not found"}`)
}

// TestForbiddenCharacterInAPartIsRejected verifies a part with a forbidden character is rejected
// with 400 and a fixed body that does not echo the value.
func TestForbiddenCharacterInAPartIsRejected(t *testing.T) {
	// Setup
	getter := &fakeGetter{}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/my_doc/42")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid resource URN"}`)
	if getter.called {
		t.Error("getter was called for an invalid URN")
	}
}

// TestEncodedSeparatorInAPartIsRejected verifies a percent-decoded separator in a part is rejected
// as an invalid resource URN.
func TestEncodedSeparatorInAPartIsRejected(t *testing.T) {
	// Setup
	getter := &fakeGetter{}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/my%3Adoc/42")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid resource URN"}`)
	if getter.called {
		t.Error("getter was called for an invalid URN")
	}
}

// TestPartLongerThan64CharactersIsRejected verifies a part above the URN part length limit is
// rejected with 400.
func TestPartLongerThan64CharactersIsRejected(t *testing.T) {
	// Setup
	long := strings.Repeat("a", 65)
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/"+long+"/document/42")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid resource URN"}`)
}

// TestEmptyStoreListsNoResources verifies listing an empty store returns an empty JSON array and
// the default page values.
func TestEmptyStoreListsNoResources(t *testing.T) {
	// Setup
	lister := &fakeLister{page: mustTestPage(t, nil, 0)}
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
	lister := &fakeLister{page: mustTestPage(t, []*domain.Resource{first, second}, 2)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?tenant=acme")

	// Assert
	assertJSON(t, rec, http.StatusOK,
		`{"resources":[{"urn":"urn:gac:acme:document:1","tenant":"acme","type":"document","id":"1"},`+
			`{"urn":"urn:gac:beta:document:1","tenant":"beta","type":"document","id":"1"}],`+
			`"page":1,"page_size":100,"total_count":2}`)
}

// TestDefaultPageAndPageSize verifies the listing defaults to page 1 of size 100 and echoes them.
func TestDefaultPageAndPageSize(t *testing.T) {
	// Setup
	resources := make([]*domain.Resource, 0, 100)
	for i := range 100 {
		resources = append(resources, mustTestResource(t, "acme", "document", strconv.Itoa(i+1)))
	}
	lister := &fakeLister{page: mustTestPage(t, resources, 101)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if lister.gotRequest.Number() != 1 || lister.gotRequest.Size() != 100 {
		t.Errorf("lister got page %d of size %d, want page 1 of size 100",
			lister.gotRequest.Number(), lister.gotRequest.Size())
	}
	var body listJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	if body.Page != 1 || body.PageSize != 100 || body.TotalCount != 101 {
		t.Errorf("page/page_size/total_count = %d/%d/%d, want 1/100/101", body.Page, body.PageSize, body.TotalCount)
	}
	if len(body.Resources) != 100 {
		t.Fatalf("resources length = %d, want 100", len(body.Resources))
	}
	if body.Resources[0].URN != "urn:gac:acme:document:1" {
		t.Errorf("first resource = %q, want urn:gac:acme:document:1", body.Resources[0].URN)
	}
	if body.Resources[99].URN != "urn:gac:acme:document:100" {
		t.Errorf("last resource = %q, want urn:gac:acme:document:100", body.Resources[99].URN)
	}
}

// TestPageAfterTheLastOneIsEmpty verifies a page past the end is a 200 with no resources and the
// real total count.
func TestPageAfterTheLastOneIsEmpty(t *testing.T) {
	// Setup
	lister := &fakeLister{page: mustTestPage(t, nil, 3)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?page=3&page_size=2")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"resources":[],"page":3,"page_size":2,"total_count":3}`)
}

// TestLimitsAreAccepted verifies the maximum page size and maximum page number are accepted.
func TestLimitsAreAccepted(t *testing.T) {
	cases := []struct {
		name       string
		path       string
		wantNumber int
		wantSize   int
	}{
		{"maximum page size", "/api/v1/resources?page_size=1000", 1, 1000},
		{"maximum page number", "/api/v1/resources?page=1000000", 1000000, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			lister := &fakeLister{page: mustTestPage(t, nil, 0)}
			mux := newTestMux(&fakeGetter{}, lister, nil)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			if lister.gotRequest.Number() != tc.wantNumber || lister.gotRequest.Size() != tc.wantSize {
				t.Errorf("lister got page %d of size %d, want page %d of size %d",
					lister.gotRequest.Number(), lister.gotRequest.Size(), tc.wantNumber, tc.wantSize)
			}
		})
	}
}

// TestOutOfRangeOrMalformedPageSizeIsRejected verifies invalid page_size values are rejected with
// the page size error and never reach the lister.
func TestOutOfRangeOrMalformedPageSizeIsRejected(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"zero", "/api/v1/resources?page_size=0"},
		{"above maximum", "/api/v1/resources?page_size=1001"},
		{"negative", "/api/v1/resources?page_size=-1"},
		{"not a number", "/api/v1/resources?page_size=abc"},
		{"decimal", "/api/v1/resources?page_size=1.5"},
		{"empty", "/api/v1/resources?page_size="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			lister := &fakeLister{}
			mux := newTestMux(&fakeGetter{}, lister, nil)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid page size"}`)
			if lister.called {
				t.Error("lister was called for an invalid page size")
			}
		})
	}
}

// TestOutOfRangeOrMalformedPageIsRejected verifies invalid page values are rejected with the page
// error and never reach the lister.
func TestOutOfRangeOrMalformedPageIsRejected(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"zero", "/api/v1/resources?page=0"},
		{"above maximum", "/api/v1/resources?page=1000001"},
		{"negative", "/api/v1/resources?page=-1"},
		{"not a number", "/api/v1/resources?page=abc"},
		{"decimal", "/api/v1/resources?page=1.5"},
		{"empty", "/api/v1/resources?page="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			lister := &fakeLister{}
			mux := newTestMux(&fakeGetter{}, lister, nil)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid page"}`)
			if lister.called {
				t.Error("lister was called for an invalid page")
			}
		})
	}
}

// TestInvalidPageIsReportedFirst verifies that when both page and page_size are invalid, the page
// error is reported.
func TestInvalidPageIsReportedFirst(t *testing.T) {
	// Setup
	mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?page=0&page_size=0")

	// Assert
	assertJSON(t, rec, http.StatusBadRequest, `{"error":"invalid page"}`)
}

// TestPageAndPageSizeReachTheLister verifies valid query parameters reach the lister unchanged.
func TestPageAndPageSizeReachTheLister(t *testing.T) {
	// Setup
	lister := &fakeLister{page: mustTestPage(t, nil, 0)}
	mux := newTestMux(&fakeGetter{}, lister, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources?page=3&page_size=25")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if lister.gotRequest.Number() != 3 || lister.gotRequest.Size() != 25 {
		t.Errorf("lister got page %d of size %d, want page 3 of size 25",
			lister.gotRequest.Number(), lister.gotRequest.Size())
	}
}

// TestPostToAResourceEndpointIsRejected verifies methods other than GET and HEAD are answered
// with 405, the Allow header and a JSON error body.
func TestPostToAResourceEndpointIsRejected(t *testing.T) {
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
			// Setup
			mux := newTestMux(&fakeGetter{}, &fakeLister{}, nil)

			// SUT
			rec := serve(mux, tc.method, tc.path)

			// Assert
			if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
				t.Errorf("Allow = %q, want \"GET, HEAD\"", allow)
			}
			assertJSON(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
		})
	}
}

// TestDatabaseFailureIsReportedAsAnInternalError verifies unexpected failures on both routes
// answer a JSON 500 without the cause while logging the cause at error level.
func TestDatabaseFailureIsReportedAsAnInternalError(t *testing.T) {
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
			cause := errors.New("connection refused")
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			mux := newTestMux(&fakeGetter{err: cause}, &fakeLister{err: cause}, logger)

			// SUT
			rec := serve(mux, http.MethodGet, tc.path)

			// Assert
			assertJSON(t, rec, http.StatusInternalServerError, `{"error":"internal error"}`)
			if strings.Contains(rec.Body.String(), cause.Error()) {
				t.Error("response exposes the failure cause")
			}
			if !strings.Contains(logs.String(), "level=ERROR") {
				t.Errorf("log has no error entry: %s", logs.String())
			}
			if !strings.Contains(logs.String(), cause.Error()) {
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
	getter := &fakeGetter{resources: map[domain.ResourceURN]*domain.Resource{resource.URN(): resource}}
	lister := &fakeLister{page: mustTestPage(t, []*domain.Resource{resource}, 1)}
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
	getter := &fakeGetter{resources: map[domain.ResourceURN]*domain.Resource{resource.URN(): resource}}
	mux := newTestMux(getter, &fakeLister{}, nil)

	// SUT
	rec := serve(mux, http.MethodGet, "/api/v1/resources/acme/document/42")

	// Assert
	assertJSON(t, rec, http.StatusOK, `{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`)
	if !getter.called {
		t.Error("get handler did not receive the request")
	}
}
