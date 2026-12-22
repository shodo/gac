# Design

## Context

- `internal/authz/domain` has `ResourceURN`, `Resource`, the `ResourceRepository` port (`Add`,
  `Get`, `Delete`) and the sentinels `ErrInvalidResourceURN`, `ErrResourceNotFound`,
  `ErrResourceAlreadyExists`. `internal/authz/infra/postgres.ResourceRepository` implements the port
  on a `*pgxpool.Pool`; its adapter tests (`*_db_test.go`, `servicetest` tag) run under
  `make service-test`.
- The `resources` table stores `urn_tenant`, `urn_type`, `urn_id` as `varchar(64) COLLATE "C"`
  under the unique constraint `resources_urn_key (urn_tenant, urn_type, urn_id)`, which is a
  B-tree index in byte order.
- `cmd/gac` builds one `http.ServeMux` and registers only the health handler
  (`internal/health/http`, which writes JSON with its own small `write` helper). Nothing uses the
  resource repository yet; there is no `internal/authz/app` or `internal/authz/http`.
- The service-test harness (`service-tests/harness_test.go`) only sends `GET` without headers, and
  `execSQL` takes no query arguments.

Requirements are in `specs/resource-api/spec.md` and `specs/resources/spec.md`.

## Goals / Non-Goals

**Goals:**
- Pages that stay correct and cheap however many resources are stored: each page is one index
  range scan, whatever its position.
- A layering the write endpoints and authorization can extend without moving code: handler →
  application service → repository port.

**Non-Goals:**
- A shared HTTP/JSON package across bounded contexts (see D6).
- Strong consistency across pages: each page is its own query, not a snapshot.
- A total count, backward paging or `prev_cursor`.

## Decisions

### D1. Page types in the domain

New file `internal/authz/domain/resource_page.go`:

```go
const maxResourcePageSize = 1000

var ErrInvalidPageSize = errors.New("invalid page size")

// ResourcePageRequest asks for at most size resources in URN order, after the URN after (the
// zero ResourceURN means from the first resource).
type ResourcePageRequest struct { after ResourceURN; size int }
func NewResourcePageRequest(size int, after ResourceURN) (ResourcePageRequest, error)
func (r ResourcePageRequest) Size() int
func (r ResourcePageRequest) After() (ResourceURN, bool) // false for the first page

// ResourcePage is one page of resources in URN order.
type ResourcePage struct { resources []*Resource; hasMore bool }
func NewResourcePage(resources []*Resource, hasMore bool) (ResourcePage, error) // rejects nil entries
func (p ResourcePage) Resources() []*Resource // a copy
func (p ResourcePage) HasMore() bool
```

- The size range (1–1000) is a rule of listing resources, so it lives in the domain with the other
  invariants; `NewResourcePageRequest` rejects other sizes with an error wrapping
  `ErrInvalidPageSize`. A new sentinel rather than reusing `ErrInvalidResourceURN`, so the handler
  can tell "invalid limit" from "invalid resource URN".
- The zero `ResourceURN` stands for "no starting point": a valid URN is never zero, so it cannot be
  confused with a real one, and the request stays a comparable value object with no pointer.
  Alternative: two constructors (`FirstResourcePage`, `ResourcePageAfter`); rejected as more API
  for the same information.
- `ResourcePage` says whether more resources follow, not how many: a count would cost a second
  query on every page and no requirement needs it.
- `Resources()` returns a copy of the slice so a caller cannot change the page.
- No domain function compares URNs: the order is applied by PostgreSQL (D3), and the domain never
  sorts. The "URN order" scenarios are covered by adapter tests.

### D2. Port extension

`domain.ResourceRepository` gains:

```go
List(ctx context.Context, request ResourcePageRequest) (ResourcePage, error)
```

