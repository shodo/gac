# Tasks

Requirements are in `specs/resource-api/spec.md` and `specs/resources/spec.md`; types, queries,
routes and test placement in `design.md` (D1–D8). Tests are black-box (`<package>_test`), named
after the spec scenarios, with the what-and-why comment and `// Setup`, `// SUT`, `// Assert`
sections used by the existing adapter tests.

## 1. Resource page types

- [x] 1.1 Add `internal/authz/domain/resource_page.go` with `ResourcePageRequest`,
  `NewResourcePageRequest`, `ResourcePage`, `NewResourcePage`, `ErrInvalidPageNumber` and
  `ErrInvalidPageSize` (design D1); verify with unit tests in `resource_page_test.go` for "Page
  size out of range is rejected" (0 and 1001 rejected wrapping `ErrInvalidPageSize`; 1 and 1000
  accepted), "Page number out of range is rejected" (0 and 1000001 rejected wrapping
  `ErrInvalidPageNumber`; 1 and 1000000 accepted), the number checked before the size, `Offset()`
  (page 1 → 0, page 3 of size 50 → 100, page 1000000 of size 1000 → 999999000), `NewResourcePage`
  rejecting a nil entry, a negative total and more resources than the total, and `Resources()`
  returning a copy; `go list -deps ./internal/authz/domain` shows only standard library packages;
  `make check` passes

## 2. Listing in the repository

- [x] 2.1 Add `List` to `domain.ResourceRepository` and implement it in
  `internal/authz/infra/postgres.ResourceRepository` with the count and page queries of design D3
  in one read-only `REPEATABLE READ` transaction (rows rebuilt with `NewResourceURN`/`NewResource`)
  and the zero-request guard of design D2; verify with a unit test (unused pool, no tag) that
  `List` with `ResourcePageRequest{}` returns an error wrapping `ErrInvalidPageNumber`; `make
  check` passes
- [x] 2.2 Add `servicetest` adapter tests for "Parts are compared in turn", "A shorter part comes
  before a longer one it starts", "First page", "Later page", "Page after the last one", "Listing
  an empty store" and "Database failure while listing" (closed pool; the error matches none of the
  three resource sentinels); `make service-test` and `make check` pass

## 3. Use cases

- [x] 3.1 Add `internal/authz/app/get_resource.go` with `GetResource`, `NewGetResource` and
  `Execute` (design D4); verify with unit tests in `get_resource_test.go` using a fake
  `domain.ResourceRepository`: a nil repository is rejected, `Execute` passes the URN to the
  repository unchanged and returns its resource, and the fake's `ErrResourceNotFound` and other
  errors reach the caller (`errors.Is`); `make check` passes
- [x] 3.2 Add `internal/authz/app/list_resources.go` with `ListResources`, `NewListResources` and
  `Execute` (design D4); verify with unit tests in `list_resources_test.go` using a fake
  `domain.ResourceRepository`: a nil repository is rejected, `Execute` passes the page request to
  the repository unchanged and returns its page, and the fake's errors reach the caller
  (`errors.Is`); `go list -deps ./internal/authz/app` shows no `infra`, `net/http` or
  `database/sql` package; `make check` passes

## 4. HTTP handler

- [x] 4.1 Add `internal/authz/http/resource_handler.go` with `ResourceHandler`,
  `NewResourceHandler`, `Register`, the get route, the resource representation and `writeJSON`
  (design D5, D6); verify with `httptest` unit tests, a fake `resourceGetter` and a fake
  `resourceLister`, for "Resource fields", "Stored resource is returned", "Unknown resource is not
  found", "Forbidden character in a part is rejected", "Encoded separator in a part is rejected",
  "Part longer than 64 characters is rejected" and "POST to a resource endpoint is rejected"
  (`DELETE` on the get route: `405`, `Allow: GET, HEAD`, body `{"error":"method not allowed"}`
  through the fallback route of design D5); `make check` passes
- [x] 4.2 Add the list route with `page`, `page_size` and the `page`, `page_size`, `total_count`
  response fields (design D5: defaults 1 and 100, page checked first); verify with unit tests for
  "Empty store lists no resources" (body exactly
  `{"resources":[],"page":1,"page_size":100,"total_count":0}`), "Unknown query parameters are
  ignored", "Default page and page size", "Page after the last one is empty", "Limits are
  accepted", "Out-of-range or malformed page size is rejected" and "Out-of-range or malformed page
  is rejected" (one subtest per value of each scenario), "Invalid page is reported first", "POST to
  a resource endpoint is rejected" (`POST` on the list route), and that `page` and `page_size`
  from the query reach the fake lister unchanged; `make check` passes
