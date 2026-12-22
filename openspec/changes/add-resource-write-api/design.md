# Design

## Context

- `domain.ResourceRepository` already has `Add` (fails with `ErrResourceAlreadyExists`, atomic
  through `INSERT … ON CONFLICT DO NOTHING`) and `Delete` (fails with `ErrResourceNotFound`), and
  the PostgreSQL adapter's tests cover both, concurrent adds included. Nothing above the
  repository calls them.
- `internal/authz/app` has `GetResource` and `ListResources`, and `Error` with the kinds
  `KindInvalidInput` and `KindNotFound`; `NewError` rejects any other kind. The messages
  `invalid resource URN` and `resource not found` are constants in `get_resource.go`.
- `internal/authz/http.ResourceHandler` registers `GET` routes for the list and resource paths, a
  method-less fallback on each path that answers `405` with the single constant
  `allowedMethods = "GET, HEAD"`, and the `/api/v1/` catch-all. `writeError` maps
  `KindInvalidInput` → `400`, `KindNotFound` → `404`, anything else → logged `500`.
- The service tests store resources with SQL (`insertResource` → `execSQL`) because no endpoint
  created them; `TestPostToAResourceEndpointIsRejected` expects `405` for `POST` on the list path
  and `DELETE` on a resource path, both of which become endpoints.

Requirements are in `specs/resource-api/spec.md`; motivation in `proposal.md`.

## Goals / Non-Goals

**Goals:**
- The write endpoints follow the read API's conventions exactly: same paths, representation,
  error body, error classification in the use cases, translation-only handler.
- Every rule about which input is acceptable stays in the use cases, except the shape of the HTTP
  body, which only HTTP has (D4).

**Non-Goals:**
- Idempotent creation (`PUT`) or idempotent deletion (`204` on a missing resource): the user chose
  `POST` and `404`.
- Request `Content-Type` negotiation, CORS, or any middleware.
- Changing the repository or the schema.

## Decisions

### D1. An "already exists" error kind

`internal/authz/app/errors.go` gains `KindAlreadyExists` (after `KindNotFound`), and `NewError`
accepts it. The handler maps it to `409`. A kind, not a sentinel, for the reason D4 of the read API
gave: one status mapping per kind, and the public message travels with the error.

- Named in the domain's language, like `KindNotFound` and `domain.ErrResourceAlreadyExists`, not
  after the HTTP status: `409 Conflict` is how HTTP expresses it, and `app` does not depend on
  HTTP. Future aggregates (roles, policies) reuse it for their own "already exists" case.
- Alternative: a generic `KindAlreadyExists` that would also cover future refusals such as deleting a
  resource still referenced; rejected because such a case reads better as its own kind (for
  example `KindInUse`), even if it maps to the same `409`.

The new public message `resourceAlreadyExistsMessage = "resource already exists"` joins the two
existing constants. They move from `get_resource.go` to `errors.go`, since three use cases now
share them.

### D2. `AddResource` use case

`internal/authz/app/add_resource.go`:

```go
// AddResourceCommand names the resource to add by the three parts of its URN, as the caller
// received them.
type AddResourceCommand struct { Tenant, Type, ID string }

// AddResource stores a new resource under a resource URN that is not stored yet.
type AddResource struct { repository domain.ResourceRepository }
func NewAddResource(repository domain.ResourceRepository) (*AddResource, error) // rejects nil
func (uc *AddResource) Execute(ctx context.Context, command AddResourceCommand) (*domain.Resource, error)
```

- `domain.NewResourceURN` fails → `*Error` `KindInvalidInput` `invalid resource URN`, repository
  not called. An empty part (a field missing or `null` in the JSON) fails here, so "missing" needs
  no rule of its own.
- `domain.NewResource(urn)`, then `repository.Add`:
  `domain.ErrResourceAlreadyExists` → `*Error` `KindAlreadyExists` `resource already exists`; any other
  error → `fmt.Errorf("adding resource %s: %w", urn, err)`.
- Returns the resource it built, which the handler represents. Not re-read from the store: the
  stored row is exactly the URN given (`Add` writes the three parts unchanged), and a second query
  would add a race with a concurrent delete for no information.
- Named `Add`, the spec's word for storing a resource in the `resources` capability; the HTTP
  verb "create" belongs to the API spec only.

### D3. `DeleteResource` use case

`internal/authz/app/delete_resource.go`:

```go
// DeleteResourceCommand names the resource to delete by the three parts of its URN, as the caller
// received them.
type DeleteResourceCommand struct { Tenant, Type, ID string }

// DeleteResource removes the stored resource with a given resource URN.
type DeleteResource struct { repository domain.ResourceRepository }
func NewDeleteResource(repository domain.ResourceRepository) (*DeleteResource, error) // rejects nil
func (uc *DeleteResource) Execute(ctx context.Context, command DeleteResourceCommand) error
```

