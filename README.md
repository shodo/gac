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

Stop PostgreSQL, and delete its data, with:

```sh
docker compose -f service-tests/compose.yaml down -v
```

### Health endpoints

| Endpoint | Answer |
| --- | --- |
| `GET /health/live` | `200 {"status":"ok"}` while the process serves requests |
| `GET /health/ready` | `200 {"status":"ok","checks":{"database":"ok"}}` when PostgreSQL answers within 2 seconds, `503 {"status":"unavailable","checks":{"database":"unavailable"}}` otherwise |

### Service tests

The service tests build gac, start it against a PostgreSQL run by Docker Compose and call its
endpoints. They need Docker with the Compose plugin:

```sh
make service-test
```

The target starts PostgreSQL on port `55432`, runs the tests and removes the container. To use
another PostgreSQL, set `GAC_SERVICE_TEST_DATABASE_URL` to the URL of a role allowed to create
databases and run `go test -tags servicetest -count=1 ./service-tests/...`.

Conventions for code, architecture and tests are in [AGENTS.md](AGENTS.md).

## Contributing

Every change starts as an OpenSpec change in `openspec/changes/<name>/`
(proposal, design, specs, tasks), on its own branch and pull request. Once the design is ready,
the factory implements it on the same branch.

## License

Licensed under the [Apache License 2.0](LICENSE).