- [x] 4.3 Map unexpected errors to `500 {"error":"internal error"}` and log them on both routes
  (design D5); verify with unit tests for "Database failure is reported as an internal error"
  (each fake returns an error; the body does not contain the error text; a `slog` handler writing to
  a buffer records an error-level entry) and "Request without credentials succeeds" (both routes,
  no `Authorization` header, `200`); `make check` passes
- [x] 4.4 Add the `/api/v1/` catch-all answering `404 {"error":"not found"}` (design D5); verify
  with unit tests for "Path with a missing segment is not found", "Path with an extra segment is
  not found", "Trailing slash on the list path is not found" and "Unknown API path is not found"
  (`GET` and `POST`), each checking `Content-Type: application/json` and the exact body, and that
  `GET /api/v1/resources/acme/document/42` still reaches the get handler; `make check` passes

## 5. Wiring, service tests and documentation

- [x] 5.1 Wire the repository, `GetResource`, `ListResources` and `ResourceHandler` in `cmd/gac`
  (design D7) and update the package comment of `cmd/gac/main.go` if it lists the endpoints; `make check` passes
- [x] 5.2 Extend `service-tests/harness_test.go` with `execSQL` taking bound arguments,
  `insertResource(t, db, tenant, type, id)` and `do(t, method, path)` returning status, headers
  and body (design D8); existing service tests still pass under `make service-test`
- [x] 5.3 Add `service-tests/resources_test.go` with service tests for a get-by-URN happy path,
  "Resources are listed in URN order", "Path parts are case-sensitive", "Walking every page lists
  every resource once", "Path with a missing segment is not found" (proves the catch-all is wired)
  and "Database failure is reported as an internal error" (database dropped; the container's
  stderr has an error entry); `make service-test` passes
- [x] 5.4 Add a "Resource endpoints" section to `README.md` next to "Health endpoints": both
  routes, the resource representation, `page` (default 1, 1–1000000), `page_size` (default 100,
  1–1000) and `total_count`, the error bodies with their status codes, and that the endpoints are open to every caller for
  now; verify that the documented examples match the service tests' expectations

## 6. Final verification

- [x] 6.1 Run `make check`, `make service-test`, `git fetch && make check-branch-name` and
  `openspec validate add-resource-read-api --strict`; all pass. Check that every scenario in
  `specs/resource-api/spec.md` and `specs/resources/spec.md` has a test named after it, that
  `internal/authz/domain` imports only standard library packages, and that `go.mod` gained no
  dependency

## 7. Error handling in the use cases

Design D4 and D5 as revised: the use cases take raw input, validate it and classify every failure;
the handler only translates. External behaviour is unchanged, so the specs and service tests stay
as they are.

- [ ] 7.1 Add `internal/authz/app/errors.go` with `ErrorKind` (`KindInvalidInput`, `KindNotFound`)
  and `Error` (`Kind`, `Message`, `Error`, `Unwrap`) (design D4); verify with unit tests in
  `errors_test.go`: `Error()` with and without a cause, `Unwrap` returning the cause so `errors.Is`
  on a domain sentinel works, and `errors.As` finding an `*Error` through `fmt.Errorf("…: %w")`;
  `make check` passes
- [ ] 7.2 Change `GetResource.Execute` to take `GetResourceQuery`, build the URN and classify and
  wrap errors (design D4); move the invalid-part scenarios ("Forbidden character in a part is
  rejected", "Encoded separator in a part is rejected", "Part longer than 64 characters is
  rejected") and "Unknown resource is not found" into `get_resource_test.go` as listed in design
  D8, including that the repository is not called on invalid input and that an unexpected error is
  not an `*Error` and names the URN; `make check` passes
- [ ] 7.3 Change `ListResources.Execute` to take `ListResourcesQuery` and return
  `ListResourcesResult`, with the defaults, the parsing, the order of the checks and the error
  classification of design D4; move "Default page and page size", "Limits are accepted",
  "Out-of-range or malformed page is rejected", "Out-of-range or malformed page size is rejected"
  and "Invalid page is reported first" into `list_resources_test.go` as listed in design D8;
  `make check` passes
- [ ] 7.4 Make `ResourceHandler` translate only (design D5): build the queries from the request,
  map errors with a single `writeError` (`*app.Error` kind → `400`/`404` with its message, not
  logged; anything else → logged `500`); remove `parsePageRequest`, `errInvalidPage`,
  `errInvalidPageSize`, the default-page constants and every use of `domain` error sentinels from
  the package; rewrite `resource_handler_test.go` as listed in design D8; `go list -deps
  ./internal/authz/http` still shows no `infra` package; `make check` passes
- [ ] 7.5 Run `make check`, `make service-test` (the service tests pass unchanged),
  `git fetch && make check-branch-name` and `openspec validate add-resource-read-api --strict`;
  all pass. Check again that every scenario in both spec files has a test named after it, now
  that some moved from the handler to the use cases

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-read-api` on the branch
  and commit the result, so CI lets the pull request merge.