- Invalid URN → `KindInvalidInput` `invalid resource URN`, repository not called;
  `domain.ErrResourceNotFound` → `KindNotFound` `resource not found`; other →
  `fmt.Errorf("deleting resource %s: %w", urn, err)`.
- No "get then delete": `Delete` already reports a missing row atomically from `RowsAffected`.

### D4. Create route and body decoding

`POST /api/v1/resources` → `h.create`:

```go
const maxCreateBodyBytes = 4096

type createResourceBody struct {
    Tenant string `json:"tenant"`
    Type   string `json:"type"`
    ID     string `json:"id"`
}
```

1. `r.Body = http.MaxBytesReader(w, r.Body, maxCreateBodyBytes)`.
2. `dec := json.NewDecoder(r.Body)`, `dec.DisallowUnknownFields()`, decode into
   `var body *createResourceBody`. A decode error, or `body == nil` (the JSON `null`), is a
   malformed body. An empty body gives `io.EOF`, also malformed.
3. A second `dec.Decode(&struct{}{})` must return `io.EOF`; anything else (a second value such as
   `{}` after the object) is a malformed body. Trailing whitespace is fine.
4. At either decode, an error that `errors.As` an `*http.MaxBytesError` → `413
   {"error":"request body too large"}`; any other failure → `400 {"error":"invalid request body"}`.
   Neither is logged: they are the client's mistake.
5. `adder.Execute(ctx, app.AddResourceCommand{Tenant: body.Tenant, Type: body.Type, ID: body.ID})`;
   error → `writeError`; success → `Location: /api/v1/resources/{tenant}/{type}/{id}` (each part
   through `url.PathEscape`: a no-op for valid parts, kept so the header can never be malformed)
   and `201` with `resourceBodyFrom(resource)`.

Why the handler decodes: JSON is the HTTP API's encoding, not the application's. Another caller
of `AddResource` (a CLI, a job) has no body to parse, so the use case takes three strings, as
`GetResource` does. Rejecting a non-object, a non-string field or an oversized body is translating
HTTP into a command, like reading path values; which strings make a valid URN stays in the use case.
Alternative: pass the raw body to the use case; rejected because it would tie `app` to JSON and
to HTTP's size limit.

- `DisallowUnknownFields`: a typo (`"tennant"`) would otherwise become a missing field and answer
  "invalid resource URN", hiding the real mistake; an unknown field fails loudly instead. Adding
  optional fields later (attributes) stays backward compatible for clients.
- A JSON `null` field decodes to `""` with `encoding/json`, so it is reported as an invalid URN
  part, the same as a missing one; a number or object for a field is a decode error, so a malformed
  body. The spec states both.
- `4096` bytes: a valid body is under 250 bytes (three parts of at most 64 characters plus keys);
  the limit leaves room for formatting and future fields while bounding what a caller can make gac
  read. `413` rather than `400` because the body may be well formed, only too big.
- The request's `Content-Type` is not checked: the endpoint has a single input format, and
  rejecting a missing header would only break curl-style clients.
- `createResourceBody` and `resourceBody` stay separate types: the request has no `urn` field and
  `DisallowUnknownFields` must reject one.

### D5. Delete route

`DELETE /api/v1/resources/{tenant}/{type}/{id}` → `h.delete`:
`deleter.Execute(ctx, app.DeleteResourceCommand{Tenant, Type, ID})` from `r.PathValue` (decoded,
as for get); error → `writeError`; success → `w.WriteHeader(http.StatusNoContent)` with no
`Content-Type` and no body. The request body is not read.

### D6. Handler shape, methods and errors

```go
// resourceAdder is the add-resource use case the handler calls.
type resourceAdder interface {
    Execute(ctx context.Context, command app.AddResourceCommand) (*domain.Resource, error)
}
// resourceDeleter is the delete-resource use case the handler calls.
type resourceDeleter interface {
    Execute(ctx context.Context, command app.DeleteResourceCommand) error
}
func NewResourceHandler(getter resourceGetter, lister resourceLister, adder resourceAdder,
    deleter resourceDeleter, logger *slog.Logger) *ResourceHandler
```

- One small interface per route, as for the reads. Positional arguments rather than an options
  struct: each has a distinct type, so a swapped argument does not compile.
- `Register` adds `POST /api/v1/resources` and `DELETE /api/v1/resources/{tenant}/{type}/{id}`.
  The method-less fallbacks stay, but each path gets its own `Allow` value:
  `listPathMethods = "GET, HEAD, POST"` and `resourcePathMethods = "GET, HEAD, DELETE"`, replacing
  `allowedMethods`. `methodNotAllowed(allow string) http.HandlerFunc` returns the fallback for one
  value. `ServeMux` still prefers the patterns with a method, so only other methods fall back.
- `writeError` gains `KindAlreadyExists` → `409`. Everything else is unchanged: `400`/`404`/`409` not
  logged, anything else logged and answered `500 {"error":"internal error"}`.