The interface and its PostgreSQL implementation change in the same commit, because the
compile-time check `var _ domain.ResourceRepository = (*ResourceRepository)(nil)` fails otherwise.
Errors other than a zero-value request are "other failure": wrapped, matching none of the
sentinels (as `Get` does). A zero-value `ResourcePageRequest{}` (size 0, writable outside the
package) is rejected before any query with an error wrapping `ErrInvalidPageSize`.

### D3. Keyset listing in PostgreSQL

Two constant queries in `internal/authz/infra/postgres/resource_repository.go`:

```sql
-- listFirstResourcesSQL
SELECT urn_tenant, urn_type, urn_id FROM resources
ORDER BY urn_tenant, urn_type, urn_id
LIMIT $1

-- listResourcesAfterSQL
SELECT urn_tenant, urn_type, urn_id FROM resources
WHERE (urn_tenant, urn_type, urn_id) > ($1, $2, $3)
ORDER BY urn_tenant, urn_type, urn_id
LIMIT $4
```

- `LIMIT` is `size + 1`: the extra row, when present, is dropped and sets `hasMore`. This avoids a
  separate count or existence query.
- Keyset (seek) pagination rather than `OFFSET`: each page is a range scan of
  `resources_urn_key` starting at the cursor, so page 1000 costs what page 1 costs; and a resource
  added or deleted before the cursor does not shift the next page, which gives the "changes between
  pages" scenario. The starting URN need not be stored (it may have been deleted since).
- The row comparison uses the columns' `COLLATE "C"` (a column's collation wins over a parameter's
  default), so the order is byte order, which is the "URN order" of the spec: tenant, then type,
  then id. Comparing whole canonical URN strings would give a different order (`:` sorts after `-`
  and digits), so the parts are compared separately.
- Two queries rather than one with a nullable starting point (`$1 IS NULL OR (…) > (…)`): an `OR`
  can keep the planner from using the index range, and the two texts stay simple constants.
- Each row is rebuilt with `NewResourceURN` and `NewResource`; a row that fails is an "other
  failure" that does not wrap `ErrInvalidResourceURN`, as in `Get`.

### D4. Application service

New package `internal/authz/app`, file `resource_queries.go`:

```go
type ResourceQueries struct { repository domain.ResourceRepository }
func NewResourceQueries(repository domain.ResourceRepository) (*ResourceQueries, error) // rejects nil
func (q *ResourceQueries) Get(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error)
func (q *ResourceQueries) List(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error)
```

- Today it only delegates; it exists because `AGENTS.md` has handlers call use cases, and it is
  where authorization of callers will go when the endpoints stop being open. Errors pass through
  unchanged (wrapped or not, `errors.Is` still works).
- It depends on the domain port: `AGENTS.md` puts repository interfaces in `domain`.
- Name: "queries" because it only reads; the write use cases will be a separate type.

### D5. HTTP handler

New package `internal/authz/http`, file `resource_handler.go`:

```go
// resourceQueries is what the handler needs from the application.
type resourceQueries interface {
    Get(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error)
    List(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error)
}
type ResourceHandler struct { queries resourceQueries; logger *slog.Logger }
func NewResourceHandler(queries resourceQueries, logger *slog.Logger) *ResourceHandler
func (h *ResourceHandler) Register(mux *http.ServeMux)
```

- Routes: `GET /api/v1/resources` and `GET /api/v1/resources/{tenant}/{type}/{id}`. As with the
  health endpoints, a `GET` pattern also matches `HEAD`. `r.PathValue` returns each segment
  percent-decoded, so `my%3Adoc` arrives as `my:doc` and is rejected by `NewResourceURN`. `/api/v1`
  versions the public API from its first endpoint.
