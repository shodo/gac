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
- No image publishing (registry, tags, release pipeline) and no deployment manifests: the image is
  built locally and in CI for the service tests only.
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
- `postgres.Migrate` returns how many migrations it applied, so that startup can log it.
- Transitive dependencies brought in by goose (`github.com/mfridman/interpolate`,
  `go.uber.org/multierr`, and newer versions of `golang.org/x/sync` and `golang.org/x/text`) are
  accepted as part of this decision; `go.mod` is the authoritative list.

### D3. Package layout

```
cmd/gac/main.go                 wiring only: main() calls run(ctx, lookupEnv, stderr) and exits with its code
internal/platform/config/       Config value object, built from environment variables
internal/platform/postgres/     Open (pool + startup ping), Migrate (goose provider)
internal/health/app/            Readiness: runs the database check with a timeout, returns a Report
internal/health/http/           handlers for /health/live and /health/ready
migrations/                     *.sql + migrations.go (embed.FS)
service-tests/                  compose.yaml + Go service tests
Dockerfile                      multi-stage build of the gac image (see D7)
.dockerignore                   keeps the build context to the Go sources
```

- Health has no domain, so `internal/health` has no `domain/` package. `app.Readiness` depends on
  a small interface it declares, `Pinger { Ping(ctx) error }`, which `*pgxpool.Pool` satisfies; the
  unit tests pass a fake pinger.
- `run` takes its environment and output as parameters, so configuration errors and exit codes are
  testable without spawning a process; the service tests still cover them end to end, through the
  image. `lookupEnv` has the signature of `os.LookupEnv`, so that an unset variable can be told
  apart from an empty one.

### D4. Configuration

| Variable | Required | Default | Meaning |
| --- | --- | --- | --- |
| `GAC_HTTP_PORT` | no | `8080` | TCP port, 1–65535, bound on all interfaces |
| `GAC_DATABASE_URL` | yes | — | PostgreSQL connection string (URL or keyword/value) |

- A single connection string, not one variable per field: it is what pgx parses natively, it
  carries every libpq option (`sslmode`, `pool_max_conns`, ...) without new variables, and it is a
  single secret to inject.
- `config.Load(lookup func(string) (string, bool)) (Config, error)` validates the port and the
  presence of the URL. The URL syntax is validated by `pgxpool.ParseConfig` in `postgres.Open`.
  pgx's parse error is not passed on: its inner error can quote the original string, password
  included, so `Open` returns the fixed `ErrInvalidConnectionString` instead. `run` wraps every
  `Open` error as `GAC_DATABASE_URL: ...`, so the message says which variable to fix but not
  what is wrong with it. Connection errors from pgx name only user, database and host, and are
  passed on. `Config` has no `String()` that prints the URL.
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

### D7. Service tests run gac as a Docker image

The service tests exercise what will be deployed: the gac image, from outside.

**Image**

- `Dockerfile` at the repository root, multi-stage. The build stage
  (`golang:<go.mod version>-alpine`) runs `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`
  of `./cmd/gac`, with BuildKit cache mounts for the module and build caches. The binary is
  statically linked.
- The final stage is `gcr.io/distroless/static-debian12:nonroot`: no shell, no package manager,
  runs as a non-root user, and still has CA certificates and tzdata. `EXPOSE 8080`,
  `ENTRYPOINT ["/gac"]` in exec form, so gac is PID 1 and receives `docker stop`'s `SIGTERM`
  directly (gac installs a handler, so the PID 1 signal rules do not drop it).
- `.dockerignore` excludes everything but `go.mod`, `go.sum`, `cmd/`, `internal/`, `migrations/`.
- *Alternative*: `scratch` — even smaller, but lacks CA certificates and a non-root user entry.
- *Alternative*: testcontainers-go — a large dependency tree for what the docker CLI already does;
  AGENTS.md asks for the standard library only.

**Topology**

