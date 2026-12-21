# Tasks

Requirements are in `specs/resources/spec.md`; types, signatures and error format in `design.md`
(D1–D5). Tests are black-box (`domain_test`) and named after the spec scenarios.

## 1. Resource URN value object

- [x] 1.1 Create `internal/authz/domain` (package doc comment) with `ResourceURN`,
  `NewResourceURN`, the accessors `Tenant()`, `Type()`, `ID()` and `ErrInvalidResourceURN`, with
  the part rules and error format of design D3; verify with unit tests for "Valid parts are
  accepted", "Parts of maximum length are accepted", "Unknown tenant and type are accepted",
  "Empty part is rejected", "Part longer than 64 characters is rejected", "Part with a forbidden
  character is rejected" and "First invalid part is named" (each error matches
  `ErrInvalidResourceURN` with `errors.Is` and names the part); `go test ./internal/authz/...`
  passes
- [x] 1.2 Verify value equality (design D2): unit tests for "Same parts are equal", "Different
  part is not equal" and "Case matters", comparing with `==`; `go test ./internal/authz/...` passes
- [x] 1.3 Implement `ResourceURN.String()` returning `urn:gac:<tenant>:<type>:<id>`; verify with a
  unit test for "Canonical text form"; `go test ./internal/authz/...` passes
- [x] 1.4 Implement `ParseResourceURN` as in design D4; verify with unit tests for "Valid text is
  parsed", "Round trip", "Wrong prefix is rejected", "Missing part is rejected", "Empty part is
  rejected when parsing", "Extra segment is rejected" and "Invalid part is rejected when parsing"
  (errors match `ErrInvalidResourceURN` and name the element); `make check` passes

## 2. Resource entity

- [x] 2.1 Implement `Resource`, `NewResource(urn)` and `URN()` as in design D5, rejecting the zero
  `ResourceURN` with an error wrapping `ErrInvalidResourceURN`; verify with unit tests for
  "Resource is created from a URN" and "Resource without a URN is rejected"; `make check` passes

## 3. Final verification

- [x] 3.1 Run `make check`, `make service-test` (unchanged suite, must still pass),
  `git fetch && make check-branch-name` and `openspec validate add-resource-model --strict`; all
  pass. Check that every scenario in `specs/resources/spec.md` has a test named after it, and that
  `internal/authz/domain` imports only standard library packages (`go list -deps`)
