# Tasks

Requirements are in `specs/resource-api/spec.md`; types, routes, decoding and test placement in
`design.md` (D1–D5). This change starts only once `add-resource-attributes` is merged (design,
Context). Tests are black-box (`<package>_test`), named after the spec scenarios, with the
what-and-why comment and `// Setup`, `// SUT`, `// Assert` sections. Commit once per group, when
`make check` passes.

## 0. Prerequisite

- [ ] 0.1 Check that `add-resource-attributes` is merged into this branch:
  `migrations/00003_create_resource_attributes.sql` exists,
  `openspec/specs/resource-attributes/spec.md` exists, and
  `go doc ./internal/authz/domain ResourceAttributesRepository` succeeds. If any check fails, stop
  and report it: do not write domain, persistence or migration code in this change. This task
  changes no file and needs no commit

## 1. Use cases

- [ ] 1.1 Add the messages `invalid attribute name`, `invalid attribute value` and `too many
  attributes` to `internal/authz/app/errors.go`, and `internal/authz/app/get_resource_attributes.go`
  with `GetResourceAttributesQuery`, `GetResourceAttributes`, `NewGetResourceAttributes` and
  `Execute` (design D1); verify with unit tests in `get_resource_attributes_test.go` using a fake
  `domain.ResourceAttributesRepository`, as listed in design D5; `make check` passes
- [ ] 1.2 Add `internal/authz/app/update_resource_attributes.go` with `AttributeChangeInput`,
  `UpdateResourceAttributesCommand`, `UpdateResourceAttributes`, `NewUpdateResourceAttributes` and
  `Execute` (design D1); verify with unit tests in `update_resource_attributes_test.go` as listed in
  design D5, including that no `*app.Error` message contains the received name or value and that the
  repository is not called on invalid input; `go list -deps ./internal/authz/app` shows no `infra`,
  `net/http` or `database/sql` package; `make check` passes

## 2. HTTP endpoints

- [ ] 2.1 Move `writeJSON`, `writeError`, `writeDecodeError` and `methodNotAllowed` out of
  `ResourceHandler` into package-level functions taking the logger (design D2), with no change of
  behaviour; the existing tests in `resource_handler_test.go` pass unchanged; `make check` passes
- [ ] 2.2 Add `internal/authz/http/resource_attributes_handler.go` with `ResourceAttributesHandler`,
  `NewResourceAttributesHandler`, `Register`, the `GET` route, the attributes body and the `405`
  fallback with `attributesPathMethods` (design D2), and wire the attributes repository, both use
  cases and the handler in `cmd/gac` (design D4); verify with `httptest` unit tests for "Attributes
  fields", "Resource without attributes", decoded path values reaching the getter, a
  `KindNotFound` / `KindInvalidInput` error → `404` / `400` with its message, "Other method on an
  attributes path is rejected", `GET` and `HEAD` reaching the getter, the `…/attributes/extra` path
  reaching the catch-all, and "Database failure is reported as an internal error" for `GET`; `make
  check` passes
- [ ] 2.3 Add the `PATCH` route with the Merge Patch decoding of design D3; verify with unit tests
  for members reaching the updater in body order with raw values, `null` as `Remove`, duplicates
  kept, "Malformed patch body is rejected" (one subtest per body; updater not called), "Oversized
  patch body is rejected", "Patch body at the limit is accepted", the updater's errors mapped to
  `400` / `404` with their message and not logged, "Attribute requests without credentials
  succeed", and "Database failure is reported as an internal error" for `PATCH`; `make check`
  passes

## 3. Service tests and documentation

- [ ] 3.1 Add `service-tests/attributes_test.go` with the service tests listed in design D5,
  creating resources with `createResource`, and add the attributes `GET` and `PATCH` to the requests of the
  database-failure service test; `go vet -tags servicetest ./service-tests/...
  ./internal/authz/infra/...` passes
- [ ] 3.2 Add an "Attributes" part to the "Resource endpoints" section of `README.md`: both routes,
  the value kinds and their JSON form, name rules, limits (100 attributes, 4096 bytes per value, 100
  set elements, depth 4, 524288-byte patch body), Merge Patch with `null` to remove, atomicity, and
  the error bodies with their status codes; verify that the documented examples match the service
  tests' expectations

## 4. Final verification

- [ ] 4.1 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`; all
  pass. Check that every scenario added or modified in `specs/resource-api/spec.md` has a test named
  after it, and that `go.mod` gained no dependency

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-attributes-api` on the
  branch and commit the result, so CI lets the pull request merge.