- JSON `405` and `404` through fallback routes. `ServeMux` answers a wrong method or an unmatched
  path itself, with a plain-text body. To keep every API answer JSON, `Register` adds three
  patterns without a method, each served by the handler:
  - `/api/v1/resources` and `/api/v1/resources/{tenant}/{type}/{id}` → `methodNotAllowed`: sets
    `Allow: GET, HEAD` and answers `405 {"error":"method not allowed"}`. `ServeMux` prefers a
    pattern with a method over the same pattern without one, so `GET` and `HEAD` still reach the
    real handlers and only other methods fall back.
  - `/api/v1/` → `notFound`: answers `404 {"error":"not found"}`. A pattern ending in `/` matches
    every path below it and loses to any more specific pattern, so it receives only paths no
    endpoint matches: a missing or extra segment, `/api/v1/resources/`, or an unknown path, with
    any method. The text differs from `"resource not found"` so clients can tell a malformed path
    from a valid URN that is not stored.
  - The `Allow` value is the constant `allowedMethods = "GET, HEAD"`, set by the handler, since
    `ServeMux` no longer computes it for these paths.
  - Alternative considered: wrapping the mux with a middleware that rewrites `ServeMux`'s own
    `404`/`405` responses; rejected because it must buffer or intercept the response writer to
    replace a body already chosen, which is more code and harder to test than three patterns.
  - `/api/v1/` belongs to the whole API, not only to resources; `ServeMux` panics if two handlers
    register it. While resources are the only API, `ResourceHandler.Register` owns it; when a
    second bounded context exposes `/api/v1` endpoints, the catch-all moves to `cmd/gac` or
    `internal/platform`.
  - Requests outside `/api/v1/` (for example `/unknown`) keep `ServeMux`'s plain-text `404`, as do
    `ServeMux`'s `301` redirects for unclean paths (`//`, `..`).
- Get: build the URN with `domain.NewResourceURN(tenant, type, id)`; failure → `400
  {"error":"invalid resource URN"}` (the domain error names the part but echoes no value; the body
  stays a fixed text so clients match on it). Then `queries.Get`: `ErrResourceNotFound` → `404
  {"error":"resource not found"}`; any other error → `500 {"error":"internal error"}`, logged
  with `ErrorContext` and the error.
- List:
  - `limit`: absent → `defaultPageSize = 100`; present → `strconv.Atoi`, and a parse error or an
    `ErrInvalidPageSize` from `NewResourcePageRequest` → `400 {"error":"invalid limit"}`. The
    maximum stays in the domain, so the handler does not repeat it.
  - `cursor`: absent → zero URN; present → `decodeCursor`, failure → `400
    {"error":"invalid cursor"}`. Other query parameters are ignored.
  - Success → `200 {"resources":[…],"next_cursor":"…"}`; `next_cursor` (JSON tag with
    `omitempty`) is set only when `page.HasMore()`, to the cursor of the page's last resource.
    `resources` is a non-nil slice so an empty page encodes as `[]`, not `null`.
  - Any `queries.List` error → `500`, logged.
- Cursor format: `base64.RawURLEncoding` of the canonical URN text (`urn:gac:t:ty:id`); decoding
  base64-decodes then `domain.ParseResourceURN`s, so any value gac did not produce (bad base64,
  empty, or not a URN) is rejected. Opaque to clients and URL-safe without escaping. Not signed or
  encrypted: it only reveals a URN the client has already received. Alternative: the raw URN as
  the cursor; rejected because it invites clients to build cursors, which would freeze the format.
- Representation: `resourceBody{URN, Tenant, Type, ID string}` with JSON tags `urn`, `tenant`,
  `type`, `id`, filled from `URN().String()`, `Tenant()`, `Type()`, `ID()`.
- No authentication middleware: the endpoints are open (spec "open to every caller"). Credentials
  sent by a client are not read.

### D6. JSON writing

The handler has its own `writeJSON(w, status, body)` (marshal first, then set
`Content-Type: application/json`, the status and the body; a marshalling failure answers a plain
`500` and is logged), like the health handler's `write`. Ten lines duplicated across two bounded
contexts are cheaper than a shared package whose shape is not known yet; a third HTTP package is
the moment to move it to `internal/platform`.

### D7. Wiring

