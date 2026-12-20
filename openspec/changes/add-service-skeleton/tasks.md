# Tasks

Test names follow the spec scenarios (AGENTS.md, "Testing"). Package layout, dependencies and
service-test mechanics are in `design.md` (D1–D9).

## 1. Project setup

- [x] 1.1 Create `migrations/migrations.go` exposing `var FS embed.FS` over `*.sql` (standard library only), and `migrations/00001_baseline.sql` (no-op `SELECT 1;` with goose Up/Down annotations) (design D2); verify with a unit test in `migrations` that `FS` contains `00001_baseline.sql`
- [x] 1.2 Delete the root library package (`gac.go`, `gac_test.go`) (design D9); verify `make check` passes and `go test ./...` still runs the `migrations` test (no "matched no packages" warning)

## 2. Configuration

- [x] 2.1 Implement `internal/platform/config`: `Config` value object with `HTTPPort()` and `DatabaseURL()`, built by `Load(lookup func(string) (string, bool)) (Config, error)`; default port `8080`; errors name the offending variable; no method prints the URL (design D4)
- [x] 2.2 Unit-test `config.Load` in `config_test` for scenarios "Port from the environment", "Default port", "Non-numeric port", "Port out of range" and "Missing database URL" (unset and empty); verify `go test ./internal/platform/config/...` passes

## 3. Health use case and endpoints

- [x] 3.1 Implement `internal/health/app.Readiness` with a consumer-declared `Pinger` interface and a 2-second check timeout, returning a report of the database state (design D3, D6)
- [x] 3.2 Implement `internal/health/http` handlers registered on an `http.ServeMux` as `GET /health/live` and `GET /health/ready`, with the fixed JSON bodies and status codes of `specs/health-check/spec.md`; errors are logged, never written to the response (design D6)
- [x] 3.3 Unit-test with a fake pinger and `httptest`: "Liveness reports ok", "Readiness reports ok when the database is up", "Readiness reports unavailable when the database is down", "Readiness reports unavailable when the database is too slow" (pinger blocks until its context ends; assert answer within 3s), "POST to a health endpoint is rejected" (status `405`, `Allow: GET, HEAD`); verify `go test ./internal/health/...` passes

## 4. Runnable binary and service-test harness

- [x] 4.1 Implement `internal/platform/postgres.Open(ctx, url)`: parse with `pgxpool.ParseConfig`, create the pool, `Ping` within 10 seconds, close the pool on failure; errors never include the connection string; add `github.com/jackc/pgx/v5` with `go get` in this task, as the first code that imports it (design D1, D4, D5); verify with a unit test that a malformed URL returns an error not containing its password, and that `go mod tidy` leaves `go.mod`/`go.sum` unchanged
- [x] 4.2 Implement `internal/platform/postgres.Migrate(ctx, pool)`: goose `Provider` over `migrations.FS`, dialect postgres, `*sql.DB` from `stdlib.OpenDBFromPool`, `lock.NewPostgresSessionLocker()`; add `github.com/pressly/goose/v3` with `go get` in this task (`pgx/v5/stdlib` is already part of the pgx module) (design D2); verify `go build ./...` and `go vet ./...` pass and `go mod tidy` leaves `go.mod`/`go.sum` unchanged (behaviour is covered by the service tests in group 5)
- [x] 4.3 Implement `cmd/gac`: `main` calls `run(ctx, lookupEnv, stderr) int` following the sequence of design D5 (config → Open → Migrate → listen → serve → graceful shutdown on `SIGINT`/`SIGTERM`, 10s shutdown timeout, `ReadHeaderTimeout` 5s, slog JSON on stderr); wrap database URL errors as `GAC_DATABASE_URL: ...`; unit-test `run` for "Missing database URL" and "Non-numeric port" (non-zero code, stderr names the variable)
- [x] 4.4 Add `Dockerfile` (multi-stage, static `CGO_ENABLED=0` build, `distroless/static-debian12:nonroot`, `EXPOSE 8080`, exec-form `ENTRYPOINT ["/gac"]`) and `.dockerignore` (design D7); verify `docker build -t gac:service-test .` succeeds, `docker image inspect` shows exec-form entrypoint and a non-root user, and `docker run --rm gac:service-test` exits non-zero naming `GAC_DATABASE_URL`
- [x] 4.5 Update `service-tests/compose.yaml` (network named `gac-service-tests`) and the `service-test` target in `Makefile` (build the image, up `--wait`, run the tests, always remove labelled containers and `down -v`, keep the test exit status) (design D7); verify `make service-test` cleans up containers and network even when a test fails
- [x] 4.6 Rewrite the harness in `service-tests/` around the docker CLI via `os/exec`: `TestMain` checks the image; helpers create a per-test database, `docker run` gac on the compose network with given env and a random published port, wait for `/health/live`, read exit code (`docker wait`), stdout/stderr (`docker logs`), stop (`docker stop`), and clean up containers and database (design D7); verify `make check` does not compile or run these tests

