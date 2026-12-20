# Proposal

## Why

gac authorizes users on resources, but it has no notion of a resource yet. Before resources can be
stored, exposed over HTTP or checked by authorization rules, the domain needs a precise, validated
way to name one. Defining that identity now, in the domain layer alone, gives the later
persistence, API and authorization changes one shared ubiquitous term to build on.

## What Changes

- Add the `authz` bounded context with its domain package `internal/authz/domain`.
- Add the **resource URN**: the identity of a resource, made of the triple (tenant, type, id), with
  the canonical text form `urn:gac:<tenant>:<type>:<id>`.
  - Each part is 1–64 characters long and contains only ASCII letters, digits and hyphens.
    Parts are case-sensitive.
  - A resource URN can be built from its three parts or parsed from its text form. Both reject
    invalid input with an error that names the offending part.
  - A resource URN is immutable, compared by value, and formats back to its canonical text form.
- Add the **resource** entity, identified by its resource URN. It carries no other state yet;
  attributes come in a later change.
- Tenants and types are free values: gac keeps no registry of known tenants or types.

Not in this change: persistence and migrations, the HTTP API
(`PUT/GET/DELETE /api/v1/resources/{tenant}/{type}/{id}`), resource attributes, authorization
checks, authentication.

## Capabilities

### New Capabilities

- `resources`: the resources gac authorizes users on: how a resource is identified (its URN, its
  parts and their text form) and, in later changes, its attributes, storage and API.

### Modified Capabilities

None.

## Impact

- New code: `internal/authz/domain` (resource URN value object, resource entity) and its unit tests.
- No change to the HTTP API, the database schema, the configuration, the Docker image or the
  service tests.
- No new dependency: the domain uses the Go standard library only.
