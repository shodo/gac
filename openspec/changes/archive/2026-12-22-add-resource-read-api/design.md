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

New package `internal/authz/app`, one type per use case, like `internal/health/app.Readiness`.
Each use case takes the caller's raw input, builds the domain values from it, and returns every
failure either as an `*app.Error` (a failure the caller can act on) or wrapped with the use case's
context (an unexpected failure). Callers (the HTTP handler today) never validate input or inspect
domain errors.

```go
// errors.go
// ErrorKind says what kind of failure an Error is, so that each caller can map it to its own
// protocol (an HTTP status, for the handler).
type ErrorKind int
const (
    KindInvalidInput ErrorKind = iota + 1
    KindNotFound
)

// Error is a failure the caller can act on: a kind, a public message that never echoes the input,
// and the cause, for logs.
type Error struct { kind ErrorKind; message string; cause error }
func (e *Error) Kind() ErrorKind
func (e *Error) Message() string // public text, e.g. "invalid page size"
func (e *Error) Error() string   // message, then ": " and the cause's text when there is a cause
func (e *Error) Unwrap() error   // the cause, so errors.Is on domain sentinels still works

// get_resource.go
// GetResourceQuery names a resource by the three parts of its URN, as the caller received them.
type GetResourceQuery struct { Tenant, Type, ID string }

// GetResource returns the stored resource with a given resource URN.
type GetResource struct { repository domain.ResourceRepository }
func NewGetResource(repository domain.ResourceRepository) (*GetResource, error) // rejects nil
func (uc *GetResource) Execute(ctx context.Context, query GetResourceQuery) (*domain.Resource, error)

// list_resources.go
// ListResourcesQuery holds the requested page number and size as the caller received them; nil
// means not given.
type ListResourcesQuery struct { Page, PageSize *string }

// ListResourcesResult is one page of resources with the page number and size used and the number
// of resources stored.
type ListResourcesResult struct { Resources []*domain.Resource; Page, PageSize int; TotalCount int64 }

// ListResources returns one page of stored resources in URN order, with the total count.
type ListResources struct { repository domain.ResourceRepository }
func NewListResources(repository domain.ResourceRepository) (*ListResources, error) // rejects nil
func (uc *ListResources) Execute(ctx context.Context, query ListResourcesQuery) (ListResourcesResult, error)
```

- `GetResource.Execute`:
  - `domain.NewResourceURN(query.Tenant, query.Type, query.ID)` fails → `*Error` of kind
    `KindInvalidInput`, message `invalid resource URN`, the domain error as cause.
  - `repository.Get` fails with `domain.ErrResourceNotFound` → `*Error` of kind `KindNotFound`,
    message `resource not found`.
  - Any other failure → `fmt.Errorf("getting resource %s: %w", urn, err)`: not an `*Error`, so
    callers treat it as unexpected. The URN in the text makes the log useful.
- `ListResources.Execute`:
  - Defaults `defaultPageNumber = 1` and `defaultPageSize = 100` when `Page` or `PageSize` is nil:
    which page an unparameterised listing returns is an application rule, not an HTTP one.
  - `Page` is parsed (`strconv.Atoi`) and checked with `domain.NewResourcePageRequest` before
    `PageSize`, as the spec requires ("Invalid page is reported first"): a parse error or
    `domain.ErrInvalidPageNumber` → `*Error` `KindInvalidInput` `invalid page`; then a parse
    error or `domain.ErrInvalidPageSize` → `*Error` `KindInvalidInput` `invalid page size`.
  - `repository.List` fails → `fmt.Errorf("listing resources: %w", err)`.
  - The result carries the page number and size used, defaults included, because the response
    echoes them.
- Why the use case owns validation and error classification: the rules ("which input is invalid",
  "what a missing resource is", "which page by default") are the application's, and every future
  caller (another protocol, a CLI, a job) must get them identically. The handler only translates
  HTTP to a query and an `*Error` kind to a status. Alternative: one sentinel per failure in `app`
  (`ErrInvalidPage`, `ErrResourceNotFound`, …) matched with `errors.Is`; rejected because every
  handler would need one branch per sentinel and grow with each new rule, while a kind maps to a
  status once, and the public message travels with the error.
- Why `*string` in `ListResourcesQuery`: the spec tells "not given" (default) from "given but
  empty or malformed" (`400`). With `*int` the parsing, and its error, would stay in the handler.
- Query and result types are plain structs with exported fields: they are input and output data
  of the use case, with no invariant of their own (the use case validates them). They are the
  DTOs that "no DTOs until needed" deferred; raw input now needs a shape the domain does not have.
- One type per use case rather than one application service grouping the reads
  (`ResourceQueries` with `Get` and `List`): each use case gets its own rules as gac grows (who may
  read one resource and who may list them will differ once authorization exists), its own
  dependencies and its own tests, and the handler depends on one small interface per route. The
  write use cases (`AddResource`, `DeleteResource`) will follow the same shape.
- Names are a verb and an object, in the spec's language ("getting a resource", "listing
  resources"). Every use case exposes a single `Execute` method, so all use cases read the same way
  and the type name says what it does; a specific verb (`getResource.Get`) would repeat the type
  name.
