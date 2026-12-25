# Design

## Context

- `add-resource-attributes` (merged in #57) provides, in `internal/authz/domain`,
  `AttributeName`, `AttributeValue` with `ParseAttributeValue` and a canonical `MarshalJSON`,
  the `ResourceAttributes` aggregate with `Apply(AttributeChanges)`, `SetAttribute`,
  `RemoveAttribute`, `NewAttributeChanges`, the sentinels `ErrInvalidAttributeName`,
  `ErrInvalidAttributeValue`, the `ResourceAttributesRepository` port
  (`Get`, `Update(ctx, urn, func(*ResourceAttributes) error)`), its PostgreSQL adapter and migration
  `00003`. `ParseAttributeValue` rejects a record nested more than `maxRecordDepth` (32) levels,
  wrapping `ErrInvalidAttributeValue`, and stops reading at the 33rd level, so its own work is
  bounded whatever the depth of the text.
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
  aggregate the callback received to return it. Any error →
  `fmt.Errorf("updating attributes of %s: %w", urn, err)`: the domain has no limit on attributes,
  so `Apply` cannot fail on input the use case has already validated.
- Returning the updated aggregate lets the handler answer the state after the change without a
  second read, which could see a later change.
- The new messages `invalidAttributeNameMessage` and `invalidAttributeValueMessage` join the
  constants in `errors.go`; neither contains the received name or value.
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

1. `r.Body = http.MaxBytesReader(w, r.Body, maxPatchBodyBytes)`, `maxPatchBodyBytes = 1048576`.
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
- Nesting: `encoding/json` refuses a text nested more than 10000 levels, the patch object included
  (`Decode` and `Token` both fail with `exceeded max depth`; measured: a member value of 9999
  levels is read, one of 10000 is not). That failure is a decoding error like any other, so the
  answer is `400 invalid request body`. Up to that depth the value reaches the use case, and
  `ParseAttributeValue` rejects any record above 32 levels as `invalid attribute value`. Both
  answers are `400` and change nothing; only the message depends on the depth. Considered and
  rejected, to give `invalid attribute value` at any depth: stopping in the handler past 32 levels
  (the handler would validate a domain rule), a hand-written scanner that cuts each member's bytes
  without a depth limit (JSON lexing of our own to maintain for inputs only a hostile client
  sends), or passing the whole body to the use case (Merge Patch, an HTTP format, would enter
  `app`, against D1). The 10000 levels are `encoding/json`'s, not a constant of gac; the HTTP unit
  tests pin them on both sides.
- `json.RawMessage` keeps the bytes as sent, so invalid UTF-8 inside a value reaches
  `ParseAttributeValue`, which rejects it, instead of being silently replaced.
- `1048576` bytes (1 MiB): the domain has no limit on attributes, so this is an operational bound
  on what one request makes gac read and parse, not a domain rule. Large enough for values such as
  a set of 10000 UUIDs (about 390 KB), and in line with common proxy defaults (nginx
  `client_max_body_size`). A client whose patch is larger sends it in several requests, each still
  atomic. `413` as for `POST`.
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
    per value, a record nested 33 levels included) → `KindInvalidInput` with the spec's message, repository not called, message without
    the received name or value; not found; another error wrapped; "Several attributes change in
    one request" (the callback applies set and remove; the returned aggregate is the result);
    `Remove` ignores `Value`.
- **HTTP unit tests** (`httptest`, fakes for the two use cases):
  - "Attributes fields" and "Resource without attributes" (exact bodies from a fake aggregate);
    path values reach the getter decoded.
  - PATCH translation: members reach the updater in body order with raw values, `null` as
    `Remove`, duplicates kept; "Malformed patch body is rejected" (one subtest per body; updater not
    called); "Body nested too deep is rejected" (updater not called); "Deeply nested record value
    is an invalid value" (the 9999-level value reaches the updater as raw text, and the updater's
    `invalid attribute value` error is answered); "Oversized patch body is rejected"; "Patch body at the limit is accepted"; the updater's
    `KindInvalidInput` / `KindNotFound` errors → `400` / `404` with their message, not logged.
  - "Other method on an attributes path is rejected" (each method, exact `Allow`); `GET` and `HEAD`
    reach the getter; "Attribute requests without credentials succeed"; "Database failure is
    reported as an internal error" for both routes (plain error; body without its text; an
    error-level log entry); `GET /api/v1/resources/acme/document/42/attributes/extra` reaches the
    catch-all.
- **Service tests** (`service-tests/attributes_test.go`), for what needs the real stack: "Attributes
  are set and read back", "Several attributes change in one request", "Empty patch changes
  nothing", "Attribute names are case-sensitive over HTTP", "One invalid change rejects the whole
  patch", "Large attribute values are accepted", "Changing the attributes of an unknown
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
- [The response of `PATCH` and `GET` holds every attribute of the resource, with no domain bound]
  → Its size is up to whoever designs the resources, as in `add-resource-attributes`; clients of
  `PATCH` that do not need it can ignore the body.
- [A 1 MiB body can make the parser allocate about 200 MB] → Recorded as a risk in
  `add-resource-attributes`; the body limit is the bound for now.
- [Moving the HTTP helpers touches `resource_handler.go`] → A separate task with the existing
  handler tests unchanged as its proof.

## Migration Plan

No schema or configuration change in this change (the table comes with `add-resource-attributes`).
The new routes appear on the next deployment; rolling back removes them and leaves stored attributes
untouched.
