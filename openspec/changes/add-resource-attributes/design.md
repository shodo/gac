# Design

## Context

- `internal/authz/domain` has `ResourceURN`, `Resource` (identity only), the `ResourceRepository`
  port and the sentinels `ErrInvalidResourceURN`, `ErrResourceNotFound`, `ErrResourceAlreadyExists`.
- `resources` (migration `00002`) has the surrogate key `id` (UUIDv7) and the URN parts as
  `varchar(64) COLLATE "C"` under `resources_urn_key`. The adapter rebuilds every row it reads
  through the domain constructors and reports an invalid stored row as "other failure".
- Adapter tests (`*_db_test.go`, `servicetest` tag) create a migrated database per test. Migrations
  are numbered and embedded; the migration service tests read the shipped versions dynamically, so a
  new migration needs no test change.
- This change has no endpoint and no use case: they come with `add-resource-attributes-api`, which
  is planned in its own branch and implemented after this change is merged.

Requirements are in `specs/resource-attributes/spec.md`; motivation in `proposal.md`.

## Goals / Non-Goals

**Goals:**
- Value types a policy engine can compare without parsing: one kind per value, fixed when the value
  is built.
- One place that turns JSON into values (`ParseAttributeValue`), used by the HTTP layer and by the
  PostgreSQL adapter alike, so both apply exactly the same rules.
- Atomic changes to the attributes of a resource, safe under concurrency.

**Non-Goals:**
- A schema of expected attributes per resource type, or required attributes.
- Querying resources by attribute value (no GIN index yet).
- History or audit of attribute changes.

## Decisions

### D1. Attribute names

`internal/authz/domain/attribute_name.go`: `AttributeName` value object (unexported `name string`),
`NewAttributeName(name string) (AttributeName, error)`, `String()`. The rule is a regular expression
constant `^[A-Za-z][A-Za-z0-9_]*$` and a 1–64 length check, wrapping the new sentinel
`ErrInvalidAttributeName`.

- Identifier-shaped (unlike URN parts, which allow `-` and not `_`) so that future policies can
  write `resource.costCenter` without quoting.
- Case-sensitive and never normalized, like URN parts: the client uses the exact name. Lowercasing on
  input was considered and rejected: what a client writes would differ from what it reads, two keys
  of one request could collide, and policy languages compare identifiers case-sensitively.

### D2. Attribute values

`internal/authz/domain/attribute_value.go`: one immutable struct with a kind, rather than one type
per kind.

```go
type AttributeKind int
const ( KindString AttributeKind = iota + 1; KindLong; KindBoolean; KindSet; KindRecord )
func (k AttributeKind) String() string // "string", "long", "boolean", "set", "record"

type AttributeValue struct { kind AttributeKind; text string; long int64; boolean bool;
                             elements []AttributeValue; fields map[AttributeName]AttributeValue }

func NewStringValue(text string) (AttributeValue, error)   // valid UTF-8, no U+0000
func NewLongValue(n int64) (AttributeValue, error)         // |n| <= maxSafeLong
func NewBooleanValue(b bool) AttributeValue
func NewSetValue(elements ...AttributeValue) (AttributeValue, error)
func NewRecordValue(fields map[AttributeName]AttributeValue) (AttributeValue, error)

func (v AttributeValue) Kind() AttributeKind
func (v AttributeValue) Text() (string, bool)     // false unless KindString
func (v AttributeValue) Long() (int64, bool)
func (v AttributeValue) Boolean() (bool, bool)
func (v AttributeValue) Elements() []AttributeValue                 // sorted copy; nil unless KindSet
func (v AttributeValue) Fields() map[AttributeName]AttributeValue   // copy; nil unless KindRecord
func (v AttributeValue) Equal(other AttributeValue) bool
```

- Constants next to the code: `maxSafeLong = 1<<53 - 1`, `maxSetElements = 100`,
  `maxRecordDepth = 4`, `maxValueBytes = 4096`. Every rule failure wraps `ErrInvalidAttributeValue`.
- `NewSetValue` checks that elements are scalars of one kind, distinct and at most 100, then stores
  them sorted (D3 order), so equality and the JSON form need no further sorting.
- `NewRecordValue` copies the map and checks the depth: a record holding records nests one level
  deeper. Field names are already valid, being `AttributeName`s.
