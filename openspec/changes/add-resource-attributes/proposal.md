# Proposal

## Why

gac is moving towards role-centric attribute-based access control: future policies will grant
access depending on facts about a resource (its team, its classification, its tags). Resources
today have only an identity. This change gives them typed attributes in the domain and stores them,
so that the API change (`add-resource-attributes-api`) and, later, the policy engine can build on
them. Values are typed rather than plain strings because a policy that compares `"10" < "9"` as
text, or parses the same value two ways, makes wrong decisions silently.

## What Changes

- A resource can have attributes: named, typed values. Kinds: `string`, `long` (an integer from
  -(2^53-1) to 2^53-1), `boolean`, `set` (distinct values of one scalar kind) and `record` (named
  values of any kind, nested at most 32 levels deep).
- Attribute names are 1 to 64 characters, start with an ASCII letter, then letters, digits and
  `_`; they are case-sensitive and never normalized. Record field names follow the same rule.
- No limit on the number of attributes of a resource, the size of a value or the elements of a
  set: how big attributes get is up to whoever designs the resources. The depth of a record is
  limited, because the JSON parser and PostgreSQL already stop at a depth of their own, and the
  size of a request does not bound the depth.
- An attribute value has a JSON form, from which its kind is inferred (`"a"` string, `42` long,
  `true` boolean, `[...]` set, `{...}` record). `null`, numbers that are not integer literals and
  duplicate field names are rejected.
- The attributes of a resource are their own aggregate, separate from the resource: they are read
  as a whole and changed by a set of changes (set or remove attributes) applied all at once or not
  at all, and never lost by concurrent changes.
- Attributes are stored in a new `resource_attributes` table, one row per attribute, and are deleted
  with their resource.

Not in this change: HTTP endpoints and use cases (`add-resource-attributes-api`); a schema of
expected attributes per resource type; kinds such as decimal or datetime; searching resources by
attribute; the policy engine.

## Capabilities

### New Capabilities

- `resource-attributes`: attributes of resources: value kinds and their JSON form, name rules,
  reading the attributes of a resource, applying changes atomically, and how they are
  stored and deleted.

### Modified Capabilities

None. Deleting a resource keeps its existing requirement in `resources`; that its attributes go with
it is stated in `resource-attributes`.

## Impact

- New code in `internal/authz/domain`: attribute names, values and their JSON form, the
  `ResourceAttributes` aggregate and its repository port.
- New code in `internal/authz/infra/postgres`: the attribute repository and its adapter tests.
- Database: new migration `00003_create_resource_attributes.sql` (new table, foreign key to
  `resources` with `ON DELETE CASCADE`).
- No API change, no wiring in `cmd/gac`, no new dependency, no configuration change.
