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
- Pages a numbered data table can use directly: a page number, a page size and the total count,
  so the client can show "page 3 of 12" and jump to any page.
- A layering the write endpoints and authorization can extend without moving code: handler →
  use case → repository port.

**Non-Goals:**
- A shared HTTP/JSON package across bounded contexts (see D6).
- Stable pages across requests: each request reads the store as it is then (see Risks).
- Sorting by anything but the URN, or a `total_pages` field (the client derives it from
  `total_count` and `page_size`).

## Decisions

### D1. Page types in the domain

New file `internal/authz/domain/resource_page.go`:

```go
const (
    firstPageNumber     = 1
    maxPageNumber       = 1_000_000
    minResourcePageSize = 1
    maxResourcePageSize = 1000
)

var (
    ErrInvalidPageNumber = errors.New("invalid page number")
    ErrInvalidPageSize   = errors.New("invalid page size")
)

// ResourcePageRequest asks for page number of at most size resources in URN order.
type ResourcePageRequest struct { number, size int }
func NewResourcePageRequest(number, size int) (ResourcePageRequest, error)
func (r ResourcePageRequest) Number() int
func (r ResourcePageRequest) Size() int
func (r ResourcePageRequest) Offset() int64 // (number-1) × size, the resources before the page

// ResourcePage is one page of resources in URN order, with the number of resources stored.
type ResourcePage struct { resources []*Resource; totalCount int64 }
func NewResourcePage(resources []*Resource, totalCount int64) (ResourcePage, error)
func (p ResourcePage) Resources() []*Resource // a copy
func (p ResourcePage) TotalCount() int64
```

- The page number and size ranges are rules of listing resources, so they live in the domain;
  `NewResourcePageRequest` checks the number first, then the size, and wraps
  `ErrInvalidPageNumber` or `ErrInvalidPageSize`. New sentinels rather than reusing
  `ErrInvalidResourceURN`, so the handler can tell the three `400`s apart.
- `maxPageNumber` bounds the offset to below 10⁹ rows (`1 000 000 × 1000`), so `Offset()` can never
  overflow and PostgreSQL is never asked to skip an absurd number of rows. No table near that size
  is expected; the bound can be raised later without breaking clients.
- `Offset()` is computed in the domain so the adapter does no arithmetic on request values.
- `NewResourcePage` rejects a nil entry, a negative total, and more resources than the total.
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
sentinels (as `Get` does). A zero-value `ResourcePageRequest{}` (number and size 0, writable
outside the package) is rejected before any query with an error wrapping `ErrInvalidPageNumber`.

### D3. Offset listing and count in PostgreSQL

Two constant queries in `internal/authz/infra/postgres/resource_repository.go`, run in one
read-only `REPEATABLE READ` transaction (`pool.BeginTx` with `pgx.TxOptions{IsoLevel:
pgx.RepeatableRead, AccessMode: pgx.ReadOnly}`):

```sql
-- countResourcesSQL
SELECT count(*) FROM resources

-- listResourcesSQL
SELECT urn_tenant, urn_type, urn_id FROM resources
ORDER BY urn_tenant, urn_type, urn_id
LIMIT $1 OFFSET $2
```

- `LIMIT` is the page size and `OFFSET` the request's `Offset()`. A page past the end returns no
  rows, with the real total.
- One `REPEATABLE READ` transaction gives both queries the same snapshot, so the total always
  matches the page ("counted at the same moment as the page"): without it, a resource added between
  the two queries could make `total_count` disagree with the rows. Read-only, so it takes no locks
  that block writers. Alternative: `count(*) OVER ()` in the page query; rejected because a page
  past the end returns no row to carry the count.
- `ORDER BY` on the three URN columns follows the unique index `resources_urn_key`, so PostgreSQL
  reads the index in order and stops after `offset + limit` entries. The columns' `COLLATE "C"`
  makes the order byte order, the "URN order" of the spec: tenant, then type, then id. Ordering
  by the whole canonical URN string would differ (`:` sorts after `-` and digits).
- Alternative considered: keyset (cursor) pagination, which keeps every page equally cheap and
  stable under concurrent changes; rejected because the API is meant for a numbered data table,
  which needs to jump to any page and show a total. See Risks.
