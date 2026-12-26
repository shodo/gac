# Proposal

## Why

`add-resource-attributes` gives resources typed attributes in the domain and the database, but
applications cannot reach them. They need to read the attributes of a resource and change several
of them at once: an owner change that also moves the team must never be visible half done, because
a policy evaluated in between would decide on facts nobody intended.

## What Changes

- Add `GET /api/v1/resources/{tenant}/{type}/{id}/attributes`: answers `200` with the attributes
  of the resource as a JSON object, `{}` when it has none; `404 {"error":"resource not found"}`;
  `400 {"error":"invalid resource URN"}`.
- Add `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` whose body is a JSON
  object of attribute changes: each member sets an attribute to a value, replacing the previous one
  as a whole (records included), or removes it with `null`. This resembles JSON Merge Patch
  (RFC 7396) but is not it: records are not merged field by field. All changes are
  applied at once or none is. Answers `200` with the attributes after the change. Errors:
  `400 {"error":"invalid attribute name"}`, `400 {"error":"invalid attribute value"}`,
  `400 {"error":"invalid request body"}`, `413 {"error":"request body too large"}` (over 64 KiB),
  and the `404` and invalid-URN `400` of `GET`.
- The attributes path accepts `GET`, `HEAD` and `PATCH`; other methods answer `405` with
  `Allow: GET, HEAD, PATCH`.
- The new endpoints are open to every caller and report unexpected failures as
  `500 {"error":"internal error"}`, like the other resource endpoints.
- The resource representation, listing, creation and deletion do not change: attributes are not part
  of the resource's JSON, and `POST` takes no attributes.
- Add the use cases `GetResourceAttributes` and `UpdateResourceAttributes`, an attributes handler in
  `internal/authz/http`, and wire them in `cmd/gac`.

Not in this change: setting attributes when creating a resource; reading attributes together with
resources (`?include=attributes`); conditional updates (`If-Match`); a per-attribute endpoint;
relations, the planned way to model a resource linked to many others, which attributes are not meant
for; a limit on the total size of a resource's attributes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `resource-api`: adds getting and changing the attributes of a resource over HTTP, with their
  representation and errors; adds the attributes path to the accepted methods; extends "open to
  every caller" and "unexpected failures hide their cause" to it.

## Impact

- Builds on `add-resource-attributes` (#57): domain types, repository and migration.
- New code: `internal/authz/app` (two use cases), `internal/authz/http` (attributes handler, patch
  body decoding), their unit tests, service tests in `service-tests/`.
- `cmd/gac`: builds the attributes repository, the two use cases and the handler.
- `README.md`: documents the attributes endpoints.
- Public API: two new endpoints under `/api/v1/resources/{tenant}/{type}/{id}/attributes`; existing
  endpoints unchanged.
- No migration, no new dependency, no configuration change.
