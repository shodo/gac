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

- [x] 4.1 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`; all
  pass. Check that every scenario in `specs/resource-attributes/spec.md` has a test named after it,
  that `internal/authz/domain` imports only standard library packages, and that `go.mod` gained no
  dependency

## 5. Review follow-up

Groups 1–4 were implemented before the specs dropped every limit on attributes and added the
surrogate rule; this group brings the code and its tests in line with the revised specs and design.

- [x] 5.1 Values and parsing (design D2, D3): remove `maxSetElements`, `maxRecordDepth`,
  `maxValueBytes`, their checks and their tests ("Set of more than 100 elements is rejected",
  "Record nested too deep is rejected", the "Attribute value size" scenarios); in
  `ParseAttributeValue` reject an unpaired UTF-16 surrogate escape and reject at once a set
  element that starts with `[` or `{`; verify with unit tests for "Set of many elements is
  accepted", "Deeply nested record is accepted", "Unpaired surrogate escape is rejected", a parsed
  record with the field name `cost-center` failing with `ErrInvalidAttributeValue` and not
  `ErrInvalidAttributeName`, and 100000 nested `[` rejected; rewrite the test that `Elements()`
  returns a copy so that it compares with a value built independently and fails if the internal
  slice is returned; add the what-and-why comment above
  `TestAttributeValue_ScalarsWithinTheRulesAreAccepted`; `make check` passes
- [x] 5.2 Aggregate (design D4): remove `maxAttributesPerResource`, `ErrTooManyAttributes` and the
  count checks in `Apply` and `NewResourceAttributes`, with their tests ("Too many attributes are
  rejected and nothing changes", "Setting and removing in one set of changes counts the result",
  more than 100 values rejected, the "too many attributes" row of "Errors are not mixed"); verify
  with a unit test for "Changing many attributes at once"; `make check` passes
- [x] 5.3 Adapter (design D7): lock the resource with `FOR NO KEY UPDATE`; replace the
  per-attribute delete and upsert loops with `deleteAttributesSQL` and `upsertAttributesSQL`,
  skipping a statement whose arrays would be empty; `go vet -tags servicetest ./service-tests/...
  ./internal/authz/infra/...` passes; `make check` passes
- [x] 5.4 Adapter tests (design D8): in `resource_attributes_repository_db_test.go` add "Several
  attributes change at once" and "Removing an attribute" on a stored resource (overwrite, remove,
  and both in one call, read back with `Get`), "Changing many attributes at once" (1000 names), and
  a database failure after the delete statement (a temporary trigger rejects the upsert) leaving the
  original attributes unchanged; rewrite "Concurrent changes to different attributes both survive"
  with the `pg_locks` barrier of D8; remove "Concurrent changes cannot exceed the limit" and the
  over-limit stored row case (use a set of mixed kinds as the invalid stored value); in
  `resource_attributes_schema_db_test.go` make the four "Database refuses …" tests check SQLSTATE
  and constraint name with `errors.As` to `*pgconn.PgError`; `go vet -tags servicetest
  ./service-tests/... ./internal/authz/infra/...` passes; `make check` passes
- [x] 5.5 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`; all
  pass. Check that every scenario in `specs/resource-attributes/spec.md` has a test named after it,
  that no test refers to a removed scenario, that `internal/authz/domain` imports only standard
  library packages, and that `go.mod` gained no dependency

## 6. Record depth limit

Task 5.1 removed `maxRecordDepth` with the other limits; the specs now limit the depth of a record
to 32 levels, because `encoding/json` and PostgreSQL already stop at a depth of their own (design
D2). The rollback context of design D7 is already implemented; only its timeout changes (6.3).

- [x] 6.1 Values and parsing (design D2, D3): add `maxRecordDepth = 32` and the `depth` of a
  record to `AttributeValue`; make `NewRecordValue` reject a record deeper than 32 levels, and make
  `ParseAttributeValue` reject at once a `{` that would open level 33; verify with unit tests for
  "Deeply nested record is accepted" (32 levels) and "Record nested too deep is rejected" (33
  levels) built with `NewRecordValue`, and "JSON record nested too deep is rejected" (32 levels
  accepted; 33 and 100000 levels rejected with the depth error, not "malformed JSON"); `make check`
  passes
- [x] 6.2 Adapter tests (design D8): in `resource_attributes_repository_db_test.go` add a record
  nested 32 levels deep to the set-then-get round trip; `go vet -tags servicetest
  ./service-tests/... ./internal/authz/infra/...` passes; `make check` passes
- [ ] 6.3 Adapter (design D7): set `rollbackTimeout` to `1 * time.Second` in
  `internal/authz/infra/postgres/resource_attributes_repository.go`; `make check` passes
- [x] 6.4 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`; all
  pass. Check that every scenario in `specs/resource-attributes/spec.md` has a test named after it

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-attributes` on the branch
  and commit the result, so CI lets the pull request merge.
- Then update `add-resource-attributes-api` to the revised specs (PATCH body limit 1 MiB, no "too
  many attributes" error) and implement it, as it depends on this change.