- Every constructor of a set or record checks the size of the result's JSON form (D3), so a value
  that exists is never over 4096 bytes; scalars check it too (a long string).
- Why one struct: the kinds are few and fixed, equality and the JSON form are written once, and the
  zero value (kind 0) is recognisably invalid, as `ResourceURN{}` is. Alternative: a sealed interface
  with one type per kind, which the future engine would `switch` on; rejected for now because it
  spreads equality and encoding over five types for no gain until the engine exists. The accessors
  returning `(value, ok)` keep a kind mismatch explicit for callers.
- `long` is capped at ±(2^53-1) so that every JSON client, JavaScript included, reads it exactly.

### D3. JSON form

`internal/authz/domain/attribute_json.go`:

```go
func ParseAttributeValue(data []byte) (AttributeValue, error)
func (v AttributeValue) MarshalJSON() ([]byte, error)   // canonical form
```

- Parsing reads tokens with `json.Decoder` and `UseNumber()`, building values recursively through
  the D2 constructors:
  - `json.Delim('[')` → set; `json.Delim('{')` → record, tracking field names to reject a
    duplicate (`encoding/json` alone keeps the last one silently) and the depth;
  - `json.Number` → long only if the literal matches `^-?(0|[1-9][0-9]*)$` and fits `ParseInt`; a
    fraction or exponent (`3.0`, `3e0`) is rejected rather than converted, so that a future
    `decimal` kind cannot change what an accepted text means;
  - `string` → string, `bool` → boolean, `nil` (`null`) → rejected;
  - after the value, the next token must be `io.EOF` (`1 2` is rejected).
- `utf8.Valid(data)` is checked before decoding: `encoding/json` replaces invalid UTF-8 with
  U+FFFD instead of failing, which would store something the client never sent.
- `MarshalJSON` writes compact JSON: set elements in their stored order (strings byte by byte, longs
  numerically, `false` before `true`), record fields sorted by name byte by byte, strings through
  `json.Marshal` of the Go string. The size limit applies to this form, not to the input text, so
  insignificant whitespace in a request never makes a value too big.
- Why in the domain: JSON is the attribute values' text form, as `urn:gac:…` is the URN's, and both
  the HTTP layer and the PostgreSQL adapter (which stores `jsonb`) must read it with the same rules.
  `encoding/json` and `unicode/utf8` are standard library, so the domain stays dependency-free.

### D4. The `ResourceAttributes` aggregate

`internal/authz/domain/resource_attributes.go`:

```go
const maxAttributesPerResource = 100

type ResourceAttributes struct { urn ResourceURN; values map[AttributeName]AttributeValue }
func NewResourceAttributes(urn ResourceURN, values map[AttributeName]AttributeValue) (*ResourceAttributes, error)
func (a *ResourceAttributes) URN() ResourceURN
func (a *ResourceAttributes) Names() []AttributeName                 // sorted
func (a *ResourceAttributes) Value(name AttributeName) (AttributeValue, bool)
func (a *ResourceAttributes) Apply(changes AttributeChanges) error   // all or nothing

type AttributeChange struct { name AttributeName; value AttributeValue; remove bool }
func SetAttribute(name AttributeName, value AttributeValue) AttributeChange
func RemoveAttribute(name AttributeName) AttributeChange

type AttributeChanges struct { changes []AttributeChange }
func NewAttributeChanges(changes ...AttributeChange) (AttributeChanges, error) // a name twice → ErrInvalidAttributeName
```

- A separate aggregate from `Resource`: the resource's invariant is its identity, the attributes'
  invariants (at most 100, atomic changes) concern only the set of attributes. Each has its own
  repository; the database keeps them consistent (D6).
- `Apply` builds the new map on a copy, checks the count, and only then replaces the map: a failing
  set of changes leaves the aggregate unchanged. The count is checked on the result, so removing one
  and adding one at the limit succeeds. Too many → new sentinel `ErrTooManyAttributes`.
- `NewResourceAttributes` rejects a zero URN (`ErrInvalidResourceURN`), a zero value and more than
  100 values, so a loaded aggregate is always valid.
- `AttributeChanges` rejects naming an attribute twice because the outcome would depend on order.
- `SetAttribute` with a zero `AttributeValue` is rejected by `Apply` (`ErrInvalidAttributeValue`):
  outside the package a zero value can be written as a literal.

