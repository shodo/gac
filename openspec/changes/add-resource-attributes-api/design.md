# Design

## Context

- **Prerequisite**: `add-resource-attributes` is merged. It provides, in `internal/authz/domain`,
  `AttributeName`, `AttributeValue` with `ParseAttributeValue` and a canonical `MarshalJSON`,
  the `ResourceAttributes` aggregate with `Apply(AttributeChanges)`, `SetAttribute`,
  `RemoveAttribute`, `NewAttributeChanges`, the sentinels `ErrInvalidAttributeName`,
  `ErrInvalidAttributeValue`, `ErrTooManyAttributes`, the `ResourceAttributesRepository` port
  (`Get`, `Update(ctx, urn, func(*ResourceAttributes) error)`), its PostgreSQL adapter and migration
  `00003`. This change is implemented only after that one is merged.
- `internal/authz/app` has one use case per operation (`GetResource`, `AddResource`, …), `Error`
  with the kinds `KindInvalidInput`, `KindNotFound`, `KindAlreadyExists`, and the shared message
  constants in `errors.go`.
- `internal/authz/http.ResourceHandler` serves the list and resource paths. Its JSON writing, error
  mapping (`writeError`), body-decoding errors (`writeDecodeError`: `413` or `400`) and `405`
  fallback (`methodNotAllowed(allow)`) are methods of `ResourceHandler`. It owns the `/api/v1/`
  catch-all.
- The service-test harness has `send(t, method, path, body)`, `do` and `createResource`.

Requirements are in `specs/resource-api/spec.md`; motivation in `proposal.md`.

## Goals / Non-Goals

**Goals:**
- The attributes endpoints follow the existing API conventions: path-based URN, JSON error bodies,
  validation and error classification in the use cases, a handler that only translates.
- A PATCH is all or nothing, from the first invalid name to the last row written.

**Non-Goals:**
- Conditional requests (`ETag`, `If-Match`) against lost updates between a client's read and its
  write.
- Attributes in the resource representation or the list.

## Decisions

### D1. Use cases

`internal/authz/app/get_resource_attributes.go` and `update_resource_attributes.go`:

```go
type GetResourceAttributesQuery struct { Tenant, Type, ID string }
type GetResourceAttributes struct { repository domain.ResourceAttributesRepository }
func NewGetResourceAttributes(repository domain.ResourceAttributesRepository) (*GetResourceAttributes, error)
func (uc *GetResourceAttributes) Execute(ctx context.Context, query GetResourceAttributesQuery) (*domain.ResourceAttributes, error)

// AttributeChangeInput is one requested change as the caller received it: Value holds the JSON
// text of the new value, ignored when Remove is true.
type AttributeChangeInput struct { Name string; Value []byte; Remove bool }
type UpdateResourceAttributesCommand struct { Tenant, Type, ID string; Changes []AttributeChangeInput }
type UpdateResourceAttributes struct { repository domain.ResourceAttributesRepository }
func NewUpdateResourceAttributes(repository domain.ResourceAttributesRepository) (*UpdateResourceAttributes, error)
func (uc *UpdateResourceAttributes) Execute(ctx context.Context, command UpdateResourceAttributesCommand) (*domain.ResourceAttributes, error)
```

- Both reject a nil repository, build the URN first (`invalid resource URN`), and map
  `ErrResourceNotFound` to `KindNotFound` `resource not found`.
- `UpdateResourceAttributes.Execute`, before touching the repository: for each change in order,
  `NewAttributeName` (→ `KindInvalidInput` `invalid attribute name`), then for a set
  `ParseAttributeValue` (→ `KindInvalidInput` `invalid attribute value`); then
  `NewAttributeChanges` (a name twice → `invalid attribute name`). An invalid request never takes a
  lock or opens a transaction.
- Then `repository.Update(ctx, urn, func(a) error { … a.Apply(changes) … })`, keeping the
  aggregate the callback received to return it. `ErrTooManyAttributes` → `KindInvalidInput`
  `too many attributes`; any other error → `fmt.Errorf("updating attributes of %s: %w", urn, err)`.
- Returning the updated aggregate lets the handler answer the state after the change without a
  second read, which could see a later change.
- The new messages `invalidAttributeNameMessage`, `invalidAttributeValueMessage` and
  `tooManyAttributesMessage` join the constants in `errors.go`; none contains the received name or
  value.
