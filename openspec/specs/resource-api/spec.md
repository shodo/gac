# resource-api Specification

## Purpose

Defines gac's public HTTP API on resources: how a caller gets one resource by its URN parts, lists
stored resources page by page, and reads the JSON representations and errors of these endpoints.

## Requirements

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
`Content-Type: application/json` and a body
`{"resources":[...],"page":<n>,"page_size":<n>,"total_count":<n>}`: one page of stored resources in
URN order (the order of the `resources` capability), each in the resource representation, the page
number and page size used, and the number of resources stored. The endpoint SHALL accept no filter.

#### Scenario: Resources are listed in URN order
- **GIVEN** the resources `urn:gac:beta:document:1`, `urn:gac:acme:document:2` and
  `urn:gac:acme:Document:3` are stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** gac answers `200` with `Content-Type: application/json` and a body whose `resources`
  are, in order, `urn:gac:acme:Document:3`, `urn:gac:acme:document:2` and `urn:gac:beta:document:1`,
  with `page` `1`, `page_size` `100` and `total_count` `3`

#### Scenario: Empty store lists no resources
- **GIVEN** no resource is stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** gac answers `200` with the body
  `{"resources":[],"page":1,"page_size":100,"total_count":0}`

#### Scenario: Unknown query parameters are ignored
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:beta:document:1` are stored
- **WHEN** a client sends `GET /api/v1/resources?tenant=acme`
- **THEN** gac answers `200` and lists both resources, with `total_count` `2`

### Requirement: Page number and page size
gac SHALL return the page numbered by the query parameter `page`, counted from 1, of at most
`page_size` resources: page `n` holds the resources at positions `(n-1)×page_size+1` to
`n×page_size` in URN order. `page` SHALL default to 1 and `page_size` to 100.

#### Scenario: Default page and page size
- **GIVEN** 101 resources are stored
- **WHEN** a client sends `GET /api/v1/resources`
- **THEN** the response lists the first 100 resources in URN order, with `page` `1`, `page_size`
  `100` and `total_count` `101`

#### Scenario: Walking every page lists every resource once
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:5` are stored
- **WHEN** a client sends `GET /api/v1/resources?page_size=2` with `page` set to `1`, `2` and `3`
- **THEN** the pages list `1` and `2`, then `3` and `4`, then `5`, each with `total_count` `5`

#### Scenario: Page after the last one is empty
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** a client sends `GET /api/v1/resources?page=3&page_size=2`
- **THEN** gac answers `200` with the body `{"resources":[],"page":3,"page_size":2,"total_count":3}`

#### Scenario: Limits are accepted
- **WHEN** a client sends `GET /api/v1/resources` with `page_size=1000`, or with `page=1000000`
- **THEN** gac answers `200`

### Requirement: Invalid page size is rejected
gac SHALL answer `GET /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid page size"}` when `page_size` is present but is not a decimal integer from 1 to
1000.

#### Scenario: Out-of-range or malformed page size is rejected
- **WHEN** a client sends `GET /api/v1/resources` with `page_size` set to `0`, `1001`, `-1`, `abc`,
  `1.5` or an empty value
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid page size"}`

### Requirement: Invalid page number is rejected
gac SHALL answer `GET /api/v1/resources` with status `400` and the JSON body
`{"error":"invalid page"}` when `page` is present but is not a decimal integer from 1 to 1000000.
When both `page` and `page_size` are invalid, the page error SHALL be reported.

#### Scenario: Out-of-range or malformed page is rejected
- **WHEN** a client sends `GET /api/v1/resources` with `page` set to `0`, `1000001`, `-1`, `abc`,
  `1.5` or an empty value
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid page"}`

#### Scenario: Invalid page is reported first
- **WHEN** a client sends `GET /api/v1/resources?page=0&page_size=0`
- **THEN** gac answers `400` with the body `{"error":"invalid page"}`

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

#### Scenario: Attribute requests without credentials succeed
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client without any `Authorization` header sends
  `PATCH /api/v1/resources/acme/document/42/attributes` with the body `{"team":"A"}`, then
  `GET /api/v1/resources/acme/document/42/attributes`
- **THEN** gac answers `200` to both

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
When getting, listing, creating or deleting resources, or getting or changing their attributes,
fails for any reason other than those above, such as an unreachable database, gac SHALL answer
status `500` with the JSON body `{"error":"internal error"}`, SHALL NOT expose the cause in the
response, and SHALL log the cause.

