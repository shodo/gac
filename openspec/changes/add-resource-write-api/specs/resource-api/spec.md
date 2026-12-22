# Spec Delta

## ADDED Requirements

### Requirement: Creating a resource over HTTP
gac SHALL answer `POST /api/v1/resources` whose body is a JSON object with the string fields
`tenant`, `type` and `id` by storing the resource with that URN and answering status `201`, the
header `Content-Type: application/json`, a `Location` header holding the resource's get path, and
the resource representation. The request's `Content-Type` SHALL NOT be checked.

#### Scenario: Resource is created
- **GIVEN** no resource with the URN `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"document","id":"42"}`
- **THEN** gac answers `201` with `Content-Type: application/json`, the header
  `Location: /api/v1/resources/acme/document/42` and the body
  `{"urn":"urn:gac:acme:document:42","tenant":"acme","type":"document","id":"42"}`

#### Scenario: Created resource can be read back
- **GIVEN** a client created the resource with tenant `acme`, type `document` and id `42`
- **WHEN** a client sends `GET` to the `Location` of the creation response, and
  `GET /api/v1/resources`
- **THEN** gac answers `200` with that resource's representation, and lists it with
  `total_count` `1`

#### Scenario: Parts differing only in case create distinct resources
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"Document","id":"42"}`
- **THEN** gac answers `201`, and both resources can be got by their own path

### Requirement: Creating a resource that already exists
gac SHALL answer `POST /api/v1/resources` with status `409` and the JSON body
`{"error":"resource already exists"}` when a resource with the requested URN is already stored,
and SHALL leave the stored resource unchanged.

#### Scenario: Stored URN is a conflict
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"document","id":"42"}`
- **THEN** gac answers `409` with `Content-Type: application/json` and the body
  `{"error":"resource already exists"}`
- **AND** `GET /api/v1/resources` still lists that resource once, with `total_count` `1`

### Requirement: Creating a resource with an invalid URN part
gac SHALL answer `POST /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid resource URN"}` when the body is well formed but `tenant`, `type` or `id` is
missing, `null` or not a valid resource URN part. The body SHALL NOT echo the rejected value, and
nothing SHALL be stored.

#### Scenario: Forbidden character in a created part is rejected
- **WHEN** a client sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"my_doc","id":"42"}`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid resource URN"}`

#### Scenario: Missing or null part is rejected
- **WHEN** a client sends `POST /api/v1/resources` with the body `{"tenant":"acme","type":"document"}`,
  `{"tenant":"acme","type":"document","id":""}` or `{"tenant":"acme","type":"document","id":null}`
- **THEN** gac answers `400` with the body `{"error":"invalid resource URN"}`

#### Scenario: Created part longer than 64 characters is rejected
- **WHEN** a client sends `POST /api/v1/resources` with a tenant of 65 characters, type `document`
  and id `42`
- **THEN** gac answers `400` with the body `{"error":"invalid resource URN"}`
- **AND** `GET /api/v1/resources` answers `total_count` `0`

### Requirement: Creating a resource with a malformed body
gac SHALL answer `POST /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid request body"}` when the body is empty, is not valid JSON, is not a single JSON
object, has a field other than `tenant`, `type` and `id`, or has one of those fields with a value
that is neither a string nor `null`. Nothing SHALL be stored.

#### Scenario: Malformed body is rejected
- **WHEN** a client sends `POST /api/v1/resources` with an empty body, or with the body `{`,
  `[]`, `"acme"`, `{"tenant":"acme","type":"document","id":42}`,
  `{"tenant":"acme","type":"document","id":"42","owner":"bob"}` or
  `{"tenant":"acme","type":"document","id":"42"}{}`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid request body"}`

### Requirement: Creating a resource with a body too large
gac SHALL answer `POST /api/v1/resources` with status `413` and the JSON body
`{"error":"request body too large"}` when the body is larger than 4096 bytes, without storing
anything.

#### Scenario: Oversized body is rejected
- **WHEN** a client sends `POST /api/v1/resources` with a body of 4097 bytes
- **THEN** gac answers `413` with `Content-Type: application/json` and the body
  `{"error":"request body too large"}`

#### Scenario: Body at the limit is accepted
- **WHEN** a client sends `POST /api/v1/resources` with a valid body padded with spaces to exactly
  4096 bytes
- **THEN** gac answers `201`

### Requirement: Deleting a resource over HTTP
gac SHALL answer `DELETE /api/v1/resources/{tenant}/{type}/{id}` by deleting the stored resource
whose URN has those tenant, type and id, and only that resource, and answering status `204` with
no body. Path segments SHALL be percent-decoded before the URN parts are validated. A request body
SHALL be ignored.

