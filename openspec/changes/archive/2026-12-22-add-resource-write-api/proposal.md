# Proposal

## Why

Applications can read gac's resources over HTTP but cannot register or remove them: the domain
and the PostgreSQL adapter already add and delete resources, yet only direct SQL can reach them.
Applications need to tell gac which resources exist before access rules can be attached to them,
and the read API already set the representation and error format the write endpoints can reuse.

## What Changes

- Add `POST /api/v1/resources`: creates a resource from a JSON body `{"tenant","type","id"}` and
  answers `201` with the resource representation and a `Location` header pointing at the get
  endpoint; `409 {"error":"resource already exists"}` when the URN is stored;
  `400 {"error":"invalid resource URN"}` when a part is missing or not a valid URN part;
  `400 {"error":"invalid request body"}` when the body is not a JSON object of string fields
  `tenant`, `type` and `id`; `413 {"error":"request body too large"}` above a size limit.
- Add `DELETE /api/v1/resources/{tenant}/{type}/{id}`: deletes the resource and answers `204`
  with no body; `404 {"error":"resource not found"}` when none is stored;
  `400 {"error":"invalid resource URN"}` when a part is not a valid URN part.
- **BREAKING** (for the method rules only; gac has never been released): the list path now accepts
  `GET`, `HEAD` and `POST`, and the resource path `GET`, `HEAD` and `DELETE`. Other methods still
  answer `405 {"error":"method not allowed"}`, with an `Allow` header naming the methods of that
  path.
- The new endpoints are open to every caller, like the read endpoints, and report unexpected
  failures as `500 {"error":"internal error"}` without exposing the cause.
- Add the use cases `AddResource` and `DeleteResource` in `internal/authz/app`, an "already
  exists" error kind, the two routes in the resource handler, and wire them in `cmd/gac`.

Not in this change: replacing or renaming a resource (`PUT`, `PATCH`); creating or deleting many
resources in one request; resource attributes; authentication and authorization of callers;
cascading deletes (nothing references resources yet).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `resource-api`: adds creating a resource (`POST /api/v1/resources`) and deleting one
  (`DELETE /api/v1/resources/{tenant}/{type}/{id}`), with their responses and errors; changes the
  accepted methods of each path and their `Allow` header; extends "open to every caller" and
  "unexpected failures hide their cause" to the new endpoints.

The `resources` capability is unchanged: adding a resource, rejecting a stored URN and deleting by
URN are already specified there.

## Impact

- New code: `internal/authz/app` (`AddResource`, `DeleteResource`, `KindAlreadyExists`),
  `internal/authz/http` (create and delete routes, body decoding, per-path `Allow` values), their
  unit tests, service tests in `service-tests/`.
- `cmd/gac`: builds the two new use cases and passes them to the resource handler.
- `service-tests/`: the harness gains a request with a body; tests that inserted resources with SQL
  create them through `POST` now that a business endpoint exists; the `405` test moves to methods
  that are still rejected.
- `README.md`: the "Resource endpoints" section documents the new endpoints.
- Database: no migration; the existing `Add` and `Delete` of the PostgreSQL adapter are used as
  they are.
- No new dependency, no configuration change.
