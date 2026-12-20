# Design

## Context

The repository holds only a placeholder root package (`gac.go`, `Version` constant), a `Makefile`
with `make check`, and a CI workflow that runs it. There is no `cmd/`, no `internal/`, no
`migrations/`, no third-party module, and no service test. `AGENTS.md` already fixes the layout
(`cmd/gac`, `internal/<context>/{domain,app,infra/postgres,http}`, `migrations/`, `service-tests/`),
the dependency rule (standard library only, unless a change's design introduces a module) and the
two test levels. This change is the one `AGENTS.md` refers to as "the change that adds the service
skeleton". Requirements are in `specs/health-check/spec.md` and `specs/service-runtime/spec.md`.

## Goals / Non-Goals

**Goals:**

- A layout the following feature changes can extend without moving code: bounded contexts go under
  `internal/<context>/`; cross-cutting technical code goes under `internal/platform/`.
- Service tests that run identically on a laptop and in GitHub Actions with one command.
- Every scenario in the specs covered by a test at the lowest level that can verify it.

**Non-Goals:**

- No domain model, no domain tables, no authorization API.
- No container image for gac, no Dockerfile, no deployment manifests.
- No metrics, tracing, or log-level configuration.
- No TLS termination: gac speaks plain HTTP and expects a proxy or mesh in front of it.
- No separate `migrate` command: migrations run only at startup (see Decisions).

## Decisions

### D1. PostgreSQL driver: `github.com/jackc/pgx/v5` (`pgxpool`)

The standard library has no PostgreSQL driver: `database/sql` is only an interface. pgx is the
de facto Go driver, maintained, with a native connection pool (`pgxpool`), context support and
password redaction in its parse errors. gac uses `pgxpool.Pool` directly in its own code, not
through `database/sql`.

- *Alternative*: `lib/pq` — in maintenance mode, its authors recommend pgx.
- *Alternative*: pgx through `database/sql` everywhere — loses pgx's native types and batching for
  no benefit, since gac targets PostgreSQL only.

### D2. Migrations: `github.com/pressly/goose/v3`, embedded, applied at startup

The standard library has no migration runner. Writing one means a version table, ordering,
per-migration transactions and a cross-instance lock: avoidable work and risk. goose v3 provides
all of it through its `Provider` API, reads plain `.sql` files with `-- +goose Up` / `-- +goose Down`
annotations, accepts an `fs.FS` (so migrations are embedded in the binary with `embed`), and ships a
PostgreSQL advisory-lock session locker (`lock.NewPostgresSessionLocker`) that satisfies the
"Concurrent instances migrate safely" requirement.

- goose needs a `*sql.DB`: it gets one from the pgx pool with `stdlib.OpenDBFromPool`
  (`github.com/jackc/pgx/v5/stdlib`), so no second driver or connection string is involved.
- Migrations live in `migrations/` as `NNNNN_description.sql` (sequential numbering, not
  timestamps, so the order is obvious in review). A file `migrations/migrations.go` exposes them as
  `var FS embed.FS`.
- This change adds `00001_baseline.sql`, a no-op migration (`SELECT 1;`). goose refuses to run with
  no migrations at all, and a baseline makes the "Fresh database is migrated" scenario observable.
- goose runs each SQL migration in its own transaction, so a failing migration leaves the database
  at the previous version.
- The goose version table keeps its default name, `goose_db_version`.
- *Alternative*: `golang-migrate/migrate` — larger dependency tree, pgx v5 support lives in a
  separate driver package, no embedded-FS-first API.
- *Alternative*: `jackc/tern` — fits pgx well, but is CLI-oriented; its library API is thinner and
  has no ready-made cross-instance lock for concurrent startups.
- *Alternative*: a separate `gac migrate` command or a migration job — more moving parts for a
  service with no deployment yet. Applying at startup is simple and safe with the advisory lock; it
  can be revisited when a deployment model exists.
- Transitive dependencies brought in by goose (e.g. `github.com/sethvargo/go-retry`,
  `github.com/mfridman/interpolate`, `golang.org/x/sync`) are accepted as part of this decision.

### D3. Package layout

```
cmd/gac/main.go                 wiring only: main() calls run(ctx, getenv, stderr) and exits with its code
internal/platform/config/       Config value object, built from environment variables
internal/platform/postgres/     Open (pool + startup ping), Migrate (goose provider)
internal/health/app/            Readiness: runs the database check with a timeout, returns a Report
internal/health/http/           handlers for /health/live and /health/ready
migrations/                     *.sql + migrations.go (embed.FS)
service-tests/                  compose.yaml + Go service tests
```

- Health has no domain, so `internal/health` has no `domain/` package. `app.Readiness` depends on
  a small interface it declares, `Pinger { Ping(ctx) error }`, which `*pgxpool.Pool` satisfies; the
  unit tests pass a fake pinger.
- `run` takes its environment and output as parameters, so configuration errors and exit codes are
  testable without spawning a process; the service tests still cover them end to end.

### D4. Configuration

| Variable | Required | Default | Meaning |
| --- | --- | --- | --- |
| `GAC_HTTP_PORT` | no | `8080` | TCP port, 1–65535, bound on all interfaces |
| `GAC_DATABASE_URL` | yes | — | PostgreSQL connection string (URL or keyword/value) |

- A single connection string, not one variable per field: it is what pgx parses natively, it
  carries every libpq option (`sslmode`, `pool_max_conns`, ...) without new variables, and it is a
  single secret to inject.
- `config.Load(lookup func(string) (string, bool)) (Config, error)` validates the port and the
  presence of the URL. The URL syntax is validated by `pgxpool.ParseConfig` in
  `postgres.Open`; `run` wraps that error as `GAC_DATABASE_URL: ...`. pgx redacts the password in
  its parse errors; connection errors are logged without the connection string. `Config` has no
  `String()` that prints the URL.
- The `GAC_` prefix keeps gac's own settings apart from the libpq `PG*` variables. pgx still reads
  `PG*` as fallbacks for fields the connection string leaves out; this is not documented as a gac
  feature and the service tests always pass a complete URL.

### D5. Startup and shutdown sequence

1. Load configuration; on error, log and exit 1.
2. `postgres.Open`: parse the URL, create the pool, `Ping` with a 10-second timeout; on error exit 1.
3. `postgres.Migrate`: goose `Up` with the session locker; on error exit 1.
4. Listen on `:GAC_HTTP_PORT`, then serve. Listening happens only after steps 1–3, so a client that
   can connect knows the schema is current.
5. `signal.NotifyContext` for `SIGINT`/`SIGTERM`; on signal, `http.Server.Shutdown` with a
   10-second timeout, then `pool.Close()`, exit 0.

`http.Server` sets `ReadHeaderTimeout` (5s) to avoid slow-header attacks. Logs use `log/slog` with a
JSON handler on standard error, so errors required by the spec appear there.

### D6. Health endpoints

- Routed with the standard `http.ServeMux` method patterns (`GET /health/live`,
  `GET /health/ready`). A `GET` pattern also matches `HEAD`, and the mux answers other methods with
  `405` and `Allow: GET, HEAD`, as the spec requires.
- Readiness runs `Ping` under a 2-second `context.WithTimeout`; any error, including a timeout,
  maps to `503` with the fixed `unavailable` body. The error itself is logged, never returned.
- Response bodies are fixed JSON objects encoded with `encoding/json`.

### D7. Service tests

- `service-tests/compose.yaml` runs only PostgreSQL (`postgres:18-alpine`), published on host port
  `55432` to avoid clashing with a local PostgreSQL, data on `tmpfs`, with a `pg_isready`
  healthcheck so `docker compose up --wait` returns when the database accepts connections.
- The Go tests live in package `servicetests` behind the build tag `servicetest`, so `make check`
  (`go test ./...`) does not run them and does not need Docker.
- `TestMain` builds `./cmd/gac` into a temporary directory once. Each test creates its own database
  (`CREATE DATABASE gac_test_<random>`) through an admin connection, starts the binary on a free
  port with `GAC_DATABASE_URL` pointing to it, waits for `/health/live`, and stops it with `SIGTERM`
  at cleanup. Per-test databases keep tests independent and allow `t.Parallel()`.
- The admin connection URL comes from `GAC_SERVICE_TEST_DATABASE_URL`, defaulting to the compose
  database (`postgres://gac:gac@localhost:55432/gac?sslmode=disable`).
- "Database down" is produced for real: the test drops the test database with
  `DROP DATABASE ... WITH (FORCE)`, which terminates gac's connections and prevents reconnection.
  This covers "Liveness does not depend on the database" and "Readiness reports unavailable when the
  database is down" end to end.
- "Database too slow" is covered by a unit test with a pinger that blocks until its context ends.
- Direct database reads are limited to `goose_db_version`, for effects endpoints cannot observe
  (migrations applied exactly once).
- `make service-test` runs `docker compose up -d --wait`, then
  `go test -tags servicetest -count=1 ./service-tests/...`, and always runs
  `docker compose down -v` afterwards, keeping the test exit status.

### D8. CI

A second job, `service-test`, in `.github/workflows/CI.yml`, on the same triggers as `check`:
checkout, `actions/setup-go` from `go.mod`, `make service-test`. GitHub-hosted Ubuntu runners
include Docker with the Compose plugin, so nothing else is installed.

### D9. Removing the root package

`gac.go` describes gac as a library and its only export, `Version`, has no consumer. It is
deleted with its test. Exposing a version (e.g. through `-ldflags` and an endpoint) is left to a
later change.

## Risks / Trade-offs

- [Migrating at startup slows startup and couples deploys to schema changes] → Advisory lock makes
  concurrent starts safe; a dedicated migrate step can be added later without changing the
  migrations themselves.
- [Readiness pings PostgreSQL on every probe] → One cheap round-trip on a pooled connection, bounded
  by a 2-second timeout; acceptable at typical probe intervals.
- [Fail-fast when the database is down at startup can cause restart loops] → Intended: the
  orchestrator retries; a 10-second connect timeout gives a database that is still starting some
  slack.
- [Docker-dependent service tests are slower and need Docker] → Kept out of `make check` by a build
  tag; per-test databases on one container keep them fast.
- [Port 55432 may be busy on a developer machine] → Overridable through
  `GAC_SERVICE_TEST_DATABASE_URL` and the compose port mapping.
- [First third-party modules] → Limited to pgx and goose, both justified above.

## Migration Plan

Nothing is deployed yet, so there is nothing to migrate or roll back. Merging this change makes
`make service-test` available; `AGENTS.md` is updated in the same change to drop its
"Not available yet" note.
