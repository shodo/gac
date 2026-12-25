# AGENTS.md

Instructions for anyone, human or AI agent, who changes code in this repository.

## What gac is

gac (Go Access Control) is an authorization **service** written in Go. It exposes a public API
over the network and stores its data in PostgreSQL. It is not a library: other applications call
it, they do not import it.

## Commands

| Command | What it runs | When |
| --- | --- | --- |
| `make check` | gofmt check, `go vet`, golangci-lint (`.golangci.yml`), unit tests | Before every commit. Must pass. |
| `make service-test` | Builds the gac Docker image, starts a real PostgreSQL with Docker Compose, then runs the service tests against the image and the adapter tests against that PostgreSQL (needs Docker with the Compose plugin) | Before opening a pull request that is not an OpenSpec change. The factory's implementer never runs it: the reviewer's workflow does, after the implementer, and asks for a fix when it fails. Whoever writes service or adapter tests checks that they compile with `go vet -tags servicetest ./service-tests/... ./internal/.../infra/...` (seconds). |
| `make check-branch-name` | Fails if the branch touches `openspec/changes/` and is not named `change/<name>` (compares with `origin/main`: run `git fetch` first) | Before opening a pull request. |

A change is complete only when every command above passes (for an OpenSpec change made by the factory, `make service-test` runs in the reviewer's workflow).

## Workflow

- Every change to the specs starts as an OpenSpec change in `openspec/changes/<name>/`
  (proposal, design, specs, tasks).
- A technical change that does not change the specs is a refactoring: it goes on a
  `refactor/<name>` branch with its own pull request, without an OpenSpec change. If it needs a
  service test to change, it does change the specs: make it an OpenSpec change.
- Every change lives on its own branch named `change/<name>`, with the same `<name>` as its
  directory in `openspec/changes/`. Create the branch before writing the proposal. One change per
  branch, one pull request per branch. CI rejects pull requests that touch `openspec/changes/`
  from any other branch.
- A change is merged only once it is archived: run `openspec archive <name>` on its branch and
  commit the result. CI keeps a `change/<name>` pull request red until then.
- Implement only what the change's specs and tasks describe. If a task is unclear, or the specs
  look wrong or incomplete, stop and report it: never edit the specs to fit the implementation.
- Mark each task done in `tasks.md` as soon as it is implemented and its tests pass.
- Commit once per task group in `tasks.md`, as soon as every task in the group is done and
  `make check` passes. Do not bundle several groups in one commit. Name the group in the commit
  message, for example `feat(authz): add policy value objects (tasks 2.1–2.3)`.

## Architecture

gac follows Domain-Driven Design with a hexagonal (ports and adapters) structure.

```
cmd/gac/                  main: reads config, wires dependencies, starts the server
internal/<context>/       one package tree per bounded context
    domain/               entities, value objects, repository interfaces
    app/                  use cases (application services)
    infra/postgres/       repository implementations
    http/                 HTTP handlers: translate requests to use cases and back
internal/platform/        cross-cutting technical code shared by contexts (configuration, PostgreSQL)
migrations/               versioned SQL migrations
service-tests/            service tests
```

- Dependencies point inward only: `http` and `infra` depend on `app` and `domain`; `app` depends
  on `domain`; `domain` depends on nothing but the standard library. A `domain` package never
  imports `database/sql`, `net/http` or an `infra` package.
- Use the domain's ubiquitous language: the same names in specs, code, tests and API.
- Entities have an identity and expose behaviour (`role.Grant(permission)`), not raw data.
- Value objects are immutable, compared by value and validated when created.
- Changes to an aggregate go through its root.
- Repository interfaces live in `domain`; their implementations live in `infra`.
- Use cases live in `app/`, one type per use case, named with a verb and an object
  (`GetResource`, `AddResource`), with a single method `Execute(ctx, input)`. The input is a
  plain struct holding the caller's raw values, named after the use case with the suffix `Query`
  for a use case that only reads (`GetResourceQuery`) or `Command` for one that changes state
  (`AddResourceCommand`). The use case builds the domain values from it, validates it and applies
  defaults.
- A use case returns either an `*app.Error`, for a failure the caller can act on, or any other
  error wrapped with its context (`fmt.Errorf("getting resource %s: %w", urn, err)`), which callers
  treat as unexpected. An `*app.Error` has a kind (such as invalid input or not found) and a public
  message that names the field and the rule it breaks (`limit: must be between 1 and 100`), never
  the value received. Each bounded context defines its own `Error` in its `app` package.
- Handlers only translate: request → use case input, result → response, error kind → status.
  They never validate input, apply defaults or match domain errors; they log only unexpected errors.

## Go style

Object-oriented design, expressed in idiomatic Go:

- A "class" is a struct with methods. Keep fields unexported so that state can only change
  through methods.
- Every type with invariants has a constructor `NewX(...) (*X, error)` (or `(X, error)` for
  value objects) that validates them. Code outside the package must not be able to build an
  invalid value.
- Interfaces are small and declared by the package that consumes them, not next to the
  implementation. Accept interfaces, return concrete types.
- Prefer composition through named fields. Use struct embedding only to deliberately expose the
  full API of the embedded type, never to emulate inheritance.
- Do not:
  - add getters and setters for every field; when a getter is needed, name it `Name()`, not `GetName()`;
  - create an interface for every struct, or interfaces with an `I` prefix;
  - create `Base*` types, or names such as `Manager`, `Helper`, `Util`, `Impl`.
- Return errors, do not panic; wrap them with context (`fmt.Errorf("...: %w", err)`).
- No magic numbers or strings: give every literal with a meaning a named constant
  (`maxPartLength`, not `64`), declared next to the code that uses it. Constants use MixedCaps
  like any Go name, never `SCREAMING_SNAKE_CASE`. Test data may stay literal. `make lint`
  enforces this for numbers other than 0 and 1, and for strings repeated three times or more.
- Do not weaken `.golangci.yml` or the rules in `.golangci/`, or add `//nolint` to make a check
  pass: fix the code. If a rule is wrong for a case, say so in the change's design.
- SQL text is always a constant, and every value goes in as a parameter (`$1`, `$2`, ...): never
  build a query with `+`, `fmt.Sprintf` or `strings.Builder`. Names (databases, tables) cannot be
  parameters: when test code must build DDL with one, quote it with `pgx.Identifier{name}.Sanitize()`.
  `make lint` enforces the rule outside tests (`.golangci/ruleguard/rules.go`).

## Dependencies

Use only the Go standard library. A third-party module may be added only when the `design.md` of
the current change introduces it explicitly and explains why the standard library is not enough.

Development tools are not dependencies of gac: they run through `go run module@version`, pinned
in the `Makefile`, and stay out of `go.mod`. Today this is only golangci-lint. gac's own lint
rules live in a separate module, `.golangci/ruleguard`, so that the library they need stays out
of gac's `go.mod` too.

## Database

- PostgreSQL is the only database. The minimum version is PostgreSQL 18.
- The schema changes only through new versioned migrations in `migrations/`. Never edit a
  migration that has already been merged.
- Every table has a surrogate primary key named `id`: a UUID version 7 generated by PostgreSQL
  with `DEFAULT uuidv7()`. It is internal: never part of the domain, never returned by a
  repository and never exposed by the API.
- The parts of a public URN are stored as `urn_<part>` columns (for example `urn_tenant`,
  `urn_type`, `urn_id`) under a unique constraint on all of them, which is how rows are looked up.

## Testing

The test pyramid has three levels:

- **Unit tests**: next to the code they test (`*_test.go`), fast, with no network and no
  database. Prefer black-box tests in the `<package>_test` package. The domain is covered here.
- **Adapter tests**: tests of an `infra` adapter against a real PostgreSQL, next to the adapter
  (for example `internal/<context>/infra/postgres/*_db_test.go`), behind the `servicetest` build
  tag so that `make check` never compiles them. They use the PostgreSQL of the service-test
  environment, create a fresh database per test, apply the real migrations to it and drop it at
  the end. `make service-test` runs every package under `internal/<context>/infra/` with that
  tag, so a new adapter needs no change to the `Makefile`.
- **Service tests**: in `service-tests/`. They test gac as it is deployed, from outside: they build
  the gac Docker image, start containers from it against a real PostgreSQL run by Docker Compose,
  and observe them only through their public endpoints, plus exit code, logs and signals through
  the docker CLI.
  They observe an effect through an endpoint built for a business purpose whenever one exists, and
  read the database directly only when none does. Never add an endpoint just to make something
  testable.

Every scenario in a change's specs is covered by at least one test, at the lowest level that can
verify it. Name the test after the scenario.

Every test:

- reads in three parts, each marked with a comment: `// Setup` (inputs, fakes), `// SUT` (the
  one call to the code under test) and `// Assert` (the checks). Leave out a part only when it is
  empty. A comment above the test says what it verifies and why. In a table-driven test the
  comments go in the loop body;
- tests gac's code, not Go: never write a test that only checks a guarantee of the language or
  the standard library (for example that two `errors.New` sentinels do not match with
  `errors.Is`);
- fails when the behaviour it claims to verify is removed. Assert on what only that behaviour
  produces (the specific error or message, the state left unchanged after an earlier valid step),
  not only on an outcome that another path also produces, and do not add checks that pass for any
  implementation.

For every `*app.Error` a use case can return, a test checks that its public message does not
contain the value received.
