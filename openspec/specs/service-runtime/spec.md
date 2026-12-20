# service-runtime Specification

## Purpose

Defines how gac runs as a process: how it is configured through environment variables, what it
checks and prepares at startup (database connection and schema migrations), and how it shuts down.

## Requirements

### Requirement: HTTP port configuration
gac SHALL listen for HTTP requests on the TCP port given by the `GAC_HTTP_PORT` environment
variable, on all network interfaces. When `GAC_HTTP_PORT` is unset or empty, gac SHALL listen on
port `8080`.

#### Scenario: Port from the environment
- **GIVEN** `GAC_HTTP_PORT` is `9090` and the other configuration is valid
- **WHEN** gac starts
- **THEN** gac answers `GET /health/live` on port `9090`

#### Scenario: Default port
- **GIVEN** `GAC_HTTP_PORT` is unset and the other configuration is valid
- **WHEN** gac starts
- **THEN** gac answers `GET /health/live` on port `8080`

### Requirement: Invalid HTTP port is rejected
When `GAC_HTTP_PORT` is set to a value that is not an integer between 1 and 65535, gac SHALL exit
with a non-zero status before listening, and SHALL write an error naming `GAC_HTTP_PORT` to
standard error.

#### Scenario: Non-numeric port
- **GIVEN** `GAC_HTTP_PORT` is `http`
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status and its standard error mentions `GAC_HTTP_PORT`

#### Scenario: Port out of range
- **GIVEN** `GAC_HTTP_PORT` is `70000`
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status and its standard error mentions `GAC_HTTP_PORT`

### Requirement: Database connection configuration
gac SHALL connect to the PostgreSQL database described by the `GAC_DATABASE_URL` environment
variable, a PostgreSQL connection string in URL (`postgres://...`) or keyword/value form. The
variable is required.

#### Scenario: Missing database URL
- **GIVEN** `GAC_DATABASE_URL` is unset or empty
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status before listening and its standard error mentions
  `GAC_DATABASE_URL`

#### Scenario: Malformed database URL
- **GIVEN** `GAC_DATABASE_URL` is `postgres://%zz`
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status before listening and its standard error mentions
  `GAC_DATABASE_URL`

### Requirement: Configuration errors do not leak secrets
When gac reports an error about `GAC_DATABASE_URL`, it SHALL NOT write the password contained in the
connection string to its output.

#### Scenario: Password is not printed
- **GIVEN** `GAC_DATABASE_URL` points to an unreachable host with the password `s3cret`
- **WHEN** gac starts and fails to connect
- **THEN** neither its standard output nor its standard error contain `s3cret`

### Requirement: Startup requires a reachable database
At startup gac SHALL verify that PostgreSQL is reachable before it starts listening. When the
database cannot be reached within 10 seconds, gac SHALL exit with a non-zero status.

#### Scenario: Database unreachable at startup
- **GIVEN** `GAC_DATABASE_URL` points to a host and port where no PostgreSQL is listening
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status within 15 seconds and never accepts HTTP connections

### Requirement: Schema migrations are applied at startup
At startup, after connecting to PostgreSQL and before it starts listening, gac SHALL apply every
versioned schema migration shipped with the binary that the database has not applied yet, in
version order. Migrations already applied SHALL NOT be applied again.

#### Scenario: Fresh database is migrated
- **GIVEN** an empty PostgreSQL database
- **WHEN** gac starts
- **THEN** the database records every migration shipped with gac as applied before gac answers
  `GET /health/ready`

#### Scenario: Restart does not reapply migrations
- **GIVEN** a database on which gac has already applied every shipped migration
- **WHEN** gac is stopped and started again against the same database
- **THEN** gac starts successfully and each migration is recorded as applied exactly once

### Requirement: Failed migration stops startup
When gac cannot apply the pending migrations, because a migration fails or because the database's
migration history cannot be read, gac SHALL exit with a non-zero status without starting to listen.

#### Scenario: Migration history is corrupt
- **GIVEN** a database whose migration history table exists but has an incompatible structure
- **WHEN** gac starts
- **THEN** gac exits with a non-zero status and never accepts HTTP connections

### Requirement: Concurrent instances migrate safely
When several gac instances start at the same time against the same database, each migration SHALL
be applied exactly once and every instance SHALL start successfully.

#### Scenario: Two instances start together
- **GIVEN** an empty PostgreSQL database
- **WHEN** two gac instances start at the same time against it
- **THEN** both answer `GET /health/ready` with `200` and each migration is recorded as applied
  exactly once

### Requirement: Graceful shutdown
On `SIGTERM` or `SIGINT`, gac SHALL stop accepting new connections, let in-flight requests complete
for up to 10 seconds, close its database connections and exit with status `0`.

#### Scenario: Shutdown on SIGTERM
- **GIVEN** gac is running and idle
- **WHEN** gac receives `SIGTERM`
- **THEN** gac exits with status `0` within 10 seconds and stops accepting HTTP connections
