# Design

## Context

- `internal/authz/domain` has `ResourceURN` (three unexported string parts, comparable with `==`,
  each part 1–64 ASCII letters, digits or hyphens, constants `minPartLength`/`maxPartLength`),
  `Resource` (identified by its URN, rejects the zero URN) and the sentinel
  `ErrInvalidResourceURN`. There is no repository yet, by design of the previous change.
- `internal/platform/postgres` opens a `*pgxpool.Pool` (`Open`) and applies the embedded goose
  migrations at startup (`Migrate`, serialized by an advisory lock). `migrations/` holds only
  `00001_baseline.sql`, which creates no schema.
- `make service-test` starts PostgreSQL with `service-tests/compose.yaml` (reachable from the host
  at `localhost:55432`, user/password `gac`, a role allowed to create databases), builds the gac
  image and runs `go test -tags servicetest ./service-tests/...`. Each service test creates its own
  database and drops it at the end.
- `AGENTS.md` describes two test levels: unit tests (no database) and service tests (gac from
  outside, through its endpoints). The adapter cannot be covered by either: unit tests have no
  database, and no endpoint exposes resources yet (adding one for testing is forbidden). See D6.

Requirements are in `specs/resources/spec.md`.

## Goals / Non-Goals

**Goals:**
- A repository port whose outcomes the HTTP change can map directly: not found → `404`,
  already exists → `409`, invalid URN → `400`, anything else → `500`.
- A schema that enforces the URN length limits and uniqueness by itself, so no writer can store a
  resource the domain could not load back.

**Non-Goals:**
- Transactions spanning several repository calls, a unit of work, or a list/search operation.
- Enforcing the URN character set in the database (only lengths, as requested; see D3).
- Wiring the repository into `cmd/gac`: nothing would call it until the app service exists.

## Decisions

### D1. The port and its errors

New file `internal/authz/domain/resource_repository.go`:

```go
// ResourceRepository stores resources, each under its resource URN.
type ResourceRepository interface {
    Add(ctx context.Context, resource *Resource) error
    Get(ctx context.Context, urn ResourceURN) (*Resource, error)
    Delete(ctx context.Context, urn ResourceURN) error
}

var (
    ErrResourceNotFound      = errors.New("resource not found")
    ErrResourceAlreadyExists = errors.New("resource already exists")
)
```

- Names follow the ubiquitous language of the spec ("add", "get", "delete"). `Add` rather than
  `Save`: it never updates, and a duplicate is an error, which matches the coming
  `PUT`-creates semantics and keeps "already exists" meaningful.
- `context` is standard library, so the domain stays free of infrastructure imports.
- Two sentinel errors, distinct from `ErrInvalidResourceURN`; callers use `errors.Is`. Every error
  returned by the repository wraps at most one of the three sentinels, so `errors.Is` is true for
  one kind only. Any other failure (connection, timeout) is returned wrapped but without any of
  them: that is the "other failure" kind of the spec. Alternative
  considered: one `ErrResourceStorage` type with a kind field; rejected as heavier than the two
  outcomes callers need to branch on.
- Every error returned by `Add`, `Get` and `Delete` names the operation and the resource URN in
  canonical form, wrapping the sentinel or the underlying error:
  - `adding resource urn:gac:acme:document:42: resource already exists`
  - `getting resource urn:gac:acme:document:404: resource not found`
  - `deleting resource urn:gac:acme:document:404: resource not found`

  The URN is safe to log: it has already been validated, unlike the raw input of an invalid URN,
  which is never echoed. The URN is in the message only, not in a field. Alternative
  considered: typed errors (`ResourceNotFoundError` with a `URN()` method, matching the sentinel
  through `errors.Is`) read with `errors.As`; rejected for now because every caller already knows
  the URN it passed. It can be added later without breaking callers, as long as the typed error
  still matches the sentinel.
- The interface lives in `domain`, as `AGENTS.md` requires for repositories, even though its
  only consumer (the app service) does not exist yet.

### D2. Migration `00002_create_resources.sql`

```sql
-- +goose Up
CREATE TABLE resources (
    id         uuid NOT NULL DEFAULT uuidv7(),
    urn_tenant varchar(64) COLLATE "C" NOT NULL,
    urn_type   varchar(64) COLLATE "C" NOT NULL,
    urn_id     varchar(64) COLLATE "C" NOT NULL,
    CONSTRAINT resources_pkey PRIMARY KEY (id),
    CONSTRAINT resources_urn_key UNIQUE (urn_tenant, urn_type, urn_id),
    CONSTRAINT resources_urn_tenant_not_empty CHECK (urn_tenant <> ''),
    CONSTRAINT resources_urn_type_not_empty   CHECK (urn_type <> ''),
    CONSTRAINT resources_urn_id_not_empty     CHECK (urn_id <> '')
);

-- +goose Down
DROP TABLE resources;
```

