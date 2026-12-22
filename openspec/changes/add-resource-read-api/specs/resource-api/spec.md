# Spec Delta

## Purpose

Defines gac's public HTTP API on resources: how a caller gets one resource by its URN parts, lists
stored resources page by page, and reads the JSON representations and errors of these endpoints.

## ADDED Requirements

### Requirement: Resource representation
gac SHALL represent a resource in JSON as an object with exactly the fields `urn` (the canonical
text form of its resource URN), `tenant`, `type` and `id` (the URN parts, unchanged). It SHALL NOT
expose any internal storage key.

#### Scenario: Resource fields
- **GIVEN** the resource `urn:gac:acme:document:Q3-report` is stored
- **WHEN** a client gets it over HTTP
- **THEN** its representation is
  `{"urn":"urn:gac:acme:document:Q3-report","tenant":"acme","type":"document","id":"Q3-report"}`

### Requirement: Getting a resource over HTTP
gac SHALL answer `GET /api/v1/resources/{tenant}/{type}/{id}` with status `200`, the header
`Content-Type: application/json` and the representation of the stored resource whose URN has those
tenant, type and id. Path segments SHALL be percent-decoded before the URN parts are validated.

#### Scenario: Stored resource is returned
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** a client sends `GET /api/v1/resources/acme/document/2`
- **THEN** gac answers `200` with `Content-Type: application/json` and the body
  `{"urn":"urn:gac:acme:document:2","tenant":"acme","type":"document","id":"2"}`

#### Scenario: Path parts are case-sensitive
- **GIVEN** only the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `GET /api/v1/resources/acme/Document/42`
- **THEN** gac answers `404`

### Requirement: Getting an unknown resource over HTTP
gac SHALL answer `GET /api/v1/resources/{tenant}/{type}/{id}` with status `404` and the JSON body
`{"error":"resource not found"}` when the URN parts are valid but no resource with that URN is
stored.

#### Scenario: Unknown resource is not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** a client sends `GET /api/v1/resources/acme/document/404`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"resource not found"}`

### Requirement: Getting a resource with an invalid URN part
gac SHALL answer `GET /api/v1/resources/{tenant}/{type}/{id}` with status `400` and the JSON body
`{"error":"invalid resource URN"}` when the decoded tenant, type or id is not a valid resource URN
part. The body SHALL NOT echo the rejected value.

#### Scenario: Forbidden character in a part is rejected
- **WHEN** a client sends `GET /api/v1/resources/acme/my_doc/42`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid resource URN"}`

#### Scenario: Encoded separator in a part is rejected
- **WHEN** a client sends `GET /api/v1/resources/acme/my%3Adoc/42`
- **THEN** gac answers `400` with the body `{"error":"invalid resource URN"}`

#### Scenario: Part longer than 64 characters is rejected
- **WHEN** a client sends `GET /api/v1/resources/{tenant}/document/42` with a tenant of 65
  characters
- **THEN** gac answers `400` with the body `{"error":"invalid resource URN"}`

### Requirement: Listing resources over HTTP
gac SHALL answer `GET /api/v1/resources` with status `200`, the header
`Content-Type: application/json` and a body `{"resources":[...]}` holding one page of stored
resources in URN order (the order of the `resources` capability), each in the resource
representation. The endpoint SHALL accept no filter.

#### Scenario: Resources are listed in URN order
- **GIVEN** the resources `urn:gac:beta:document:1`, `urn:gac:acme:document:2` and
  `urn:gac:acme:Document:3` are stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** gac answers `200` with `Content-Type: application/json` and a body whose `resources`
  are, in order, `urn:gac:acme:Document:3`, `urn:gac:acme:document:2` and `urn:gac:beta:document:1`,
  and which has no `next_cursor`

#### Scenario: Empty store lists no resources
- **GIVEN** no resource is stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** gac answers `200` with the body `{"resources":[]}`

#### Scenario: Unknown query parameters are ignored
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:beta:document:1` are stored
- **WHEN** a client sends `GET /api/v1/resources?tenant=acme`
- **THEN** gac answers `200` and lists both resources

### Requirement: Page size
gac SHALL return at most `limit` resources per page, where `limit` is a query parameter holding a
decimal integer from 1 to 1000. Without `limit`, a page SHALL hold at most 100 resources.

#### Scenario: Default page size
- **GIVEN** 101 resources are stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** the response lists the first 100 resources in URN order and has a `next_cursor`

#### Scenario: Requested page size
- **GIVEN** the resources `urn:gac:acme:document:1`, `urn:gac:acme:document:2` and
  `urn:gac:acme:document:3` are stored
- **WHEN** a client sends `GET /api/v1/resources?limit=2`
- **THEN** the response lists `urn:gac:acme:document:1` and `urn:gac:acme:document:2` and has a
  `next_cursor`

#### Scenario: Maximum page size is accepted
- **WHEN** a client sends `GET /api/v1/resources?limit=1000`
- **THEN** gac answers `200`

### Requirement: Invalid page size is rejected
gac SHALL answer `GET /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid limit"}` when `limit` is present but is not a decimal integer from 1 to 1000.