- Both depend on the domain port `domain.ResourceRepository`: `AGENTS.md` puts repository
  interfaces in `domain`. Authorization of callers will go in the use cases, as new error kinds,
  when the endpoints stop being open.

### D5. HTTP handler

New package `internal/authz/http`, file `resource_handler.go`:

```go
// resourceGetter is the get-resource use case the handler calls.
type resourceGetter interface {
    Execute(ctx context.Context, query app.GetResourceQuery) (*domain.Resource, error)
}
// resourceLister is the list-resources use case the handler calls.
type resourceLister interface {
    Execute(ctx context.Context, query app.ListResourcesQuery) (app.ListResourcesResult, error)
}
type ResourceHandler struct { getter resourceGetter; lister resourceLister; logger *slog.Logger }
func NewResourceHandler(getter resourceGetter, lister resourceLister, logger *slog.Logger) *ResourceHandler
func (h *ResourceHandler) Register(mux *http.ServeMux)
```

- Routes: `GET /api/v1/resources` and `GET /api/v1/resources/{tenant}/{type}/{id}`. As with the
  health endpoints, a `GET` pattern also matches `HEAD`. `r.PathValue` returns each segment
  percent-decoded, so `my%3Adoc` arrives as `my:doc` and `GetResource` rejects it. `/api/v1`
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
- The handler translates only: it builds the use case's query from the request, calls
  `Execute`, and writes either the result or the error. It neither validates input nor imports a
  domain error.
- Get: `GetResourceQuery{Tenant, Type, ID}` from `r.PathValue`.
- List: `ListResourcesQuery{Page, PageSize}` from the query string: a pointer to the first value
  when the parameter is present (even empty), nil when absent. Other query parameters are ignored.
  The parameter is `page_size`, in snake_case like the JSON fields. Success → `200
  {"resources":[…],"page":n,"page_size":s,"total_count":t}` from `ListResourcesResult`, echoing
  the page and size used (defaults included) so a data table needs no client-side bookkeeping.
  `resources` is a non-nil slice so an empty page encodes as `[]`, not `null`. A page past the end
  is a `200` with no resources, not a `404`: the page exists as a position, it is just empty, and
  the client learns the total it needs to correct its pager.
- `writeError(w, r, err)`, the only error path of both routes: `errors.As(err, &appErr)` with
  kind `KindInvalidInput` → `400`, `KindNotFound` → `404`, body `{"error": appErr.Message()}`, not
  logged (the client's mistake, not gac's). An `*app.Error` of an unknown kind, or any other
  error → `500 {"error":"internal error"}`, logged with `ErrorContext` and the error, whose text
  already holds the use case's context (the URN, for a get).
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
- **Use case unit tests** (`internal/authz/app`, a fake `domain.ResourceRepository`), one file per
  use case, plus `errors_test.go` for `Error` (`Error()` with and without a cause, `Unwrap`,
  `errors.As`). The input rules are verified here, at the lowest level, with the spec's scenario
  names:
  - `GetResource`: nil repository rejected; "Forbidden character in a part is rejected",
    "Encoded separator in a part is rejected" (the decoded `my:doc`) and "Part longer than 64
    characters is rejected" → `KindInvalidInput` `invalid resource URN`, repository not called;
    "Unknown resource is not found" → `KindNotFound` `resource not found`; another repository error
    → not an `*Error`, still `errors.Is` the cause, text holds the URN; success returns the
    repository's resource for the URN built from the query.
  - `ListResources`: nil repository rejected; "Default page and page size" (nil fields → request
    1/100, result echoes them); "Limits are accepted"; "Out-of-range or malformed page is
    rejected" and "Out-of-range or malformed page size is rejected" (one subtest per value, empty
    string included) → `KindInvalidInput` with the spec's message, repository not called; "Invalid
    page is reported first"; a repository error → not an `*Error`, still `errors.Is` the cause;
    success returns the page's resources and total.
- **HTTP unit tests** (`internal/authz/http`, `httptest`, a fake `resourceGetter` and a fake
  `resourceLister`): the translation and the error mapping, not the input rules.
  - Queries: path values reach the fake getter unchanged (decoded); `page` and `page_size` reach
    the fake lister as nil when absent, and as a pointer to the value when present, empty included.
  - Mapping: a fake returning `*app.Error` of kind `KindInvalidInput` or `KindNotFound` gives
    `400`/`404` with `{"error": Message()}` and no log; "Database failure is reported as an
    internal error" (each fake returns a plain error; the body does not contain its text; a
    `slog` handler writing to a buffer records an error-level entry).
  - Responses: "Resource fields", "Stored resource is returned", "Empty store lists no resources",
    "Page after the last one is empty", "Unknown query parameters are ignored", "Request without
    credentials succeeds", "POST to a resource endpoint is rejected", and the four "… is not found"
    scenarios of "Unknown API paths answer a JSON error".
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

- [Open endpoints let anyone enumerate every resource, and read any tenant's resources] → Accepted
  for now, as requested: gac has never been released, and no release happens before the change
  that adds authentication and the tenant check. The use cases (D4) are the place for that check,
  as a new error kind. URNs hold no secrets beyond their names.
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