- "Too many attributes" is `KindInvalidInput` (`400`), not a new kind for `409`: the request is
  rejected for exceeding a documented limit, like an invalid page size, and a client fixes it by
  sending fewer attributes. Alternative: `409 Conflict`, since the outcome depends on the stored
  state; rejected because it would add a kind for one case and blur `409`, which today means
  "already exists".
- `Remove` is a field rather than a `null` value in `Value`: JSON Merge Patch is the HTTP format;
  another caller (a CLI, a job) expresses a removal without knowing about it.

### D2. Attributes handler

New file `internal/authz/http/resource_attributes_handler.go`:

```go
// resourceAttributesGetter is the get-resource-attributes use case the handler calls.
type resourceAttributesGetter interface {
    Execute(ctx context.Context, query app.GetResourceAttributesQuery) (*domain.ResourceAttributes, error)
}
// resourceAttributesUpdater is the update-resource-attributes use case the handler calls.
type resourceAttributesUpdater interface {
    Execute(ctx context.Context, command app.UpdateResourceAttributesCommand) (*domain.ResourceAttributes, error)
}
type ResourceAttributesHandler struct { getter …; updater …; logger *slog.Logger }
func NewResourceAttributesHandler(getter resourceAttributesGetter, updater resourceAttributesUpdater, logger *slog.Logger) *ResourceAttributesHandler
func (h *ResourceAttributesHandler) Register(mux *http.ServeMux)
```

- A separate handler rather than two more arguments to `NewResourceHandler`: it serves another
  aggregate through other use cases, and keeps each constructor small.
- Routes: `GET` and `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes`, and the method-less
  pattern on the same path answering `405` with `attributesPathMethods = "GET, HEAD, PATCH"`.
  These patterns have one more segment than the resource path, so they do not conflict with
  `ResourceHandler`'s; `GET` also serves `HEAD`. The `/api/v1/` catch-all stays with
  `ResourceHandler`, and `…/attributes/extra` still reaches it.
- Shared HTTP helpers: `writeJSON`, `writeError`, `writeDecodeError` and `methodNotAllowed` become
  package-level functions taking the logger, used by both handlers. Same behaviour, same tests; the
  move comes first, as its own task, so the existing handler tests prove it changes nothing.
- Response body: a `map[string]json.RawMessage` built from `Names()` and each value's `MarshalJSON`,
  never nil so that no attributes encode as `{}`. `encoding/json` writes map keys sorted, which
  is the byte order the spec requires since names are ASCII.

### D3. Merge Patch decoding

`PATCH` → `h.update`:

1. `r.Body = http.MaxBytesReader(w, r.Body, maxPatchBodyBytes)`, `maxPatchBodyBytes = 524288`.
2. `dec := json.NewDecoder(r.Body)`; the first `dec.Token()` must be `json.Delim('{')`, otherwise
   (including `null`, `[`, a string, an empty body) the body is malformed.