`cmd/gac/serve` builds, after the readiness check and before listening:
`authzpostgres.NewResourceRepository(pool)` → `authzapp.NewResourceQueries(repo)` →
`authzhttp.NewResourceHandler(queries, logger).Register(mux)`. Package aliases avoid the clash with
`internal/platform/postgres` and `internal/health/http`. A constructor error stops startup like
the other ones.

### D8. Tests

Each scenario at the lowest level that can verify it, named after it:

- **Domain unit tests** (`resource_page_test.go`): "Page size out of range is rejected" (0, 1001;
  1 and 1000 accepted), the zero-URN-means-first behaviour, `NewResourcePage` rejecting a nil
  entry, and `Resources()` returning a copy.
- **Adapter tests** (`resource_repository_db_test.go`): "Parts are compared in turn", "A shorter
  part comes before a longer one it starts", "First page", "Page after a resource URN", "Page after
  a URN that is not stored", "Listing an empty store", "Database failure while listing" (closed
  pool). The zero-request guard is a unit test in `resource_repository_test.go` with the unused
  pool.
- **Application unit tests** (`internal/authz/app`): nil repository rejected; `Get` and `List`
  return what a fake repository returns, errors included (`errors.Is` on the sentinels).
- **HTTP unit tests** (`internal/authz/http`, `httptest` and a fake `resourceQueries`):
  "Resource fields", "Stored resource is returned", "Unknown resource is not found", the three
  invalid-part scenarios, "Empty store lists no resources", "Unknown query parameters are
  ignored", "Default page size" (fake asserts size 100 and returns `hasMore`), "Requested page
  size", "Maximum page size is accepted", "Out-of-range or malformed limit is rejected",
  "Malformed cursor is rejected", "Request without credentials succeeds", "POST to a resource
  endpoint is rejected", the four "… is not found" scenarios of "Unknown API paths answer a JSON
  error", "Database failure is reported as an internal error" (fake returns an
  error; the test reads a `slog` handler writing to a buffer). Plus a cursor round trip: the
  `next_cursor` of one response, sent back, reaches the fake as `After()` equal to the last URN.
- **Service tests** (`service-tests/resources_test.go`), for what needs the real stack:
  "Resources are listed in URN order", "Path parts are case-sensitive", "Exact last page has no
  cursor", "Walking every page lists every resource once", "Changes between pages do not repeat or
  skip resources", "Path with a missing segment is not found" (the catch-all is wired), and "Database failure is reported as an internal error" (database dropped, as
  in the health tests; the container log holds an error line), plus one get-by-URN happy path to
  prove the wiring.
  - No endpoint creates or deletes resources, so these tests write rows with SQL in the test's
    database after gac has migrated it (`AGENTS.md`: read or write the database directly only when
    no business endpoint exists). The harness gains `execSQL(t, db, sql, args...)` with bound
    arguments, a helper `insertResource(t, db, tenant, type, id)`, and a `do(t, method, path)`
    returning status, headers and body for `405`/`Allow` checks.

## Risks / Trade-offs

- [Open endpoints let anyone enumerate every resource] → Accepted for now, as requested; the
  application service (D4) is the single place to add authorization. URNs hold no secrets beyond
  their names.
- [A large `limit` × many concurrent callers] → Capped at 1000 rows per page; each page is one
  index range scan.
- [Cursor is not tamper-proof] → A forged cursor can only name another starting URN, which gives a
  valid page of data the caller could list anyway.
- [The `/api/v1/` catch-all can be registered only once] → Owned by `ResourceHandler` for now; moved
  out when a second bounded context exposes API endpoints (D5). A double registration panics at
  startup, so the service tests catch it.
- [The `405` fallback sets `Allow` by hand, so a new method on a route must be added in two places]
  → One constant, `allowedMethods`, and the unit tests check the header on both routes.
- [Duplicate `writeJSON`] → D6; moved to `internal/platform` when a third HTTP package appears.

## Migration Plan

No schema change and no configuration change. The new routes appear on the next deployment;
rolling back removes them. No client depends on them yet.
