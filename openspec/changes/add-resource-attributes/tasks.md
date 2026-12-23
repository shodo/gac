# Tasks

Requirements are in `specs/resource-attributes/spec.md`; types, schema, queries and test placement
in `design.md` (D1–D8). Tests are black-box (`<package>_test`), named after the spec scenarios, with
the what-and-why comment and `// Setup`, `// SUT`, `// Assert` sections. Commit once per group, when
`make check` passes.

## 1. Attribute names and values

- [x] 1.1 Add `internal/authz/domain/attribute_name.go` with `AttributeName`, `NewAttributeName`,
  `String()` and `ErrInvalidAttributeName` (design D1); verify with unit tests for "Valid names are
  accepted", "Invalid names are rejected" (one subtest per case) and "Names differing only in case
  are distinct"; `make check` passes
- [x] 1.2 Add `internal/authz/domain/attribute_value.go` with `AttributeKind`, `AttributeValue`, its
  constructors, accessors, `Equal`, `ErrInvalidAttributeValue`, and the canonical `MarshalJSON` used
  by the size check (design D2, D3); verify with unit tests for every scenario of "Scalar attribute
  values", "Set attribute values", "Record attribute values" and "Attribute value size", for
  "Canonical form" built from constructors, and that `Elements()` and `Fields()` return copies;
  `make check` passes
- [x] 1.3 Add `ParseAttributeValue` in `internal/authz/domain/attribute_json.go` (design D3); verify
  with unit tests for "Kinds are inferred from the JSON", "A quoted number stays a string", "Null and
  non-integer numbers are rejected", "Duplicate field name is rejected", "Malformed JSON is
  rejected", "Canonical form", "Round trip" (one subtest per kind), invalid UTF-8 given as raw bytes
  rejected, and a long given as `9007199254740992` rejected; `go list -deps ./internal/authz/domain`
  shows only standard library packages; `make check` passes

## 2. Attributes of a resource

- [x] 2.1 Add `internal/authz/domain/resource_attributes.go` with `ResourceAttributes`,
  `NewResourceAttributes`, `URN`, `Names`, `Value`, `Apply`, `AttributeChange`, `SetAttribute`,
  `RemoveAttribute`, `AttributeChanges`, `NewAttributeChanges` and `ErrTooManyAttributes` (design
  D4); verify with unit tests for "Several attributes change at once", "Removing an attribute", "Too
  many attributes are rejected and nothing changes", "Setting and removing in one set of changes
  counts the result", "Name changed twice is rejected" (set and remove; set twice), removing an absent
  name accepted, a zero URN, a zero value and more than 100 values rejected by
  `NewResourceAttributes`, a zero value rejected by `Apply`, `Names()` sorted, and the domain rows of
  "Errors are not mixed" (each error matches its own sentinel and none of the other four); `make
  check` passes
- [x] 2.2 Add the `ResourceAttributesRepository` port in
  `internal/authz/domain/resource_attributes_repository.go` (design D5); `make check` passes

## 3. Persistence

- [x] 3.1 Add `migrations/00003_create_resource_attributes.sql` (design D6); add adapter tests in
  `internal/authz/infra/postgres/resource_attributes_schema_db_test.go` for "Database refuses an
  invalid name", "Database refuses a kind that does not match the value", "Database refuses a
  duplicate name" and "Database refuses an attribute without a resource", writing rows with SQL;
  `go vet -tags servicetest ./service-tests/... ./internal/authz/infra/...` passes; `make check`
  passes
- [x] 3.2 Add `internal/authz/infra/postgres/resource_attributes_repository.go` with
  `NewResourceAttributesRepository`, `Get` and `Update` and the queries of design D7, with the
  compile-time check against the port; verify with unit tests (unused pool, no tag) that `Get` and
  `Update` with a zero URN fail wrapping `ErrInvalidResourceURN`; `make check` passes
- [x] 3.3 Add adapter tests in `resource_attributes_repository_db_test.go` for "New resource has no
  attributes", "Attributes of an unknown resource are not found", "Changing the attributes of an
  unknown resource is not found", a set-then-get round trip of every kind, an error returned by
  `change` writing nothing and reaching the caller unchanged (`errors.Is`), "Concurrent changes to
  different attributes both survive", "Concurrent changes cannot exceed the limit" (design D8:
  a barrier inside `change`), "Re-added resource has no attributes", a stored row whose kind does
  not match its value or whose value breaks a domain limit read as "other failure", and "Database
  failure is not reported as a domain error" (closed pool); `go vet -tags servicetest
  ./service-tests/... ./internal/authz/infra/...` passes; `make check` passes

## 4. Final verification

- [ ] 4.1 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`; all
  pass. Check that every scenario in `specs/resource-attributes/spec.md` has a test named after it,
  that `internal/authz/domain` imports only standard library packages, and that `go.mod` gained no
  dependency

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-attributes` on the branch
  and commit the result, so CI lets the pull request merge.
- Then implement `add-resource-attributes-api`, which depends on this change.