- Each row is rebuilt with `NewResourceURN` and `NewResource`; a row that fails is an "other
  failure" that does not wrap `ErrInvalidResourceURN`, as in `Get`.

### D4. Use cases

New package `internal/authz/app`, one type per use case, like `internal/health/app.Readiness`:

```go
// get_resource.go
// GetResource returns the stored resource with a given resource URN.
type GetResource struct { repository domain.ResourceRepository }
func NewGetResource(repository domain.ResourceRepository) (*GetResource, error) // rejects nil
func (uc *GetResource) Execute(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error)

// list_resources.go
// ListResources returns one page of stored resources in URN order, with the total count.
type ListResources struct { repository domain.ResourceRepository }
func NewListResources(repository domain.ResourceRepository) (*ListResources, error) // rejects nil
func (uc *ListResources) Execute(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error)
```

- One type per use case rather than one application service grouping the reads
  (`ResourceQueries` with `Get` and `List`): each use case gets its own rules as gac grows (who may
  read one resource and who may list them will differ once authorization exists), its own
  dependencies and its own tests, and the handler depends on one small interface per route. The
  write use cases (`AddResource`, `DeleteResource`) will follow the same shape.
- Names are a verb and an object, in the spec's language ("getting a resource", "listing
  resources"). Every use case exposes a single `Execute` method, so all use cases read the same way
  and the type name says what it does; a specific verb (`getResource.Get`) would repeat the type
  name.
- Inputs are the domain's value objects (`ResourceURN`, `ResourcePageRequest`), already valid. No
  input or output DTOs until a use case needs more than one value or a shape the domain does not
  have.
- Today both only delegate to the repository; they exist because `AGENTS.md` has handlers call
  use cases, and they are where authorization of callers will go when the endpoints stop being
  open. Errors pass through unchanged (wrapped or not, `errors.Is` still works).
- Both depend on the domain port `domain.ResourceRepository`: `AGENTS.md` puts repository
  interfaces in `domain`.

### D5. HTTP handler

New package `internal/authz/http`, file `resource_handler.go`:

```go
// resourceGetter is the get-resource use case the handler calls.
type resourceGetter interface {
    Execute(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error)
}
// resourceLister is the list-resources use case the handler calls.
type resourceLister interface {
    Execute(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error)
}
type ResourceHandler struct { getter resourceGetter; lister resourceLister; logger *slog.Logger }
func NewResourceHandler(getter resourceGetter, lister resourceLister, logger *slog.Logger) *ResourceHandler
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
  stays a fixed text so clients match on it). Then `getter.Execute`: `ErrResourceNotFound` → `404
  {"error":"resource not found"}`; any other error → `500 {"error":"internal error"}`, logged
  with `ErrorContext` and the error.
- List:
  - `page`: absent → 1; `page_size`: absent → `defaultPageSize = 100`. A present value is parsed
    with `strconv.Atoi`. `page` is parsed and checked first: a parse error, or an
    `ErrInvalidPageNumber` from `NewResourcePageRequest`, → `400 {"error":"invalid page"}`; then
    for `page_size`, a parse error or `ErrInvalidPageSize` → `400 {"error":"invalid page size"}`.
    The ranges stay in the domain, so the handler does not repeat them. Other query parameters are
    ignored. The parameter is `page_size`, in snake_case like the JSON fields.
  - Success → `200 {"resources":[…],"page":n,"page_size":s,"total_count":t}`, echoing the page and
    size used (defaults included) so a data table needs no client-side bookkeeping. `resources` is
    a non-nil slice so an empty page encodes as `[]`, not `null`. A page past the end is a `200`
    with no resources, not a `404`: the page exists as a position, it is just empty, and the client
    learns the total it needs to correct its pager.
  - Any `lister.Execute` error → `500`, logged.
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
`authzpostgres.NewResourceRepository(pool)` → `authzapp.NewGetResource(repo)` and
`authzapp.NewListResources(repo)` → `authzhttp.NewResourceHandler(getResource, listResources,
logger).Register(mux)`. Package aliases avoid the clash with
`internal/platform/postgres` and `internal/health/http`. A constructor error stops startup like
the other ones.

### D8. Tests

Each scenario at the lowest level that can verify it, named after it:

- **Domain unit tests** (`resource_page_test.go`): "Page size out of range is rejected" (0, 1001;
  1 and 1000 accepted), "Page number out of range is rejected" (0, 1000001; 1 and 1000000
  accepted), the number checked before the size, `Offset()` (page 1 → 0, page 3 of size 50 →
  100, page 1000000 of size 1000 without overflow), `NewResourcePage` rejecting a nil entry, a
  negative total and more resources than the total, and `Resources()` returning a copy.
- **Adapter tests** (`resource_repository_db_test.go`): "Parts are compared in turn", "A shorter
  part comes before a longer one it starts", "First page", "Later page", "Page after the last
  one", "Listing an empty store", "Database failure while listing" (closed pool). The zero-request
  guard is a unit test in `resource_repository_test.go` with the unused pool.
- **Use case unit tests** (`internal/authz/app`), one file per use case: nil repository rejected;
  `Execute` returns what a fake repository returns, errors included (`errors.Is` on the
  sentinels), and passes the URN or page request to the repository unchanged.
- **HTTP unit tests** (`internal/authz/http`, `httptest`, a fake `resourceGetter` and a fake
  `resourceLister`):
  "Resource fields", "Stored resource is returned", "Unknown resource is not found", the three
  invalid-part scenarios, "Empty store lists no resources", "Unknown query parameters are
  ignored", "Default page and page size" (the fake lister asserts number 1 and size 100), "Page after the last
  one is empty", "Limits are accepted", "Out-of-range or malformed page size is rejected",
  "Out-of-range or malformed page is rejected", "Invalid page is reported first", "Request without
  credentials succeeds", "POST to a resource endpoint is rejected", the four "… is not found"
  scenarios of "Unknown API paths answer a JSON error", "Database failure is reported as an
  internal error" (each fake returns an error; the test reads a `slog` handler writing to a buffer).
  Plus: `page` and `page_size` from the query reach the fake lister unchanged.
- **Service tests** (`service-tests/resources_test.go`), for what needs the real stack:
  "Resources are listed in URN order", "Path parts are case-sensitive", "Walking every page lists
  every resource once", "Path with a missing segment is not found" (the catch-all is wired), and
  "Database failure is reported as an internal error" (database dropped, as in the health tests;
  the container log holds an error line), plus one get-by-URN happy path to prove the wiring.
  - No endpoint creates or deletes resources, so these tests write rows with SQL in the test's
    database after gac has migrated it (`AGENTS.md`: read or write the database directly only when
    no business endpoint exists). The harness gains `execSQL(t, db, sql, args...)` with bound
    arguments, a helper `insertResource(t, db, tenant, type, id)`, and a `do(t, method, path)`
    returning status, headers and body for `405`/`Allow` checks.

## Risks / Trade-offs

- [Open endpoints let anyone enumerate every resource] → Accepted for now, as requested; the
  use cases (D4) are the place to add authorization, one rule per use case. URNs hold no secrets beyond
  their names.
- [Pages shift when resources change between requests: a resource added before the current page
  pushes one resource onto the next page, so the client sees it twice; a resource deleted before
  it pulls one back, so the client never sees it] → Accepted: a data table re-reads the page it
  shows, and `total_count` updates the pager. Clients that must visit every resource exactly once
  (exports, syncs) need keyset pagination, which can be added later as a separate parameter
  without breaking this one.
- [`OFFSET` reads and discards every row before the page, and `count(*)` reads the whole index, on
  every request: cost grows with the table and with the page number] → Fine at the expected sizes
  (both are index-only scans of a narrow index). If it becomes a problem: an estimated count
  (`pg_class.reltuples`) for large tables, or keyset pagination for deep pages.
- [A large `page_size` × many concurrent callers] → Capped at 1000 rows per page and the offset
  below 10⁹ (D1).
- [The `/api/v1/` catch-all can be registered only once] → Owned by `ResourceHandler` for now; moved
  out when a second bounded context exposes API endpoints (D5). A double registration panics at
  startup, so the service tests catch it.
- [The `405` fallback sets `Allow` by hand, so a new method on a route must be added in two places]
  → One constant, `allowedMethods`, and the unit tests check the header on both routes.
- [Duplicate `writeJSON`] → D6; moved to `internal/platform` when a third HTTP package appears.

## Migration Plan

No schema change and no configuration change. The new routes appear on the next deployment;
rolling back removes them. No client depends on them yet.