- `service-tests/compose.yaml` runs only PostgreSQL (`postgres:18-alpine`), on a network with the
  fixed name `gac-service-tests`, data on `tmpfs`, `pg_isready` healthcheck so
  `docker compose up --wait` returns when it accepts connections. It also publishes host port
  `55432`, used only by the test process to administer databases.
- Each test starts its own gac containers from the image with `docker run -d` through `os/exec`
  (no Docker SDK), attached to `gac-service-tests` and labelled `gac-service-test=true`. gac
  reaches PostgreSQL as `postgres:5432` on that network.
- The container's HTTP port is published on a random loopback port (`-p 127.0.0.1::<port>`), read
  back with `docker port`. Because the host port is random, every scenario can run in its own
  container, including "Default port" (no `GAC_HTTP_PORT`, container port 8080).

**What the tests observe**

- The service only through HTTP on the published port.
- Exit code with `docker wait`, output with `docker logs` (stdout and stderr kept apart), signals
  with `docker stop --time 15` (`SIGTERM`, then `SIGKILL` after 15s, so a hang shows up as a
  non-zero exit code and a stop that takes longer than 10s).
- "Never accepts HTTP connections" means no HTTP response before the container exits. A TCP connect
  is not enough: Docker's port proxy accepts connections even when nothing listens in the container.
- The tests observe effects through the public endpoints whenever one built for a business
  purpose exposes them. They read the database directly only when no such endpoint exists;
  an endpoint is never added just to make something testable. In this change no endpoint
  exposes the migration history, so the migration scenarios read `goose_db_version`, and
  "Migration history is corrupt" sets up its table before start.

**Harness**

- Go package `servicetests` behind the build tag `servicetest`, so `make check` does not need
  Docker. `TestMain` checks that the image exists (`docker image inspect`) and fails with a hint
  to use `make service-test` if not.
- Each test creates its own database (`CREATE DATABASE gac_test_<random>`) through the admin URL
  `GAC_SERVICE_TEST_DATABASE_URL` (default
  `postgres://gac:gac@localhost:55432/gac?sslmode=disable`); gac gets the same database at
  `postgres:5432`. Per-test databases and containers keep tests independent and allow
  `t.Parallel()`.
- Cleanup removes each test's containers (`docker rm -f`) and drops its database; on failure the
  test logs the container's `docker logs`.
- The image name comes from `GAC_SERVICE_TEST_IMAGE`, default `gac:service-test`.
- "Database down" is produced for real by dropping the test database `WITH (FORCE)`, which
  terminates gac's connections and prevents reconnection. "Database too slow" stays a unit test
  with a pinger that blocks until its context ends.

**Make target**

- `make service-test`: `docker build -t gac:service-test .`, `docker compose up -d --wait`,
  `go test -tags servicetest -count=1 ./service-tests/...`, then always removes the containers
  labelled `gac-service-test=true` and runs `docker compose down -v`, keeping the test exit status.

### D8. CI

A second job, `service-test`, in `.github/workflows/CI.yml`, on the same triggers as `check`:
checkout, `actions/setup-go` from `go.mod`, `make service-test`. GitHub-hosted Ubuntu runners
include Docker with the Compose plugin and BuildKit, so nothing else is installed.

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
- [Service tests need Docker and an image build] → Kept out of `make check` by a build tag; BuildKit
  cache mounts keep rebuilds to seconds; one PostgreSQL container shared through per-test databases.
- [Docker's port proxy accepts TCP connections for stopped services] → Tests assert on HTTP
  responses, never on TCP connects.
- [Leftover containers after an interrupted run] → Containers are labelled; `make service-test`
  removes them before and after the run.
- [Port 55432 may be busy on a developer machine] → Overridable through
  `GAC_SERVICE_TEST_DATABASE_URL` and the compose port mapping.
- [First third-party modules] → Limited to pgx and goose, both justified above.

## Migration Plan

Nothing is deployed yet, so there is nothing to migrate or roll back. Merging this change makes
`make service-test` available; `AGENTS.md` is updated in the same change to drop its
"Not available yet" note.