#### Scenario: Database failure is reported as an internal error
- **GIVEN** gac is running and its database cannot be reached
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42`, `GET /api/v1/resources`,
  `POST /api/v1/resources` with the body `{"tenant":"acme","type":"document","id":"42"}`,
  `DELETE /api/v1/resources/acme/document/42`,
  `GET /api/v1/resources/acme/document/42/attributes` or
  `PATCH /api/v1/resources/acme/document/42/attributes` with the body `{"team":"A"}`
- **THEN** gac answers `500` with `Content-Type: application/json` and the body
  `{"error":"internal error"}`
- **AND** gac logs an error about the failed request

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

### Requirement: Attributes representation
gac SHALL represent the attributes of a resource in JSON as an object with one member per attribute,
its name as the key and its value in the JSON form of the `resource-attributes` capability (sets
sorted, record fields sorted), members sorted by name byte by byte. A resource without attributes
SHALL be represented as `{}`.

#### Scenario: Attributes fields
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"B"`, `level` `3`, `draft` `false`,
  `tags` the set of `"x"` and `"a"`, and `geo` the record with `country` `"IT"`
- **WHEN** a client gets its attributes over HTTP
- **THEN** the body is
  `{"draft":false,"geo":{"country":"IT"},"level":3,"tags":["a","x"],"team":"B"}`

### Requirement: Getting the attributes of a resource over HTTP
gac SHALL answer `GET /api/v1/resources/{tenant}/{type}/{id}/attributes` with status `200`, the
header `Content-Type: application/json` and the attributes representation of the stored resource
with that URN. It SHALL answer `404 {"error":"resource not found"}` when no such resource is stored,
and `400 {"error":"invalid resource URN"}` when a decoded path part is not a valid URN part.

#### Scenario: Resource without attributes
- **GIVEN** the resource `urn:gac:acme:document:42` is stored and has no attributes
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42/attributes`
- **THEN** gac answers `200` with `Content-Type: application/json` and the body `{}`

#### Scenario: Attributes of an unknown resource are not found over HTTP
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** a client sends `GET /api/v1/resources/acme/document/404/attributes`
- **THEN** gac answers `404` with `Content-Type: application/json` and the body
  `{"error":"resource not found"}`

#### Scenario: Invalid URN part on the attributes path is rejected
- **WHEN** a client sends `GET /api/v1/resources/acme/my_doc/42/attributes`, or `PATCH` on the same
  path with the body `{"team":"A"}`
- **THEN** gac answers `400` with the body `{"error":"invalid resource URN"}`

#### Scenario: Recreated resource has no attributes
- **GIVEN** a client set the attribute `team` of the resource `urn:gac:acme:document:42`, deleted the
  resource and created it again
- **WHEN** a client sends `GET /api/v1/resources/acme/document/42/attributes`
- **THEN** gac answers `200` with the body `{}`

### Requirement: Changing the attributes of a resource over HTTP
gac SHALL answer `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes`, whose body is a JSON
object, by applying each member as a change: a value sets the attribute of that name, `null` removes
it, absent names are left unchanged. It SHALL answer `200` with `Content-Type: application/json` and
the attributes representation after the change, and the same `404` and `400` errors as `GET` for an
unknown resource and an invalid path part. The request's `Content-Type` SHALL NOT be checked.

#### Scenario: Attributes are set and read back
- **GIVEN** the resource `urn:gac:acme:document:42` is stored and has no attributes
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"team":"A","level":3,"tags":["x","a"]}`
- **THEN** gac answers `200` with the body `{"level":3,"tags":["a","x"],"team":"A"}`
- **AND** `GET /api/v1/resources/acme/document/42/attributes` answers the same body

#### Scenario: Several attributes change in one request
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"A"`, `classification`
  `"confidential"` and `draft` `true`
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"team":"B","classification":"public","draft":null}`
- **THEN** gac answers `200` with the body `{"classification":"public","team":"B"}`

#### Scenario: Empty patch changes nothing
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"A"`
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body `{}`
- **THEN** gac answers `200` with the body `{"team":"A"}`

#### Scenario: Attribute names are case-sensitive over HTTP
- **GIVEN** the resource `urn:gac:acme:document:42` has `owner` `"alice"`
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"Owner":"bob"}`
- **THEN** gac answers `200` with the body `{"Owner":"bob","owner":"alice"}`