- Naming convention, recorded in the Database section of `AGENTS.md` for every later table: the
  surrogate primary key of a table is always `id`, an internal key never
  shown to callers. The parts of the public resource URN are stored as `urn_tenant`, `urn_type`
  and `urn_id`: the `urn_` prefix keeps them apart from `id` and groups them as the one public
  identity. The adapter maps them to and from the URN's `Tenant()`, `Type()` and `ID()`, so the
  domain keeps its ubiquitous language.
- Dedicated primary key `id`, a UUID version 7 generated by the database with the
  built-in `uuidv7()` (PostgreSQL 18, the version run by the service-test environment). Version 7
  rather than 4 because ids sort by insertion time: internal queries can `ORDER BY id` without a
  separate timestamp column, and inserts append to the end of the primary key index instead of
  scattering across it. The order is strict only within one database session. Across concurrent
  sessions it follows each server process's clock reading, not commit order, so nothing may rely
  on it as an exact sequence. The key also gives later tables (attributes, policies) a compact,
  stable key to reference instead of the three-column URN. Generated by the database, not in Go: the standard library has no UUID
  generator and a third-party module is not justified for one default value.
- The key stays inside the adapter: it is not part of the domain (the resource's identity is its
  URN), not returned by the port and not selected by the adapter's queries. Internal queries may
  order by it, but never return it.
- `varchar(64)` caps the length in characters; the `CHECK`s enforce the minimum of 1. Every
  valid part is ASCII, so characters equal the bytes the domain counts.
- The unique constraint `resources_urn_key` on `(urn_tenant, urn_type, urn_id)` is the "unique together"
  rule and the index that `Get` and `Delete` look resources up by.
- `COLLATE "C"`: byte-wise comparison and ordering, case-sensitive and independent of the
  database's default locale. Alternative: the database default collation, which is also
  case-sensitive for equality when deterministic but whose ordering depends on the server locale.
- No timestamps or other columns: the domain has no such state. Attributes come later, in a new
  migration.
- Never edited after merge; later schema changes add migrations.

### D3. Lengths in the database, character set in the domain only

The request asks for the domain's length limits. The character rule (`^[A-Za-z0-9-]+$`) stays in
the domain only: duplicating a regular expression in SQL doubles the places to change. Rows are
written only through the adapter, which receives validated URNs. When loading a row, the adapter
rebuilds the URN with `domain.NewResourceURN`, so a row with forbidden characters, written by hand,
surfaces as an error rather than as a corrupt `Resource`. That error keeps the message of the
cause but does not wrap `ErrInvalidResourceURN`: the caller's URN is valid and the stored data is
not, so it is an "other failure" (`500`), not an "invalid resource URN" (`400`). It has no test: `Get`
looks up the exact, already validated URN, so it cannot select such a row.

### D4. The PostgreSQL adapter

Package `internal/authz/infra/postgres` (package `postgres`), file `resource_repository.go`:

```go
type ResourceRepository struct { pool *pgxpool.Pool }

func NewResourceRepository(pool *pgxpool.Pool) (*ResourceRepository, error) // rejects nil
var _ domain.ResourceRepository = (*ResourceRepository)(nil)
```

- `Add`: `INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)
  ON CONFLICT (urn_tenant, urn_type, urn_id) DO NOTHING`; `id` takes its default. Zero rows affected
  → `ErrResourceAlreadyExists`. The conflict target names the URN columns, so only a duplicate
  URN is reported as "already exists"; any other violation stays an error. `ON CONFLICT DO NOTHING` waits for a
  concurrent insert of the same key to commit, then inserts nothing, so concurrent adds yield one
  success and one "already exists" without inspecting PostgreSQL error codes. Alternative: a plain
  `INSERT` and mapping SQLSTATE `23505` from `*pgconn.PgError`; rejected because it couples the
  outcome to an error code string and to which constraint fired.
- `Get`: `SELECT urn_tenant, urn_type, urn_id FROM resources
  WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3`.
  `pgx.ErrNoRows` → `ErrResourceNotFound`; otherwise rebuild with `NewResourceURN` then
  `NewResource`.
- `Delete`: `DELETE FROM resources WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3`.
  Zero rows affected → `ErrResourceNotFound`.
- Guards before any query: `Add(nil)` returns an error; a zero `ResourceURN` passed to `Get` or
  `Delete`, or held by a `Resource` (impossible through `NewResource`, but a zero `Resource{}`
  value can be written outside the package), returns an error wrapping `ErrInvalidResourceURN`.
  These guards are covered by unit tests, which need no database because the pool is never used.
  Their pool points to a port where nothing listens (`127.0.0.1:1`), because these tests must
  never reach a database: a missing guard fails with a connection error instead of touching real
  data.
- Parameters are always bound (`$1`…), never interpolated. SQL texts are package constants.
- Accepts the concrete `*pgxpool.Pool` that `cmd/gac` already holds. Alternative: a small
  `Exec`/`QueryRow` interface that a `pgx.Tx` would also satisfy; deferred until a use case needs
  transactions, which is a backward-compatible widening.
- The package name `postgres` collides with `internal/platform/postgres`; callers that need both
  alias one (for example `authzpostgres`), as `cmd/gac` already does with `healthhttp`.

