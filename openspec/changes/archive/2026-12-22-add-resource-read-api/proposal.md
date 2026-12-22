# Proposal

## Why

gac can store resources but nobody outside the process can see them: the repository is not wired
into `cmd/gac` and there is no endpoint. Applications that rely on gac need to read which
resources it knows, one at a time and as a whole. Read-only endpoints come first because they are
safe to open before authentication exists and they give the later write endpoints a response
format to share.

## What Changes

- Add `GET /api/v1/resources/{tenant}/{type}/{id}`: returns the resource with that URN, `404` when
  none is stored, `400` when a part is not a valid URN part.
- Add `GET /api/v1/resources`: lists stored resources in URN order, one numbered page at a time
  (`page` and `page_size` query parameters), with the total number of resources, so a paginated,
  numbered data table can use it directly. No filters.
- Both endpoints accept only `GET` and `HEAD`, answer JSON, and report failures with a JSON error
  body that never exposes internal details (`500` for anything unexpected, such as an unreachable
  database).
- Both endpoints are open to every caller: no authentication or authorization yet.
- Extend the resource repository port with a paged listing in URN order, and implement it in the
  PostgreSQL adapter.
- Add the use cases `GetResource` and `ListResources` in `internal/authz/app`, an HTTP handler in
  `internal/authz/http`, and wire repository, use cases and handler in `cmd/gac`.

Not in this change: adding, replacing or deleting resources over HTTP; filters or search;
authentication and authorization of callers; sorting by anything but the URN; resource
attributes.

## Capabilities

### New Capabilities

- `resource-api`: the public HTTP API on resources: getting one resource by its URN parts and
  listing resources page by page, the JSON representation of a resource, error responses and
  accepted methods.

### Modified Capabilities

- `resources`: adds the URN order and listing stored resources in numbered pages, with the total
  count.

## Impact

- New code: `internal/authz/app` (the `GetResource` and `ListResources` use cases), `internal/authz/http` (handler and its
  unit tests), the page types and `List` method in `internal/authz/domain`, `List` in
  `internal/authz/infra/postgres` with its adapter tests, service tests in `service-tests/`.
- `cmd/gac`: builds the resource repository, the two use cases and the handler on the
  existing pool and mux.
- Public API: two new endpoints under `/api/v1/resources`. Existing health endpoints unchanged.
- Database: no migration. Listing and counting use the existing unique index on
  `(urn_tenant, urn_type, urn_id)`, whose columns already use `COLLATE "C"`.
- No new dependency, no configuration change.
