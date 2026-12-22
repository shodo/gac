# Tasks

Requirements are in `specs/resource-api/spec.md` and `specs/resources/spec.md`; types, queries,
routes and test placement in `design.md` (D1–D8). Tests are black-box (`<package>_test`), named
after the spec scenarios, with the what-and-why comment and `// Setup`, `// SUT`, `// Assert`
sections used by the existing adapter tests.

## 1. Resource page types

- [ ] 1.1 Add `internal/authz/domain/resource_page.go` with `ResourcePageRequest`,
  `NewResourcePageRequest`, `ResourcePage`, `NewResourcePage` and `ErrInvalidPageSize` (design
  D1); verify with unit tests in `resource_page_test.go` for "Page size out of range is rejected"
  (0 and 1001 rejected wrapping `ErrInvalidPageSize`; 1 and 1000 accepted), `After()` reporting
  `false` for the zero URN and the URN otherwise, `NewResourcePage` rejecting a nil entry, and
  `Resources()` returning a copy; `go list -deps ./internal/authz/domain` shows only standard
  library packages; `make check` passes

## 2. Listing in the repository

- [ ] 2.1 Add `List` to `domain.ResourceRepository` and implement it in
  `internal/authz/infra/postgres.ResourceRepository` with the two keyset queries of design D3
  (`LIMIT size + 1`, rows rebuilt with `NewResourceURN`/`NewResource`) and the zero-request guard
  of design D2; verify with a unit test (unused pool, no tag) that `List` with
  `ResourcePageRequest{}` returns an error wrapping `ErrInvalidPageSize`; `make check` passes
- [ ] 2.2 Add `servicetest` adapter tests for "Parts are compared in turn", "A shorter part comes
  before a longer one it starts", "First page", "Page after a resource URN", "Page after a URN
  that is not stored", "Listing an empty store" and "Database failure while listing" (closed pool;
  the error matches none of the three resource sentinels); `make service-test` and `make check`
  pass

## 3. Application service

- [ ] 3.1 Add `internal/authz/app/resource_queries.go` with `ResourceQueries`,
  `NewResourceQueries`, `Get` and `List` (design D4); verify with unit tests using a fake
  `domain.ResourceRepository`: a nil repository is rejected, `Get` and `List` return the fake's
  resource or page, and the fake's `ErrResourceNotFound` and other errors reach the caller
  (`errors.Is`); `go list -deps ./internal/authz/app` shows no `infra`, `net/http` or
  `database/sql` package; `make check` passes

## 4. HTTP handler

- [ ] 4.1 Add `internal/authz/http/resource_handler.go` with `ResourceHandler`,
  `NewResourceHandler`, `Register`, the get route, the resource representation and `writeJSON`
  (design D5, D6); verify with `httptest` unit tests and a fake `resourceQueries` for "Resource
  fields", "Stored resource is returned", "Unknown resource is not found", "Forbidden character in
  a part is rejected", "Encoded separator in a part is rejected", "Part longer than 64 characters
  is rejected" and "POST to a resource endpoint is rejected" (`DELETE` on the get route: `405`,
  `Allow: GET, HEAD`, body `{"error":"method not allowed"}` through the fallback route of design
  D5); `make check` passes
- [ ] 4.2 Add the list route with `limit`, `cursor` and `next_cursor` (design D5: default 100,
  cursor as `base64.RawURLEncoding` of the canonical URN); verify with unit tests for "Empty store
  lists no resources" (body exactly `{"resources":[]}`), "Unknown query parameters are ignored",
  "Default page size", "Requested page size", "Maximum page size is accepted", "Out-of-range or
  malformed limit is rejected" (one subtest per value of the scenario), "Malformed cursor is
  rejected", "POST to a resource endpoint is rejected" (`POST` on the list route), a cursor round
  trip (the `next_cursor` of one response, sent back, reaches the fake as `After()` equal to the
  page's last URN), and no `next_cursor` when the page has no more; `make check` passes
- [ ] 4.3 Map unexpected errors to `500 {"error":"internal error"}` and log them on both routes
  (design D5); verify with unit tests for "Database failure is reported as an internal error"
  (fake returns an error; the body does not contain the error text; a `slog` handler writing to
  a buffer records an error-level entry) and "Request without credentials succeeds" (both routes,
  no `Authorization` header, `200`); `make check` passes
- [ ] 4.4 Add the `/api/v1/` catch-all answering `404 {"error":"not found"}` (design D5); verify
  with unit tests for "Path with a missing segment is not found", "Path with an extra segment is
  not found", "Trailing slash on the list path is not found" and "Unknown API path is not found"
  (`GET` and `POST`), each checking `Content-Type: application/json` and the exact body, and that
  `GET /api/v1/resources/acme/document/42` still reaches the get handler; `make check` passes

## 5. Wiring, service tests and documentation

- [ ] 5.1 Wire repository, `ResourceQueries` and `ResourceHandler` in `cmd/gac` (design D7) and
  update the package comment of `cmd/gac/main.go` if it lists the endpoints; `make check` passes
- [ ] 5.2 Extend `service-tests/harness_test.go` with `execSQL` taking bound arguments,
  `insertResource(t, db, tenant, type, id)` and `do(t, method, path)` returning status, headers
  and body (design D8); existing service tests still pass under `make service-test`
- [ ] 5.3 Add `service-tests/resources_test.go` with service tests for a get-by-URN happy path,
  "Resources are listed in URN order", "Path parts are case-sensitive", "Exact last page has no
  cursor", "Walking every page lists every resource once", "Changes between pages do not repeat or
  skip resources", "Path with a missing segment is not found" (proves the catch-all is wired) and
  "Database failure is reported as an internal error" (database dropped; the
  container's stderr has an error entry); `make service-test` passes
- [ ] 5.4 Add a "Resource endpoints" section to `README.md` next to "Health endpoints": both
  routes, the resource representation, `limit` (default 100, 1–1000), `cursor`/`next_cursor`,
  the error bodies with their status codes, and that the endpoints are open to every caller for
  now; verify that the documented examples match the service tests' expectations

## 6. Final verification

- [ ] 6.1 Run `make check`, `make service-test`, `git fetch && make check-branch-name` and
  `openspec validate add-resource-read-api --strict`; all pass. Check that every scenario in
  `specs/resource-api/spec.md` and `specs/resources/spec.md` has a test named after it, that
  `internal/authz/domain` imports only standard library packages, and that `go.mod` gained no
  dependency

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-read-api` on the branch
  and commit the result, so CI lets the pull request merge.