- The `/api/v1/` catch-all is unchanged; `POST /api/v1/resources/` (trailing slash) and
  `DELETE /api/v1/resources/acme/document` (missing segment) still reach it.

### D7. Wiring

`cmd/gac/serve` builds `authzapp.NewAddResource(resourceRepository)` and
`authzapp.NewDeleteResource(resourceRepository)` next to the read use cases and passes them to
`NewResourceHandler`. The constructor change and the wiring land in the same commit so the build
never breaks.

### D8. Tests

Each scenario at the lowest level that can verify it, named after it:

- **Use case unit tests** (fake `domain.ResourceRepository`):
  - `add_resource_test.go`: nil repository rejected; "Forbidden character in a created part is
    rejected", "Missing or null part is rejected" (empty tenant, type, id) and "Created part longer
    than 64 characters is rejected" → `KindInvalidInput` `invalid resource URN`, repository not
    called, message does not contain the value; "Stored URN is a conflict" (fake returns a wrapped
    `ErrResourceAlreadyExists`) → `KindAlreadyExists` `resource already exists`; another error → not an
    `*Error`, `errors.Is` the cause, text names the URN; success passes the URN built from the
    command to `Add` and returns a resource with it.
  - `delete_resource_test.go`: nil repository rejected; "Forbidden character in a deleted part is
    rejected" (`my_doc` and the decoded `my:doc`) → `KindInvalidInput`, repository not called,
    message does not contain the value; "Deleting an unknown resource is not found" →
    `KindNotFound`; another error → not an `*Error`, wrapped, names the URN; success passes the URN.
  - `errors_test.go`: `NewError` accepts `KindAlreadyExists`.
- **HTTP unit tests** (`httptest`, fakes for the four use cases): "Resource is created" (command
  fields reach the fake; status, `Location`, `Content-Type`, exact body); "Missing or null part is
  rejected" at the translation level (a missing and a `null` field reach the fake as `""`);
  "Malformed body is rejected" (one subtest per body of the scenario, plus `null`; adder not
  called); "Oversized body is rejected" and "Body at the limit is accepted"; `KindAlreadyExists` →
  `409` with the message, not logged; "Resource is deleted" at the translation level (path values
  reach the fake; `204`, empty body); "Deleting an unknown resource is not found" mapping; "Other
  method on the list path is rejected" and "Other method on a resource path is rejected" (each
  method, exact `Allow`); `GET` and `HEAD` still reach the read handlers; "Writes without
  credentials succeed"; "Database failure is reported as an internal error" for the adder and the
  deleter (plain error, body without its text, error-level log entry).
- **Service tests** (`service-tests/resources_test.go`), for what needs the real stack: "Created
  resource can be read back", "Stored URN is a conflict", "Parts differing only in case create
  distinct resources", "Created part longer than 64 characters is rejected" (nothing listed),
  "Resource is deleted", "Deleted resource can be created again", "Deleting twice is not found the
  second time", "Other method on the list path is rejected" and "Other method on a resource path is
  rejected" (replacing `TestPostToAResourceEndpointIsRejected`), and "Database failure is reported
  as an internal error" extended to `POST` and `DELETE`.
  - The harness gains `send(t, method, path, body string)` returning status, headers and body
    (`do` calls it with an empty body), and `createResource(t, gac, tenant, type, id)`, which
    `POST`s and fails the test unless gac answers `201`.
  - Now that a business endpoint creates resources, the existing resource service tests set up
    their data with `createResource` instead of SQL (`AGENTS.md`: use the database directly only
    when no business endpoint exists); `insertResource`, and `execSQL` if nothing else uses it,
    are removed.

## Risks / Trade-offs

- [Anyone who can reach gac can create or delete any tenant's resources] → Accepted, as for the
  read endpoints and as the user decided: gac has never been released, and no release happens
  before the change that adds authentication and the tenant check, which goes in the use cases as a
  new error kind.
- [Deleting a resource will later orphan whatever references it (role assignments, policies)] →
  Nothing references resources yet. The change that adds the first reference must decide between
  refusing the delete (a new `409` case) and cascading.
- [`DisallowUnknownFields` makes a client that sends a field a newer gac accepts fail against an
  older gac] → Accepted: a clear `400` beats a silently dropped field, and gac is deployed ahead of
  its clients.
- [A retried `POST` after a lost response answers `409`, and a retried `DELETE` answers `404`] →
  Accepted with the chosen semantics: both answers say the desired state already holds, and the
  client can `GET` to confirm.
- [The fallback `Allow` values are written by hand] → Two constants, checked by unit and service
  tests on both paths.

## Migration Plan

No schema or configuration change. The new routes appear on the next deployment, and `POST` and
`DELETE` stop answering `405` on their paths; rolling back restores the `405`. No client depends on
the old answers: gac has never been released.