### D5. No domain unit tests

The port has no behaviour to unit-test, and checking that `errors.New` values differ under
`errors.Is` would only test Go. What matters is which errors the repository returns, so "Errors are
not mixed" is covered by an adapter test (D6). No in-memory fake is added: no consumer needs one
yet.

### D6. Adapter tests against the service-test PostgreSQL

- File `internal/authz/infra/postgres/resource_repository_db_test.go`, build tag `servicetest`
  (the tag `make lint` already enables), package `postgres_test`. Without the tag, `make test`
  does not compile them, so unit tests keep needing no database.
- Each test gets a fresh, empty database and applies every migration from scratch, never reusing
  a schema left by another test or run: connect to the admin URL (`GAC_SERVICE_TEST_DATABASE_URL`,
  default `postgres://gac:gac@localhost:55432/gac?sslmode=disable`, the same variable and default
  as `service-tests/harness_test.go`), `CREATE DATABASE gac_test_<random>`, open it with
  `platform/postgres.Open`, apply the real migrations with `platform/postgres.Migrate`, and drop
  it with `WITH (FORCE)` on cleanup. Tests run in parallel. If PostgreSQL is unreachable the tests
  fail rather than skip, like the service tests. The helper is a few lines duplicated from the
  service-test harness, which lives in a test-only package and cannot be imported.
- "Database refuses …" scenarios write rows with plain SQL through the pool, bypassing the adapter.
- "Errors are not mixed": one table-driven test with a row per operation of the spec's table (get,
  delete and add with an empty URN are three rows) and its expected sentinel. For each row,
  `errors.Is` is true for the expected sentinel and false for the other two.
- "Database failure is not reported as not found": close the pool, then call `Get`; the error
  matches none of the three sentinels.
- Id order: two separate `INSERT`s on the same connection get ids of UUID version 7 in increasing
  order. The single connection matters because PostgreSQL guarantees the order only per session
  (D2). Distinctness is not tested: the primary key guarantees it.
- Test layout, also for the adapter's unit tests: a short comment says what each test verifies and
  why. `// Setup`, `// SUT` and `// Assert` then follow the scenario's GIVEN, WHEN and THEN. A test
  with nothing to set up omits `// Setup`.
- Every test takes its context from `testContext(t)`. Helpers live in `helpers_test.go` (no build
  tag, shared with the unit tests) and `helpers_db_test.go` (`servicetest` tag). `adminExec` keeps
  its own context because it also runs during cleanup.
- "Concurrent adds of the same URN": two goroutines call `Add` on the same URN at once; exactly
  one `nil` and one `ErrResourceAlreadyExists`.
- `Makefile`: `service-test` runs `go test -tags servicetest -count=1 ./service-tests/...
  ./internal/authz/infra/postgres/...`, so CI runs them with no workflow change. The image build
  still precedes them; they do not use it.
- `AGENTS.md`, Testing: add adapter tests as a level between unit and service tests: tests of an
  `infra` adapter against the real PostgreSQL of the service-test environment, next to the
  adapter, behind the `servicetest` tag, run by `make service-test`. Alternative considered:
  covering the adapter only through service tests once the HTTP API exists; rejected because the
  storage rules (limits, concurrency, error mapping) would stay untested until then, and the
  request asks for adapter tests.

### D7. Startup behaviour

No change to `cmd/gac` or the startup sequence. The existing `Migrate` step applies `00002` on the
next start; the existing service test "Fresh database is migrated" already checks that every
shipped migration is recorded once, so it covers `00002` without modification.
`migrations/migrations_test.go` is removed rather than extended: `//go:embed *.sql` embeds every
migration by construction, and the adapter tests apply the real migrations and use the `resources`
table, so a migration missing from the binary already fails them.

## Risks / Trade-offs

- [Adapter tests depend on Docker and the compose PostgreSQL] → They run only under
  `make service-test`, which already requires both; `make check` stays database-free.
- [Two sources of truth for the 64-character limit (Go constant and SQL)] → The adapter tests
  cover both limits ("Parts of maximum length are stored", "Database refuses a part that is too
  long"); a change to one without the other fails them.
- [Rows with forbidden characters can be inserted by hand] → D3: they can never be
  loaded as an invalid resource; the check on load reports an "other failure".
- [`uuidv7()` exists only from PostgreSQL 18; migration `00002` fails on an older server, and
  startup stops as the "Failed migration stops startup" requirement says] → PostgreSQL 18 becomes
  the minimum version, stated in `README.md`. The service-test environment already runs
  `postgres:18-alpine`.
- [`COLLATE "C"` is fixed in a merged migration] → Changing it later needs a new migration; it
  only affects ordering, which no requirement uses yet.

## Migration Plan

- The database starts empty each time and gac applies every migration from scratch at startup,
  `00001` then `00002`, under the existing advisory lock. There is no existing data to migrate and
  no database left ahead of an older image, so no upgrade or rollback procedure is needed. The
  `Down` section exists only to follow the goose file convention.