### D5. Repository port

`internal/authz/domain/resource_attributes_repository.go`:

```go
// ResourceAttributesRepository stores the attributes of resources.
type ResourceAttributesRepository interface {
    Get(ctx context.Context, urn ResourceURN) (*ResourceAttributes, error)
    Update(ctx context.Context, urn ResourceURN, change func(*ResourceAttributes) error) error
}
```

- `Get` and `Update` fail with `ErrResourceNotFound` when no resource has the URN, and with
  `ErrInvalidResourceURN` for a zero URN, like `ResourceRepository`.
- `Update` loads the attributes under a lock on the resource, calls `change` (the caller applies
  `AttributeChanges` there, so the 100-attribute rule stays in the aggregate), and writes the result
  in the same transaction. An error from `change` is returned unchanged (still matching its
  sentinel) and nothing is written.
- Why a callback rather than `Save(*ResourceAttributes)`: a separate load and save lets two
  concurrent changes both read the old set and the second overwrite the first ("Concurrent changes
  to different attributes both survive" would fail), and lets two concurrent adds each see 99
  attributes. Alternative: an optimistic `version` column with a retry; rejected because it needs a
  version on `resources` or a new table, and a retry loop, for a contention that per-resource locks
  handle simply.

### D6. Schema

New migration `migrations/00003_create_resource_attributes.sql`:

```sql
-- +goose Up
CREATE TABLE resource_attributes (
    id          uuid NOT NULL DEFAULT uuidv7(),
    resource_id uuid NOT NULL,
    name        varchar(64) COLLATE "C" NOT NULL,
    kind        varchar(16) NOT NULL,
    value       jsonb NOT NULL,
    CONSTRAINT resource_attributes_pkey PRIMARY KEY (id),
    CONSTRAINT resource_attributes_resource_fkey FOREIGN KEY (resource_id)
        REFERENCES resources (id) ON DELETE CASCADE,
    CONSTRAINT resource_attributes_name_key UNIQUE (resource_id, name),
    CONSTRAINT resource_attributes_name_valid CHECK (name ~ '^[A-Za-z][A-Za-z0-9_]*$'),
    CONSTRAINT resource_attributes_kind_matches_value CHECK (
        (kind = 'string'  AND jsonb_typeof(value) = 'string')  OR
        (kind = 'long'    AND jsonb_typeof(value) = 'number')  OR
        (kind = 'boolean' AND jsonb_typeof(value) = 'boolean') OR
        (kind = 'set'     AND jsonb_typeof(value) = 'array')   OR
        (kind = 'record'  AND jsonb_typeof(value) = 'object'))
);

-- +goose Down
DROP TABLE resource_attributes;
```

- One row per top-level attribute; a record is one row, its nested fields stay in `value`.
- `resource_id` references the internal key of `resources`; like every `id`, it never leaves the
  adapter. `ON DELETE CASCADE` makes deleting a resource delete its attributes in the same statement,
  so `ResourceRepository.Delete` does not change.
- `resource_attributes_name_key` also serves every lookup by resource (its first column) and the
  cascade.
- The `kind` column is stored although JSON shows the kind today: kinds that JSON cannot tell apart
  (a future `datetime` is a JSON string) will need it, and the check keeps a direct write from
  storing a value whose kind the adapter would misread.
- Limits on count, size, set elements and depth are domain rules only: expressing them in `CHECK`s
  would duplicate the parser in SQL. A row that breaks them is reported by the adapter as "other
  failure" when read (D7).
- `jsonb` does not keep key order or duplicates and stores numbers as `numeric`: the adapter
  re-parses every value through `ParseAttributeValue`, which restores the canonical form, and longs
  within ±(2^53-1) round-trip exactly.

### D7. PostgreSQL adapter

`internal/authz/infra/postgres/resource_attributes_repository.go`, `ResourceAttributesRepository`
on the pool, with a compile-time check against the port. All SQL text is constant.

```sql
-- getResourceAttributesSQL: one query; no row = no resource, one row with NULL name = no attributes
SELECT a.name, a.kind, a.value
FROM resources r
LEFT JOIN resource_attributes a ON a.resource_id = r.id
WHERE r.urn_tenant = $1 AND r.urn_type = $2 AND r.urn_id = $3

-- lockResourceSQL (Update, in a transaction)
SELECT id FROM resources WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3 FOR UPDATE

-- listAttributesByResourceSQL
SELECT name, kind, value FROM resource_attributes WHERE resource_id = $1

-- upsertAttributeSQL
INSERT INTO resource_attributes (resource_id, name, kind, value) VALUES ($1, $2, $3, $4)
ON CONFLICT (resource_id, name) DO UPDATE SET kind = EXCLUDED.kind, value = EXCLUDED.value

-- deleteAttributeSQL
DELETE FROM resource_attributes WHERE resource_id = $1 AND name = $2
```

- `Update`: begin (`READ COMMITTED`), lock the resource row (no row → `ErrResourceNotFound`), load
  its attributes, build the aggregate, call `change`, then compare old and new: delete removed
  names, upsert new or changed ones, commit. `FOR UPDATE` serialises changes to one resource while
  reads (`Get`) and changes to other resources proceed; it also makes a concurrent delete of the
  resource wait for the commit.
- Every row read is rebuilt with `NewAttributeName` and `ParseAttributeValue`, and its `kind`
  compared with the parsed kind; a failure is "other failure" (not wrapping a domain sentinel), as
  for stored resources.
- Values are written as their canonical JSON (`MarshalJSON`) and the kind as `Kind().String()`.
- Database errors are wrapped with context (`updating attributes of %s: %w`), matching no sentinel.

### D8. Tests

Each scenario at the lowest level that can verify it, named after it:

- **Domain unit tests**: `attribute_name_test.go` (the three name scenarios);
  `attribute_value_test.go` (scalars, sets, records, size: every scenario of those requirements);
  `attribute_json_test.go` (parsing and JSON form scenarios, including round trip for each kind and
  invalid UTF-8 given as raw bytes); `resource_attributes_test.go` ("Several attributes change at
  once", "Removing an attribute", "Too many attributes are rejected and nothing changes", "Setting
  and removing in one set of changes counts the result", "Name changed twice is rejected", the
  zero-URN and zero-value guards, `Names()` sorted); the table of "Errors are not mixed" for the
  domain rows (each error matches its sentinel and no other).
- **Adapter tests** (`resource_attributes_repository_db_test.go`): "New resource has no
  attributes", "Attributes of an unknown resource are not found", "Changing the attributes of an
  unknown resource is not found", a set-then-get round trip of every kind, "Concurrent changes to
  different attributes both survive" and "Concurrent changes cannot exceed the limit" (two
  goroutines; a barrier inside `change` holds the first transaction until the second has started),
  an error returned by `change` writes nothing, "Re-added resource has no attributes", the four
  "Database refuses …" scenarios, a stored row with a mismatched kind or an over-limit value read
  as "other failure", and "Database failure is not reported as a domain error" (closed pool). The
  zero-URN guards are unit tests with an unused pool.