3. While `dec.More()`: the next token is the member name (a `string`), then
   `dec.Decode(&raw)` into a `json.RawMessage`; append
   `AttributeChangeInput{Name: name, Value: raw, Remove: string(raw) == "null"}`. Members stay in
   body order and duplicates are kept: rejecting them is the use case's job (`invalid attribute
   name`), and a `map` would silently keep the last one.
4. The closing `}` token, then `dec.Token()` must return `io.EOF` (`{"team":"A"}{}` is malformed).
5. Any decoding error → `writeDecodeError`: `413` for `*http.MaxBytesError`, otherwise
   `400 invalid request body`. Neither is logged.
6. `updater.Execute`; error → `writeError`; success → `200` with the attributes body.

- Decoding stops at JSON well-formedness: `1.5` or `["a",1]` are valid JSON, reach the use case as
  raw text and come back as `invalid attribute value`. A body that is not JSON at all is the HTTP
  layer's `invalid request body`, as for `POST`.
- `json.RawMessage` keeps the bytes as sent, so invalid UTF-8 inside a value reaches
  `ParseAttributeValue`, which rejects it, instead of being silently replaced.
- `524288` bytes: 100 attributes of at most 4096 bytes each is 409600 bytes of values; the rest
  leaves room for names, separators and formatting. `413` as for `POST`.
- The request `Content-Type` is not checked, as for `POST`. `application/merge-patch+json`, the
  RFC 7396 media type, and `application/json` are both accepted.
- Merge Patch over a per-attribute `PUT`: several attributes change in one atomic request (an owner
  and its team together), so no policy ever sees a half-applied change. `null` can mean "remove"
  because `null` is not an attribute value.

### D4. Wiring

`cmd/gac/serve` builds `authzpostgres.NewResourceAttributesRepository(pool)`,
`authzapp.NewGetResourceAttributes` and `authzapp.NewUpdateResourceAttributes` on it, and
`authzhttp.NewResourceAttributesHandler(…, logger).Register(mux)` after the resource handler.

### D5. Tests

Each scenario at the lowest level that can verify it, named after it:

- **Use case unit tests** (fake `domain.ResourceAttributesRepository`):
  - `get_resource_attributes_test.go`: nil repository rejected; "Invalid URN part on the attributes
    path is rejected" (`KindInvalidInput`, repository not called, message without the value);
    "Attributes of an unknown resource are not found over HTTP" at this level (`KindNotFound`);
    another error wrapped, not an `*Error`, naming the URN; success returns the fake's aggregate.
  - `update_resource_attributes_test.go`: nil repository rejected; invalid URN; "Invalid attribute
    name is rejected" (bad name; name twice) and "Invalid attribute value is rejected" (one subtest
    per value) → `KindInvalidInput` with the spec's message, repository not called, message without
    the received name or value; "Too many attributes are rejected over HTTP" (the fake runs the
    callback on an aggregate holding 100 attributes) → `KindInvalidInput` `too many attributes`;
    not found; another error wrapped; "Several attributes change in one request" (the callback
    applies set and remove; the returned aggregate is the result); `Remove` ignores `Value`.
- **HTTP unit tests** (`httptest`, fakes for the two use cases):
  - "Attributes fields" and "Resource without attributes" (exact bodies from a fake aggregate);
    path values reach the getter decoded.
  - PATCH translation: members reach the updater in body order with raw values, `null` as
    `Remove`, duplicates kept; "Malformed patch body is rejected" (one subtest per body; updater not
    called); "Oversized patch body is rejected"; "Patch body at the limit is accepted"; the updater's
    `KindInvalidInput` / `KindNotFound` errors → `400` / `404` with their message, not logged.
  - "Other method on an attributes path is rejected" (each method, exact `Allow`); `GET` and `HEAD`
    reach the getter; "Attribute requests without credentials succeed"; "Database failure is
    reported as an internal error" for both routes (plain error; body without its text; an
    error-level log entry); `GET /api/v1/resources/acme/document/42/attributes/extra` reaches the
    catch-all.
- **Service tests** (`service-tests/attributes_test.go`), for what needs the real stack: "Attributes
  are set and read back", "Several attributes change in one request", "Empty patch changes
  nothing", "Attribute names are case-sensitive over HTTP", "One invalid change rejects the whole
  patch", "Too many attributes are rejected over HTTP", "Changing the attributes of an unknown
  resource is not found over HTTP", "Recreated resource has no attributes", "Other method on an
  attributes path is rejected", and the two attribute requests added to "Database failure is
  reported as an internal error". Resources are created with `createResource`; no SQL.

## Risks / Trade-offs

- [Anyone who can reach gac can read and change any tenant's attributes] → Accepted, as for the
  other resource endpoints, until the change that adds authentication and the tenant check, before
  any release.
- [A client that reads, computes and writes back can overwrite a concurrent change it never saw] →
  Each PATCH is atomic and only touches the names it lists, which limits the damage to those names.
  Conditional requests (`ETag` / `If-Match`) can be added later without breaking clients.
- [A resource exists without attributes between `POST` and the first `PATCH`] → Safe under the
  policy model recorded in `add-resource-attributes` (allow-only; a missing attribute never grants).
- [The response of `PATCH` can be up to about 400 KiB] → Bounded by the domain limits; clients that
  do not need it can ignore the body.
- [Moving the HTTP helpers touches `resource_handler.go`] → A separate task with the existing
  handler tests unchanged as its proof.

## Migration Plan

No schema or configuration change in this change (the table comes with `add-resource-attributes`).
The new routes appear on the next deployment; rolling back removes them and leaves stored attributes
untouched.
