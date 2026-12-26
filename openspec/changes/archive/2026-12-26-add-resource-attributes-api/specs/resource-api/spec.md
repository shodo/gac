# Spec Delta

## ADDED Requirements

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

#### Scenario: Attribute requests without credentials succeed
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a client without any `Authorization` header sends
  `PATCH /api/v1/resources/acme/document/42/attributes` with the body `{"team":"A"}`, then
  `GET /api/v1/resources/acme/document/42/attributes`
- **THEN** gac answers `200` to both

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