- No service test: nothing in this change is reachable from outside gac. The migration service tests
  already check that every shipped migration is applied.

## Risks / Trade-offs

- [A resource exists without attributes between its creation and the first change of its
  attributes, and after a change that removes one] → Safe under the planned policy model, which the
  engine change must respect: policies are allow-only with default deny; reading an attribute a
  resource does not have is an evaluation error; an expression that ends in an error does not grant
  access (an `||` branch that is true on its own still grants), and other permissions still grant.
  A missing attribute is never treated as `null`.
- [`FOR UPDATE` serialises changes to one resource] → Changes are short transactions on one row;
  contention only arises when many clients change the same resource at once.
- [Limits enforced only in the domain] → The adapter refuses to load a row that breaks them, so a bad
  direct write shows up as errors, not wrong decisions. The `CHECK`s cover what SQL expresses simply.
- [The numeric limits (100 attributes, 4096 bytes, 100 elements, depth 4) are first guesses] → They
  are named constants; raising them later is backward compatible, lowering them is not.
- [No index on attribute values] → Not needed until resources are searched by attribute; a GIN index
  on `value` can be added by a later migration.

## Migration Plan

Migration `00003` creates an empty table on the next start; it touches no existing row. Rolling back
the code leaves the table unused; its Down migration drops it. No configuration change.
