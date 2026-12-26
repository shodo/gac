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
  lock or opens a transaction. When a patch breaks both rules, the first failure in this order is
  answered; the spec allows either error, because both are `400` and change nothing, so clients
  must not rely on the order.
- Then `repository.Update(ctx, urn, func(a) error { … a.Apply(changes) … })`, keeping the
  aggregate the callback received to return it. Any error →
  `fmt.Errorf("updating attributes of %s: %w", urn, err)`: the domain has no limit on attributes,
  so `Apply` cannot fail on input the use case has already validated.
- Returning the updated aggregate lets the handler answer the state after the change without a
  second read, which could see a later change.
- The new messages `invalidAttributeNameMessage` and `invalidAttributeValueMessage` join the
  constants in `errors.go`; neither contains the received name or value.
- `Remove` is a field rather than a `null` value in `Value`: `null` as removal belongs to the HTTP format;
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

### D3. Patch body decoding

`PATCH` → `h.update`:

1. A `Content-Length` above `maxPatchBodyBytes = 65536` answers `413` without reading the body.
   Otherwise `http.MaxBytesReader(w, r.Body, maxPatchBodyBytes)` is read whole before decoding, so
   that a body both too large and malformed always answers `413`, whatever its first bytes.
2. `dec := json.NewDecoder(bytes.NewReader(payload))` on the bytes read; the first `dec.Token()` must be `json.Delim('{')`, otherwise
   (including `null`, `[`, a string, an empty body) the body is malformed.
