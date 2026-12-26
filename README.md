# gac — Go Access Control

gac is an authorization service written in Go: it decides whether a subject may perform an action
on a resource. Other applications call its API; it stores its data in PostgreSQL.

## Status

Experimental. Not ready for production use.

gac is built by a semi-autonomous software factory: every change is designed with
[OpenSpec](https://github.com/Fission-AI/OpenSpec), then implemented and reviewed by AI agents
in pull requests, with a human approving the final merge. Pull requests updated by bots are expected.

## Requirements

- Go 1.27 or later
- PostgreSQL 18 or later (started by Docker for the service tests)
- Docker, for PostgreSQL and the service tests

## Development

Run the formatting check, `go vet` and the unit tests:

```sh
make check
```

### Configuration

gac reads its configuration from environment variables:

| Variable | Required | Default | Meaning |
| --- | --- | --- | --- |
| `GAC_HTTP_PORT` | no | `8080` | TCP port gac listens on |
| `GAC_DATABASE_URL` | yes | | PostgreSQL connection string, e.g. `postgres://user:password@host:5432/db?sslmode=disable` |

At startup gac connects to PostgreSQL (it exits if the database does not answer within 10 seconds),
applies the pending migrations in `migrations/`, then starts listening. It shuts down gracefully on
`SIGINT` or `SIGTERM`.

### Running gac locally

Start PostgreSQL with the Compose file of the service tests, then run gac against it:

```sh
docker compose -f service-tests/compose.yaml up -d --wait
GAC_DATABASE_URL='postgres://gac:gac@localhost:55432/gac?sslmode=disable' go run ./cmd/gac
```

To run gac as a container instead, build the image and attach it to the Compose network, where
PostgreSQL is reachable as `postgres`:

```sh
make image
docker run --rm --network gac-service-tests -p 8080:8080 \
  -e GAC_DATABASE_URL='postgres://gac:gac@postgres:5432/gac?sslmode=disable' \
  gac:service-test
```

Stop PostgreSQL, and delete its data, with:

```sh
docker compose -f service-tests/compose.yaml down -v
```

### Health endpoints

| Endpoint | Answer |
| --- | --- |
| `GET /health/live` | `200 {"status":"ok"}` while the process serves requests |
| `GET /health/ready` | `200 {"status":"ok","checks":{"database":"ok"}}` when PostgreSQL answers within 2 seconds, `503 {"status":"unavailable","checks":{"database":"unavailable"}}` otherwise |

### Resource endpoints

| Endpoint | Answer |
| --- | --- |
| `GET /api/v1/resources/{tenant}/{type}/{id}` | `200` with the resource representation, `404 {"error":"resource not found"}` when no resource has that URN, `400 {"error":"invalid resource URN"}` when a part is not a valid URN part |
| `GET /api/v1/resources` | `200` with one page of resources in URN order |
| `POST /api/v1/resources` | `201` with the resource representation and a `Location` header holding its get path, `409 {"error":"resource already exists"}` when the URN is stored, `400 {"error":"invalid resource URN"}` when a part is missing or not a valid URN part, `400 {"error":"invalid request body"}` when the body is malformed, `413 {"error":"request body too large"}` above 4096 bytes |
| `DELETE /api/v1/resources/{tenant}/{type}/{id}` | `204` with no body, `404 {"error":"resource not found"}` when no resource has that URN, `400 {"error":"invalid resource URN"}` when a part is not a valid URN part |

Each path accepts its own methods: `/api/v1/resources` accepts `GET`, `HEAD` and `POST`,
`/api/v1/resources/{tenant}/{type}/{id}` accepts `GET`, `HEAD` and `DELETE`, and
`/api/v1/resources/{tenant}/{type}/{id}/attributes` accepts `GET`, `HEAD` and `PATCH`. Any other
method answers `405 {"error":"method not allowed"}` with an `Allow` header naming that path's
methods: `GET, HEAD, POST` for the list path, `GET, HEAD, DELETE` for a resource path and
`GET, HEAD, PATCH` for an attributes path. Unknown paths under `/api/v1/` answer
`404 {"error":"not found"}`. Unexpected failures, such as an unreachable database, answer
`500 {"error":"internal error"}` without exposing the cause. The endpoints are open to every
caller for now: no credentials are required and any sent are ignored.

A resource is represented as:

```json
{"urn":"urn:gac:acme:document:Q3-report","tenant":"acme","type":"document","id":"Q3-report"}
```

Creating a resource takes a JSON object with the string fields `tenant`, `type` and `id`:

```json
{"tenant":"acme","type":"document","id":"42"}
```

It answers `201` with the resource representation and
`Location: /api/v1/resources/acme/document/42`. A malformed body, such as an empty body, invalid
JSON, a non-object, a field other than the three, or a field that is neither a string nor `null`,
answers `400 {"error":"invalid request body"}`. A missing, `null` or otherwise invalid URN part
answers `400 {"error":"invalid resource URN"}`, a stored URN answers
`409 {"error":"resource already exists"}`, and a body larger than 4096 bytes answers
`413 {"error":"request body too large"}`.

Deleting a resource answers `204` with no body. A deleted resource can be created again, and
deleting it a second time answers `404 {"error":"resource not found"}`. An invalid URN part
answers `400 {"error":"invalid resource URN"}`.

Listing answers one numbered page at a time, in URN order, with the number of resources stored:

```json
{"resources":[{"urn":"urn:gac:acme:document:1","tenant":"acme","type":"document","id":"1"}],"page":1,"page_size":100,"total_count":1}
```

| Query parameter | Default | Range | Meaning |
| --- | --- | --- | --- |
| `page` | `1` | 1–1000000 | 1-based page number |
| `page_size` | `100` | 1–1000 | Resources per page |

`page` and `page_size` are echoed in the response with `total_count`, the number of resources
stored. A page after the last one is `200` with an empty `resources` array. An invalid `page`
answers `400 {"error":"invalid page"}`; an invalid `page_size` answers
`400 {"error":"invalid page size"}`. Both endpoints accept no filter; other query parameters are
ignored.

#### Attributes

A resource's attributes are served at `/api/v1/resources/{tenant}/{type}/{id}/attributes`:

| Endpoint | Answer |
| --- | --- |
| `GET /api/v1/resources/{tenant}/{type}/{id}/attributes` | `200` with the attributes as a JSON object, `{}` when it has none, `404 {"error":"resource not found"}` when no resource has that URN, `400 {"error":"invalid resource URN"}` when a part is not a valid URN part |
| `PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes` | `200` with the attributes after the change, `404 {"error":"resource not found"}` when no resource has that URN, `400 {"error":"invalid resource URN"}` when a part is not a valid URN part, `400 {"error":"invalid attribute name"}` when a member name is invalid or appears twice, `400 {"error":"invalid attribute value"}` when a value is invalid, `400 {"error":"invalid request body"}` when the body is malformed, `413 {"error":"request body too large"}` above 65536 bytes (64 KiB) |

An attribute name is 1 to 64 characters long, starts with an ASCII letter and contains only ASCII
letters, digits and underscores. Names are case-sensitive and never normalized. An attribute value
is one of these kinds, inferred from its JSON form:

- `string`: a JSON string; valid UTF-8 without U+0000.
- `long`: a JSON integer literal from `-9007199254740991` to `9007199254740991` (±(2^53-1)); a
  number with a fraction or exponent is not a value.
- `boolean`: `true` or `false`.
- `set`: a JSON array of zero or more distinct scalars of one kind (no set or record among them);
  its elements are sorted in the response (strings byte by byte, longs numerically, `false` before
  `true`).
- `record`: a JSON object whose field names follow the attribute name rules and whose field values
  are of any kind, nested at most 32 levels deep (a record with no nested record is 1 level deep);
  its fields are sorted by name in the response.

`null` is not an attribute value. There is no limit on how many attributes a resource has.

The attributes representation is a JSON object with one member per attribute, sorted by name byte
by byte. Setting `team` to `"A"`, `level` to `3` and `tags` to the set of `"x"` and `"a"`:

```json
{"team":"A","level":3,"tags":["x","a"]}
```

answers `200` with:

```json
{"level":3,"tags":["a","x"],"team":"A"}
```

and the same body is returned by `GET`. A resource without attributes is `{}`.

A `PATCH` body is a JSON object of attribute changes: each member sets the attribute of that name,
replacing its previous value as a whole, records included; `null` removes it, absent names are left
unchanged, and a name changed twice answers `400 {"error":"invalid attribute name"}`. This is not
JSON Merge Patch (RFC 7396): records are not merged field by field. Each service patches only the
attributes it owns and leaves the others unchanged. All changes are applied at once or none is: a
rejected change leaves every stored attribute unchanged, and the error body never echoes the
rejected name or value. The request `Content-Type` is not checked, though `application/json` is
the intended media type. The body must be a single JSON object: an empty body, invalid JSON, a
non-object, trailing content or a body nested too deeply for gac to read as JSON answers
`400 {"error":"invalid request body"}`. A record nested more than 32 levels deep answers
`400 {"error":"invalid attribute value"}`, or `400 {"error":"invalid request body"}` if it is
nested too deeply for gac to read as JSON; neither changes any attribute. A PATCH body larger than
65536 bytes (64 KiB) answers `413 {"error":"request body too large"}`. Unexpected failures on these
endpoints answer `500 {"error":"internal error"}` without exposing the cause.

### Service tests

The service tests build the gac Docker image and test it from outside: each test starts its own
gac containers against a PostgreSQL run by Docker Compose, calls their endpoints, and checks exit
code, logs and signal handling through the docker CLI. They need Docker with the Compose plugin:

```sh
make service-test
```

The target builds the image `gac:service-test`, starts PostgreSQL (host port `55432`, network
`gac-service-tests`), runs the tests and removes every container it started. To run the tests by
hand against an image and a PostgreSQL that are already up, use
`go test -tags servicetest -count=1 ./service-tests/...`; `GAC_SERVICE_TEST_IMAGE` and
`GAC_SERVICE_TEST_DATABASE_URL` override the image and the admin URL of PostgreSQL as seen from the
host.

Conventions for code, architecture and tests are in [AGENTS.md](AGENTS.md).

## Contributing

Every change starts as an OpenSpec change in `openspec/changes/<name>/`
(proposal, design, specs, tasks), on its own branch and pull request. Once the design is ready,
the factory implements it on the same branch.

## License

Licensed under the [Apache License 2.0](LICENSE).