#### Scenario: Changing the attributes of an unknown resource is not found over HTTP
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/404/attributes` with the body
  `{"team":"A"}`
- **THEN** gac answers `404` with the body `{"error":"resource not found"}`

#### Scenario: Large attribute values are accepted
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a body setting
  `courses` to a set of 1000 distinct strings
- **THEN** gac answers `200`
- **AND** `GET /api/v1/resources/acme/document/42/attributes` answers `courses` with those 1000
  strings

#### Scenario: Records are accepted up to the maximum nesting of 32 levels
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a member whose
  value is a record nested 32 levels deep, the maximum for an attribute value
- **THEN** gac answers `200`
- **AND** `GET /api/v1/resources/acme/document/42/attributes` answers that same record
- **AND** the same `PATCH` with a record nested 33 levels deep answers `400` with the body
  `{"error":"invalid attribute value"}`

### Requirement: Attribute values are replaced as a whole
When a `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` sets an attribute that already has
a value, the new value SHALL replace the previous one as a whole: a record SHALL NOT be merged field
by field with the stored one.

#### Scenario: Record value is replaced as a whole
- **GIVEN** the resource `urn:gac:acme:document:42` has `geo` `{"city":"Rome","country":"IT"}`
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"geo":{"country":"FR"}}`
- **THEN** gac answers `200` with the body `{"geo":{"country":"FR"}}`

### Requirement: Rejected attribute changes change nothing
gac SHALL answer `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` with status `400` and
the JSON body `{"error":"invalid attribute name"}` when a member name is not a valid attribute name
or appears twice, and `{"error":"invalid attribute value"}` when a value is not a valid attribute
value. When a patch breaks both rules, gac SHALL answer with either of the two errors. No attribute
SHALL change, and the body SHALL NOT echo the rejected name or value.

#### Scenario: One invalid change rejects the whole patch
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"A"`
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"team":"B","level":1.5}`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid attribute value"}`
- **AND** `GET /api/v1/resources/acme/document/42/attributes` still answers `{"team":"A"}`

#### Scenario: Invalid attribute name is rejected
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with the body
  `{"cost-center":"R&D"}`, or `{"team":"A","team":"B"}`
- **THEN** gac answers `400` with the body `{"error":"invalid attribute name"}`

#### Scenario: Invalid attribute value is rejected
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a member whose
  value is `9007199254740992`, `["a",1]`, `["a","a"]` or `{"geo":{"a":1,"a":2}}`
- **THEN** gac answers `400` with the body `{"error":"invalid attribute value"}`

### Requirement: Changing attributes with a malformed body
gac SHALL answer `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` with status `400` and the
JSON body `{"error":"invalid request body"}` when the body is empty, is not valid JSON, is not a
single JSON object, or is nested too deep for gac to read as JSON. gac SHALL NOT refuse for its
nesting a body whose members are all valid attribute values or `null`. Nothing SHALL change.

#### Scenario: Malformed patch body is rejected
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with an empty body,
  or with the body `{`, `[]`, `null`, `"team"` or `{"team":"A"}{}`
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid request body"}`

#### Scenario: Body nested too deep is rejected
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a body whose
  only member's value is a record nested 10000 levels deep, in at most 65536 bytes
- **THEN** gac answers `400` with `Content-Type: application/json` and the body
  `{"error":"invalid request body"}` or `{"error":"invalid attribute value"}`
- **AND** the attributes of the resource are unchanged

### Requirement: Changing attributes with a body too large
gac SHALL answer `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` with status `413` and the
JSON body `{"error":"request body too large"}` when the body is larger than 65536 bytes (64 KiB),
without changing anything.

#### Scenario: Oversized patch body is rejected
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a body of
  65537 bytes
- **THEN** gac answers `413` with `Content-Type: application/json` and the body
  `{"error":"request body too large"}`

#### Scenario: Patch body at the limit is accepted
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client sends `PATCH /api/v1/resources/acme/document/42/attributes` with a valid body
  padded with spaces to exactly 65536 bytes
- **THEN** gac answers `200`

### Requirement: Accepted methods on attributes paths
`/api/v1/resources/{tenant}/{type}/{id}/attributes` SHALL accept `GET`, `HEAD` and `PATCH`. Any
other method SHALL be answered with status `405`, the JSON body `{"error":"method not allowed"}` and
the header `Allow: GET, HEAD, PATCH`.

#### Scenario: Other method on an attributes path is rejected
- **WHEN** a client sends `PUT`, `POST` or `DELETE` to `/api/v1/resources/acme/document/42/attributes`
- **THEN** gac answers `405` with the header `Allow: GET, HEAD, PATCH`,
  `Content-Type: application/json` and the body `{"error":"method not allowed"}`
