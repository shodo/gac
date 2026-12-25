# Tasks

Requirements are in `specs/resource-api/spec.md`; types, routes, decoding and test placement in
`design.md` (D1–D5); the domain types come from `add-resource-attributes` (design, Context) and
this change writes no domain, persistence or migration code. Tests are black-box
(`<package>_test`), named after the spec scenarios, with the what-and-why comment and `// Setup`,
`// SUT`, `// Assert` sections. Commit once per group, when `make check` passes.

## 1. Use cases

- [x] 1.1 Add the messages `invalid attribute name` and `invalid attribute value` to
  `internal/authz/app/errors.go`, and `internal/authz/app/get_resource_attributes.go`
  with `GetResourceAttributesQuery`, `GetResourceAttributes`, `NewGetResourceAttributes` and
  `Execute` (design D1); verify with unit tests in `get_resource_attributes_test.go` using a fake
  `domain.ResourceAttributesRepository`, as listed in design D5; `make check` passes
- [x] 1.2 Add `internal/authz/app/update_resource_attributes.go` with `AttributeChangeInput`,
  `UpdateResourceAttributesCommand`, `UpdateResourceAttributes`, `NewUpdateResourceAttributes` and
  `Execute` (design D1); verify with unit tests in `update_resource_attributes_test.go` as listed in
  design D5, including that no `*app.Error` message contains the received name or value and that the
  repository is not called on invalid input; `go list -deps ./internal/authz/app` shows no `infra`,
  `net/http` or `database/sql` package; `make check` passes

## 2. HTTP endpoints

- [x] 2.1 Move `writeJSON`, `writeError`, `writeDecodeError` and `methodNotAllowed` out of
  `ResourceHandler` into package-level functions taking the logger (design D2), with no change of
  behaviour; the existing tests in `resource_handler_test.go` pass unchanged; `make check` passes
- [x] 2.2 Add `internal/authz/http/resource_attributes_handler.go` with `ResourceAttributesHandler`,
  `NewResourceAttributesHandler`, `Register`, the `GET` route, the attributes body and the `405`
  fallback with `attributesPathMethods` (design D2), and wire the attributes repository, both use
  cases and the handler in `cmd/gac` (design D4); verify with `httptest` unit tests for "Attributes
  fields", "Resource without attributes", decoded path values reaching the getter, a
  `KindNotFound` / `KindInvalidInput` error → `404` / `400` with its message, "Other method on an
  attributes path is rejected", `GET` and `HEAD` reaching the getter, the `…/attributes/extra` path
  reaching the catch-all, and "Database failure is reported as an internal error" for `GET`; `make
  check` passes
- [x] 2.3 Add the `PATCH` route with the Merge Patch decoding of design D3; verify with unit tests
  for members reaching the updater in body order with raw values, `null` as `Remove`, duplicates
  kept, "Malformed patch body is rejected" (one subtest per body; updater not called), "Body nested
  too deep is rejected" (updater not called), "Deeply nested record value is an invalid value"
  (design D3, Nesting), "Oversized patch body is rejected", "Patch body at the limit is accepted", the updater's errors mapped to
  `400` / `404` with their message and not logged, "Attribute requests without credentials
  succeed", and "Database failure is reported as an internal error" for `PATCH`; `make check`
  passes

## 3. Service tests and documentation

- [x] 3.1 Add `service-tests/attributes_test.go` with the service tests listed in design D5,
  creating resources with `createResource`, and add the attributes `GET` and `PATCH` to the requests of the
  database-failure service test; `go vet -tags servicetest ./service-tests/...
  ./internal/authz/infra/...` passes
- [x] 3.2 Add an "Attributes" part to the "Resource endpoints" section of `README.md`: both routes,
  the value kinds and their JSON form, name rules, records nested at most 32 levels, no limit on attributes but a 1 MiB patch body,
  Merge Patch with `null` to remove, atomicity, and
  the error bodies with their status codes; verify that the documented examples match the service
  tests' expectations

## 4. Final verification

- [x] 4.1 Run `make check`, `go vet -tags servicetest ./service-tests/... ./internal/.../infra/...`,
  then `git fetch` and `make check-branch-name`; all pass. Check that every scenario added or modified in `specs/resource-api/spec.md` has a test named
  after it, and that `go.mod` gained no dependency

## 5. Nesting limit (review finding 3)

- [x] 5.1 In `internal/authz/http/resource_attributes_handler_test.go`, replace the tests that pin
  9999 and 10000 levels with one for a 100-level record reaching the updater as raw text (design
  D3, D5); `make check` passes
- [x] 5.2 Add the service tests "Records are accepted up to the maximum nesting of 32 levels" and
  "Body nested too deep is rejected" to `service-tests/attributes_test.go` (design D5); `go vet
  -tags servicetest ./service-tests/...` passes
- [x] 5.3 Remove the 10000-level limit from `README.md` and describe both answers for a record
  nested more than 32 levels deep; `make check` passes

## 6. Whole-value replacement (review finding 1)

- [ ] 6.1 Add the service test "Record value is replaced as a whole" to
  `service-tests/attributes_test.go` (design D5); `go vet -tags servicetest ./service-tests/...`
  passes
- [ ] 6.2 In `internal/authz/http`, rename `decodeMergePatch` and reword `errMalformedPatchBody` and
  the test comments so that they no longer call the body a merge patch (design D3), with no change
  of behaviour; `make check` passes
- [ ] 6.3 In `README.md`, describe the body as a JSON object of attribute changes whose values are
  replaced as a whole, records included, say that it is not JSON Merge Patch (RFC 7396), and stop
  presenting `application/merge-patch+json` as supported; `make check` passes

## 7. Patch body limit (review finding 2)

- [ ] 7.1 Set `maxPatchBodyBytes` to 65536 in
  `internal/authz/http/resource_attributes_handler.go` (design D3) and update the tests "Oversized
  patch body is rejected" and "Patch body at the limit is accepted"; `make check` passes
- [ ] 7.2 In `README.md`, replace the 1048576-byte (1 MiB) limit with 65536 bytes (64 KiB) and say
  that each service patches only the attributes it owns; `make check` passes

## 8. Verification after the review

- [ ] 8.1 Run the checks of task 4.1 again; all pass, and every scenario added or modified in
  `specs/resource-api/spec.md` has a test named after it

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-attributes-api` on the
  branch and commit the result, so CI lets the pull request merge.