## 5. Service tests

- [x] 5.1 Service tests for `health-check`: "Liveness reports ok", "Readiness reports ok when the database is up", "Liveness does not depend on the database" and "Readiness reports unavailable when the database is down" (drop the test database `WITH (FORCE)` while gac runs); verify `make service-test` passes
- [x] 5.2 Service tests for configuration: "Port from the environment" (`GAC_HTTP_PORT=9090`, container port 9090 published), "Default port" (no `GAC_HTTP_PORT`, container port 8080 published), "Missing database URL", "Malformed database URL", "Non-numeric port", "Port out of range" (non-zero `docker wait` code, `docker logs` stderr names the variable, no HTTP response before exit); verify `make service-test` passes
- [x] 5.3 Service tests for startup: "Database unreachable at startup" (`postgres:1` on the compose network; exit within 15s, no HTTP response) and "Password is not printed" (password `s3cret` absent from `docker logs` stdout and stderr); verify `make service-test` passes
- [x] 5.4 Service tests for migrations: "Fresh database is migrated", "Restart does not reapply migrations" (`docker stop`, then a new container on the same database), "Two instances start together" (two containers), checking `goose_db_version` directly; "Migration history is corrupt" (non-zero exit, no HTTP response); verify `make service-test` passes
- [x] 5.5 Service test "Shutdown on SIGTERM": `docker stop` returns within 10 seconds, `docker wait` reports `0`, and the published port no longer answers HTTP; verify `make service-test` passes

## 6. CI and documentation

- [ ] 6.1 Add a `service-test` job to `.github/workflows/CI.yml` (checkout, setup-go from `go.mod`, `make service-test`, timeout 15 minutes) next to `check` (design D8); verify the job passes on the pull request
- [x] 6.2 Update `AGENTS.md`: remove "Not available yet" from the `make service-test` row and state it builds the gac image and needs Docker with Compose; add `internal/platform/` to the architecture tree as the home of cross-cutting technical code; update the Testing section: service tests build the gac Docker image, run containers from it against PostgreSQL from Docker Compose, and observe them only from outside (HTTP; exit code, logs and signals through the docker CLI); they observe effects through an endpoint built for a business purpose when one exists, read the database directly otherwise, and never add an endpoint only for testing; verify the commands table matches the `Makefile`
- [x] 6.3 Update `README.md`: environment variables (`GAC_HTTP_PORT`, `GAC_DATABASE_URL`), how to run gac locally against the compose PostgreSQL, how to build the image and run gac with `docker run` on the compose network, the health endpoints, and how to run the service tests; verify the documented commands run as written

## 7. Final verification

- [x] 7.1 Run `make check` and `make service-test` locally; both pass
- [x] 7.2 Run `openspec validate add-service-skeleton --strict`; it passes
- [x] 7.3 Check that every scenario in `specs/health-check/spec.md` and `specs/service-runtime/spec.md` has a test named after it
