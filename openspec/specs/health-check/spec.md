# health-check Specification

## Purpose

Lets operators, orchestrators and load balancers find out whether gac is alive and whether it is
ready to serve traffic, including whether its PostgreSQL database is reachable.

## Requirements

### Requirement: Liveness endpoint
gac SHALL answer `GET /health/live` with status `200` and the JSON body `{"status":"ok"}` whenever
the process is serving HTTP requests. The liveness answer SHALL NOT depend on the database.

#### Scenario: Liveness reports ok
- **WHEN** a client sends `GET /health/live` to a running gac
- **THEN** gac answers `200` with `Content-Type: application/json` and the body `{"status":"ok"}`

#### Scenario: Liveness does not depend on the database
- **GIVEN** gac is running and PostgreSQL stops answering
- **WHEN** a client sends `GET /health/live`
- **THEN** gac answers `200` with the body `{"status":"ok"}`

### Requirement: Readiness endpoint checks the database
gac SHALL answer `GET /health/ready` with status `200` and the JSON body
`{"status":"ok","checks":{"database":"ok"}}` when PostgreSQL answers a check query within 2 seconds.

#### Scenario: Readiness reports ok when the database is up
- **GIVEN** gac is running and PostgreSQL is reachable
- **WHEN** a client sends `GET /health/ready`
- **THEN** gac answers `200` with `Content-Type: application/json` and the body
  `{"status":"ok","checks":{"database":"ok"}}`

### Requirement: Readiness reports an unavailable database
gac SHALL answer `GET /health/ready` with status `503` and the JSON body
`{"status":"unavailable","checks":{"database":"unavailable"}}` when PostgreSQL does not answer the
check query within 2 seconds or answers with an error. The body SHALL NOT expose error details.

#### Scenario: Readiness reports unavailable when the database is down
- **GIVEN** gac is running and PostgreSQL returns an error to the check query
- **WHEN** a client sends `GET /health/ready`
- **THEN** gac answers `503` with `Content-Type: application/json` and the body
  `{"status":"unavailable","checks":{"database":"unavailable"}}`

#### Scenario: Readiness reports unavailable when the database is too slow
- **GIVEN** gac is running and PostgreSQL does not answer the check query within 2 seconds
- **WHEN** a client sends `GET /health/ready`
- **THEN** gac answers `503` with the body
  `{"status":"unavailable","checks":{"database":"unavailable"}}` within 3 seconds

### Requirement: Health endpoints accept only GET
The health endpoints SHALL accept only the `GET` and `HEAD` methods and SHALL answer any other
method with status `405` and an `Allow: GET, HEAD` header.

#### Scenario: POST to a health endpoint is rejected
- **WHEN** a client sends `POST /health/ready`
- **THEN** gac answers `405` with the header `Allow: GET, HEAD`
