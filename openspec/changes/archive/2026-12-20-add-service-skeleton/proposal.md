# Proposal

## Why

gac is meant to be a network service backed by PostgreSQL, but the repository still contains only a
placeholder library package (`gac.go`). Before any authorization feature can be built, gac needs a
runnable skeleton: a binary that reads its configuration from the environment, connects to
PostgreSQL, keeps its schema up to date, reports its own health, and is exercised by service tests
that run both locally and in GitHub Actions.

## What Changes

- Add the `gac` binary (`cmd/gac`) that starts an HTTP server on a configurable port and shuts down
  gracefully on `SIGINT`/`SIGTERM`.
- Read all configuration from environment variables (`GAC_*`), with defaults for the HTTP port and a
  clear startup error when required variables are missing or invalid.
- Connect to PostgreSQL with the **pgx** driver (connection pool), failing fast at startup when the
  database is unreachable.
- Add versioned SQL migrations in `migrations/`, applied automatically at startup with **goose**.
  This change adds the migration mechanism only; it creates no domain tables.
- Add two health endpoints:
  - `GET /health/live`: the process is up and serving requests.
  - `GET /health/ready`: the service can serve traffic, which requires PostgreSQL to answer;
    returns `503` when the database is down.
- Add a `Dockerfile` that builds gac into a minimal image (static binary, distroless, non-root).
- Add service tests in `service-tests/`: a `docker compose` file that runs PostgreSQL, and Go tests
  that start containers from the gac image against that database and observe them only from
  outside: HTTP, exit code, logs and signals.
- Add `make service-test` and a GitHub Actions job that runs it on every pull request and on `main`.
- **BREAKING**: remove the root `gac` package (`gac.go`, `gac_test.go`), which describes gac as a
  library and exports only a placeholder `Version` constant. gac is a service; nothing imports it.
- Update `AGENTS.md` and `README.md` to document how to run gac locally and how to run the service
  tests.

## Capabilities

### New Capabilities

- `health-check`: the endpoints that report whether gac is alive and whether it is ready to serve
  traffic, including the check that PostgreSQL is reachable.
- `service-runtime`: how gac is configured and run as a process: environment variables and their
  defaults, startup checks, automatic schema migrations, and graceful shutdown.

### Modified Capabilities

None: there are no existing specs.

## Impact

- **Code**: new `cmd/gac/`, `internal/` packages for configuration, PostgreSQL wiring and health,
  `migrations/`, `service-tests/`. Root package `gac` removed.
- **API**: first public endpoints, `GET /health/live` and `GET /health/ready`.
- **Dependencies**: first third-party modules, introduced and justified in `design.md`:
  `github.com/jackc/pgx/v5` (PostgreSQL driver) and `github.com/pressly/goose/v3` (migrations).
- **Tooling**: `Dockerfile` for the gac image; new `make service-test` target (needs Docker with
  Compose); new CI job running it.
- **Docs**: `AGENTS.md` (the `make service-test` row stops being "not available yet"; the Testing
  section describes service tests against the gac image), `README.md`.