#### Scenario: Resource is deleted
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** a client sends `DELETE /api/v1/resources/acme/document/1`
- **THEN** gac answers `204` with an empty body
- **AND** `GET /api/v1/resources/acme/document/1` answers `404`
- **AND** `GET /api/v1/resources/acme/document/2` still answers `200`

#### Scenario: Deleted resource can be created again
- **GIVEN** a client created and then deleted the resource `urn:gac:acme:document:42`
- **WHEN** a client sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"document","id":"42"}`
- **THEN** gac answers `201`

### Requirement: Deleting an unknown resource over HTTP
gac SHALL answer `DELETE /api/v1/resources/{tenant}/{type}/{id}` with status `404` and the JSON
body `{"error":"resource not found"}` when the URN parts are valid but no resource with that URN is
stored.

#### Scenario: Deleting an unknown resource is not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** a client sends `DELETE /api/v1/resources/acme/document/404`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"resource not found"}`

#### Scenario: Deleting twice is not found the second time
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `DELETE /api/v1/resources/acme/document/42` twice
- **THEN** gac answers `204` to the first and `404` with the body `{"error":"resource not found"}`
  to the second

### Requirement: Deleting a resource with an invalid URN part
gac SHALL answer `DELETE /api/v1/resources/{tenant}/{type}/{id}` with status `400` and the JSON
body `{"error":"invalid resource URN"}` when the decoded tenant, type or id is not a valid resource
URN part. The body SHALL NOT echo the rejected value.

#### Scenario: Forbidden character in a deleted part is rejected
- **WHEN** a client sends `DELETE /api/v1/resources/acme/my_doc/42` or
  `DELETE /api/v1/resources/acme/my%3Adoc/42`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid resource URN"}`

### Requirement: Accepted methods on resource endpoints
`/api/v1/resources` SHALL accept `GET`, `HEAD` and `POST`, and
`/api/v1/resources/{tenant}/{type}/{id}` SHALL accept `GET`, `HEAD` and `DELETE`. Any other method
SHALL be answered with status `405`, the JSON body `{"error":"method not allowed"}` and an `Allow`
header listing that path's methods: `GET, HEAD, POST` for the list path, `GET, HEAD, DELETE` for a
resource path.

#### Scenario: Other method on the list path is rejected
- **WHEN** a client sends `PUT /api/v1/resources` or `DELETE /api/v1/resources`
- **THEN** gac answers `405` with the header `Allow: GET, HEAD, POST`,
  `Content-Type: application/json` and the body `{"error":"method not allowed"}`

#### Scenario: Other method on a resource path is rejected
- **WHEN** a client sends `PUT /api/v1/resources/acme/document/42`,
  `PATCH /api/v1/resources/acme/document/42` or `POST /api/v1/resources/acme/document/42`
- **THEN** gac answers `405` with the header `Allow: GET, HEAD, DELETE`,
  `Content-Type: application/json` and the body `{"error":"method not allowed"}`

## MODIFIED Requirements

### Requirement: Resource endpoints are open to every caller
gac SHALL serve the resource endpoints to any caller, without requiring credentials, and SHALL
ignore any credentials sent.

#### Scenario: Request without credentials succeeds
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client without any `Authorization` header sends `GET /api/v1/resources/acme/document/42`
  and `GET /api/v1/resources`
- **THEN** gac answers `200` to both

#### Scenario: Writes without credentials succeed
- **GIVEN** no resource is stored
- **WHEN** a client without any `Authorization` header sends `POST /api/v1/resources` with the body
  `{"tenant":"acme","type":"document","id":"42"}`, then
  `DELETE /api/v1/resources/acme/document/42`
- **THEN** gac answers `201` to the first and `204` to the second

### Requirement: Unexpected failures hide their cause
When getting, listing, creating or deleting resources fails for any reason other than those above,
such as an unreachable database, gac SHALL answer status `500` with the JSON body
`{"error":"internal error"}`, SHALL NOT expose the cause in the response, and SHALL log the cause.

#### Scenario: Database failure is reported as an internal error
- **GIVEN** gac is running and its database cannot be reached
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42`, `GET /api/v1/resources`,
  `POST /api/v1/resources` with the body `{"tenant":"acme","type":"document","id":"42"}` or
  `DELETE /api/v1/resources/acme/document/42`
- **THEN** gac answers `500` with `Content-Type: application/json` and the body
  `{"error":"internal error"}`
- **AND** gac logs an error about the failed request

## REMOVED Requirements

### Requirement: Resource endpoints accept only GET
**Reason**: The resource endpoints now also create (`POST` on the list path) and delete (`DELETE`
on a resource path), so each path accepts its own set of methods.
**Migration**: Replaced by "Accepted methods on resource endpoints". Clients that relied on `POST
/api/v1/resources` or `DELETE /api/v1/resources/{tenant}/{type}/{id}` answering `405` now reach the
new endpoints; the `Allow` header lists each path's methods.
