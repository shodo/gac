# Design

## Context

gac has a runnable skeleton (`cmd/gac`, `internal/health`, `internal/platform`) but no bounded
context for authorization yet. This change creates `internal/authz/domain`, the first domain
package. Per `AGENTS.md`, a `domain` package depends on the standard library only, keeps fields
unexported, validates invariants in `NewX` constructors, and is covered by black-box unit tests in
the `<package>_test` package. Requirements are in `specs/resources/spec.md`.

## Goals / Non-Goals

**Goals:**
- A resource URN type that is impossible to build in an invalid state from outside the package,
  except for its Go zero value, which is handled explicitly (D4).
- Errors that the later HTTP change can map to a `400` and that tell the caller which part is wrong.

**Non-Goals:**
- A repository interface for resources: it belongs to the persistence change, which will know the
  operations it needs.
- Any `app`, `http` or `infra` package for `authz`.

## Decisions

### D1. Package and files

`internal/authz/domain`, package `domain`:
- `resource_urn.go`: `ResourceURN`, `NewResourceURN`, `ParseResourceURN`, `ErrInvalidResourceURN`.
- `resource.go`: `Resource`, `NewResource`.
- Tests in `resource_urn_test.go` and `resource_test.go`, package `domain_test`, one test per spec
  scenario, named after it (for example `TestResourceURN_CaseMatters`).

The context is named `authz` (from the request) because resources exist to be authorized on; the
type is `ResourceURN`, not `URN`, so the name stays unambiguous when other URNs (subjects, policies)
join the package.

### D2. ResourceURN is a comparable value type

```go
type ResourceURN struct { tenant, resourceType, id string }

func NewResourceURN(tenant, resourceType, id string) (ResourceURN, error)
func ParseResourceURN(text string) (ResourceURN, error)
func (u ResourceURN) Tenant() string
func (u ResourceURN) Type() string
func (u ResourceURN) ID() string
func (u ResourceURN) String() string // urn:gac:<tenant>:<type>:<id>
```

- Returned by value, value receivers, unexported string fields and no mutators: the value is
  immutable and copies are independent.
- Only string fields, so `==` compares by value and the type can be a map key. This is the
  "compared by value" requirement; no `Equal` method is added. Alternative considered: an `Equal`
  method; rejected as redundant for a comparable struct.
- `String()` implements `fmt.Stringer`, so the URN prints in canonical form in logs and `%v`.

### D3. Validation and errors

- A part is valid when `1 <= len(part) <= 64` and every byte is in `A–Z`, `a–z`, `0–9` or `-`.
  Checked with a byte loop, not `regexp`: simpler, no compiled global, and it gives distinct
  causes (empty, too long, forbidden character). Since every allowed character is a single ASCII
  byte, a non-ASCII rune fails on its first byte and length in bytes equals length in characters.
- Hyphens are allowed in any position, including leading, trailing and repeated (`-`, `a--b`):
  the request sets no further rule, and gac keeps no registry that would justify one.
- Parts are validated in the order tenant, type, id; the first invalid one is reported.
- One sentinel, `ErrInvalidResourceURN`. Every validation error wraps it and names the element:
  `invalid resource URN: tenant: must be 1 to 64 characters`,
  `invalid resource URN: type: must contain only ASCII letters, digits and hyphens`,
  `invalid resource URN: prefix: must start with "urn:gac:"`.
  Callers test with `errors.Is(err, domain.ErrInvalidResourceURN)`; the element name is in the
  message. The offending value is not echoed, so messages stay bounded and safe to log.
  Alternative considered: a typed error exposing the part as a field. Deferred until a caller
  needs the part programmatically (the HTTP change); adding it later is backward compatible as
  long as it still wraps the sentinel.

### D4. Parsing

`ParseResourceURN`:
1. If `text` does not start with `urn:gac:` (byte-exact, lowercase), fail on `prefix`.
2. Split the rest with `strings.SplitN(rest, ":", 3)`.
3. Missing segments fail on the first missing element (`urn:gac:acme:document` → `id`).
4. Delegate to `NewResourceURN`. An extra segment ends up inside the id (`42:extra`), which fails
   the character rule and names `id`.

Sharing `NewResourceURN` keeps one set of part rules for both entry points.

### D5. Resource entity and the zero URN

```go
type Resource struct { urn ResourceURN }

func NewResource(urn ResourceURN) (*Resource, error)
func (r *Resource) URN() ResourceURN
```

- Go lets code outside the package write `domain.ResourceURN{}`, a value no constructor returns.
  `NewResource` rejects it with an error wrapping `ErrInvalidResourceURN`, so a resource never
  holds an invalid identity. The check is `urn == ResourceURN{}`, which is exact because a
  constructed URN has three non-empty parts.
- No exported `IsZero` yet: nothing outside the package needs it.
- No `Resource` mutators: there is no state to change until attributes arrive. Identity is the
  URN; two `*Resource` values describe the same resource when `a.URN() == b.URN()`.

## Risks / Trade-offs

- [The 64-character limit and character set become part of the API contract once resources are
  stored and exposed] → They are fixed in the spec now; widening them later is compatible,
  narrowing is not.
- [Error part is only in the message text] → Fine for unit tests and logs; the HTTP change can
  add a typed error wrapping the same sentinel (D3).
- [Strict lowercase `urn:gac:` prefix differs from RFC 8141, where the `urn` scheme and namespace
  identifier are case-insensitive] → gac only accepts its own canonical form; this keeps one text
  per URN. Revisit if external systems send mixed-case prefixes.