3. While `dec.More()`: the next token is the member name (a `string`), then
   `dec.Decode(&raw)` into a `json.RawMessage`; append
   `AttributeChangeInput{Name: name, Value: raw, Remove: string(raw) == "null"}`. Members stay in
   body order and duplicates are kept: rejecting them is the use case's job (`invalid attribute
   name`), and a `map` would silently keep the last one.
4. The closing `}` token, then `dec.Token()` must return `io.EOF` (`{"team":"A"}{}` is malformed).
5. Any reading or decoding error → `writeDecodeError`: `413` for `*http.MaxBytesError`, otherwise
   `400 invalid request body`. Neither is logged.
6. `updater.Execute`; error → `writeError`; success → `200` with the attributes body.

- Decoding stops at JSON well-formedness: `1.5` or `["a",1]` are valid JSON, reach the use case as
  raw text and come back as `invalid attribute value`. A body that is not JSON at all is the HTTP
  layer's `invalid request body`, as for `POST`.
- `Token` and `Decode` on the same decoder: `Token` reads each member name, so that a name sent twice
  is seen, and `Decode` reads each value whole. The standard library supports mixing them: its
  `Decoder.Decode (Stream)` example does it for an array, and its own tests cover it inside an
  object. The tests for body order and kept duplicates fail if that ever changes. Repeated names are
  valid JSON syntax, but RFC 8259 leaves their meaning unpredictable, and a proxy that keeps the
  first value while gac keeps the last would let a change through unseen, so gac refuses them.
  Considered and rejected: decoding the whole object into a `map`, which silently keeps the last
  value; decoding, encoding again and comparing, which also differs for member order, spaces and
  escapes; `encoding/json/v2`, which refuses repeated names while decoding, also inside records, so
  the handler would have to tell `invalid attribute name` from `invalid attribute value`.
- Nesting: the only limit gac owns is the domain's 32 record levels, enforced by
  `ParseAttributeValue` (`invalid attribute value`). `encoding/json` also refuses a text nested too
  deep, and that failure is a decoding error like any other: `400 invalid request body`. Its
  threshold is an undocumented constant that already differs between its two implementations in Go
  1.27 (a member value of 10000 levels is refused by default and read with
  `GOEXPERIMENT=nojsonv2`), so the spec leaves unspecified where the message switches: both answers
  are `400` and change nothing. What the spec does promise is that a valid value is never refused
  for its nesting. The service test for the 32-level record fails if a Go upgrade ever lowers the
  threshold below what gac needs. Considered and rejected, to give `invalid attribute value` at any
  depth: stopping in the handler past 32 levels (the handler would validate a domain rule), a
  hand-written scanner that cuts each member's bytes without a depth limit (JSON lexing of our own
  to maintain for inputs only a hostile client sends), or passing the whole body to the use case
  (the patch body, an HTTP format, would enter `app`, against D1).
- `json.RawMessage` keeps the bytes as sent, so invalid UTF-8 inside a value reaches
  `ParseAttributeValue`, which rejects it, instead of being silently replaced.
- `65536` bytes (64 KiB): the domain has no limit on attributes, so this is an operational bound
  on what one request makes gac read and parse, not a domain rule. Parsing costs far more memory
  than the body: each set element becomes an 80-byte `AttributeValue`, so a 1 MiB set of
  one-digit numbers was measured at about 80 MiB of live memory (250 MiB allocated in total), and
  the cost grows with the body. Attributes are facts such as a team, a classification or a level;
  64 KiB still holds a set of about 1600 UUIDs. A resource linked to many others (thousands of
  UUIDs) is a case for relations, a later change, not for a larger body. A value is always sent
  whole, so this also bounds a single value; a client changing several attributes can split them
  over several requests, each atomic. The limit can be raised later without breaking clients, not
  lowered. `413` as for `POST`.
- The request `Content-Type` is not checked, as for `POST`. The documentation does not
  present `application/merge-patch+json` as supported: that media type promises RFC 7396 semantics.
- The body resembles JSON Merge Patch (RFC 7396) but is not it. RFC 7396 merges an object value
  into the stored one, field by field; here a value always replaces the previous one as a whole. An
  attribute value is an immutable value object, records included, so a record has no fields to
  change on their own, and the client that owns the data sends the whole value without depending on
  fields it does not know are stored. A name sent twice is refused rather than resolved silently.
  Considered and rejected: recursive merging, for the reasons above; attribute values as escaped
  JSON strings, which RFC 7396 would replace whole, but which clients would encode twice and which
  are ambiguous with the `string` kind; JSON Patch (RFC 6902), more verbose, and whose paths would
  let a client address the inside of a record.
- Each attribute has one external source of truth, and one resource can have several: every service
  patches the attributes it owns and leaves the others unchanged. Two services writing the same
  attribute is a flaw in the design of those services; the last write wins. gac does not enforce
  ownership until callers are authenticated. This is why the body lists changes: a `PUT` of all the
  attributes was considered and rejected, because each service would erase the others' attributes.
- One object of changes over a per-attribute `PUT`: several attributes change in one atomic request (an owner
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
    called); a record above the domain's nesting limit (100 levels) reaches the updater as raw text;
    "Oversized patch body is rejected"; "Patch body at the limit is accepted"; the updater's
    `KindInvalidInput` / `KindNotFound` errors → `400` / `404` with their message, not logged.
  - "Other method on an attributes path is rejected" (each method, exact `Allow`); `GET` and `HEAD`
    reach the getter; "Attribute requests without credentials succeed"; "Database failure is
    reported as an internal error" for both routes (plain error; body without its text; an
    error-level log entry); `GET /api/v1/resources/acme/document/42/attributes/extra` reaches the
    catch-all.
- **Service tests** (`service-tests/attributes_test.go`), for what needs the real stack: "Attributes
  are set and read back", "Several attributes change in one request", "Record value is
  replaced as a whole", "Empty patch changes nothing", "Attribute names are case-sensitive over HTTP", "One invalid change rejects the whole
  patch", "Large attribute values are accepted", "Records are accepted up to the maximum
  nesting of 32 levels" (the 32-level record's innermost value is a set, the deepest JSON a valid
  value can have; 33 levels are refused), "Body nested too deep is
  rejected" (10000 levels, within the body limit; either message; attributes unchanged), "Changing the attributes of an unknown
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
  `PATCH` that do not need it can ignore the body. The body limit bounds one request, not what many
  requests add up to: a limit on the total is a domain rule, left to a change of
  `resource-attributes`.
- [Parsing a body takes many times its size in memory] → The 64 KiB body limit bounds each request
  (D3). It does not bound many concurrent requests: that needs authentication or a limit on
  concurrent requests, before any release.
- [A set too large for one 64 KiB body cannot be stored] → Accepted: such data is modelled with
  relations, once they exist.
- [Moving the HTTP helpers touches `resource_handler.go`] → A separate task with the existing
  handler tests unchanged as its proof.

## Migration Plan

No schema or configuration change in this change (the table comes with `add-resource-attributes`).
The new routes appear on the next deployment; rolling back removes them and leaves stored attributes
untouched.