#### Scenario: Out-of-range or malformed limit is rejected
- **WHEN** a client sends `GET /api/v1/resources` with `limit` set to `0`, `1001`, `-1`, `abc`,
  `1.5` or an empty value
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid limit"}`

### Requirement: Cursor pagination
When more resources follow a page, gac SHALL add to the body a field `next_cursor`, an opaque
string. A request with the query parameter `cursor` set to that value SHALL return the next page:
the resources that follow, in URN order, the last resource of the previous page. The last page
SHALL have no `next_cursor`.

#### Scenario: Walking every page lists every resource once
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:5` are stored
- **WHEN** a client lists with `limit=2`, then follows each `next_cursor` until a page has none
- **THEN** it gets three pages, listing `1` and `2`, then `3` and `4`, then `5`, and the last page
  has no `next_cursor`

#### Scenario: Exact last page has no cursor
- **GIVEN** exactly two resources are stored
- **WHEN** a client sends `GET /api/v1/resources?limit=2`
- **THEN** the response lists both resources and has no `next_cursor`

#### Scenario: Changes between pages do not repeat or skip resources
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:4` are stored and a
  client got the first page with `limit=2`
- **WHEN** the resource `urn:gac:acme:document:2` is deleted, `urn:gac:acme:document:0` is added,
  and the client requests the page after that first page's `next_cursor`
- **THEN** the page lists `urn:gac:acme:document:3` and `urn:gac:acme:document:4`

### Requirement: Invalid cursor is rejected
gac SHALL answer `GET /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid cursor"}` when `cursor` is present but is not a value gac could have returned as
`next_cursor`.

#### Scenario: Malformed cursor is rejected
- **WHEN** a client sends `GET /api/v1/resources` with `cursor` set to `not-a-cursor!` or an empty
  value
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid cursor"}`

### Requirement: Resource endpoints are open to every caller
gac SHALL serve the resource endpoints to any caller, without requiring credentials, and SHALL
ignore any credentials sent.

#### Scenario: Request without credentials succeeds
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client without any `Authorization` header sends `GET /api/v1/resources/acme/document/42`
  and `GET /api/v1/resources`
- **THEN** gac answers `200` to both

### Requirement: Resource endpoints accept only GET
The resource endpoints SHALL accept only the `GET` and `HEAD` methods and SHALL answer any other
method with status `405`, an `Allow: GET, HEAD` header and the JSON body
`{"error":"method not allowed"}`.

#### Scenario: POST to a resource endpoint is rejected
- **WHEN** a client sends `POST /api/v1/resources` or `DELETE /api/v1/resources/acme/document/42`
- **THEN** gac answers `405` with the header `Allow: GET, HEAD`, `Content-Type: application/json`
  and the body `{"error":"method not allowed"}`

### Requirement: Unknown API paths answer a JSON error
gac SHALL answer a request, with any method, to a path under `/api/v1/` that is not one of the
API's endpoints with status `404` and the JSON body `{"error":"not found"}`. This body SHALL differ
from the one for a valid resource URN that is not stored.

#### Scenario: Path with a missing segment is not found
- **WHEN** a client sends `GET /api/v1/resources/acme/document`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"not found"}`

#### Scenario: Path with an extra segment is not found
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42/extra`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"not found"}`

#### Scenario: Trailing slash on the list path is not found
- **WHEN** a client sends `GET /api/v1/resources/`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"not found"}`

#### Scenario: Unknown API path is not found
- **WHEN** a client sends `GET /api/v1/unknown` or `POST /api/v1/unknown`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"not found"}`

### Requirement: Unexpected failures hide their cause
When getting or listing resources fails for any reason other than those above, such as an
unreachable database, gac SHALL answer status `500` with the JSON body `{"error":"internal error"}`,
SHALL NOT expose the cause in the response, and SHALL log the cause.

#### Scenario: Database failure is reported as an internal error
- **GIVEN** gac is running and its database cannot be reached
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42` or `GET /api/v1/resources`
- **THEN** gac answers `500` with `Content-Type: application/json` and the body
  `{"error":"internal error"}`
- **AND** gac logs an error about the failed request
