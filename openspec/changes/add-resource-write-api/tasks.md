# Tasks

Requirements are in `specs/resource-api/spec.md`; types, routes, decoding and test placement in
`design.md` (D1–D8). Tests are black-box (`<package>_test`), named after the spec scenarios, with
the what-and-why comment and `// Setup`, `// SUT`, `// Assert` sections. Commit once per group,
when `make check` passes.

## 1. Use cases

- [x] 1.1 Add `KindAlreadyExists` to `internal/authz/app/errors.go`, accept it in `NewError`, and
  move the public message constants there with the new `resourceAlreadyExistsMessage` (design D1);
  verify with a unit test in `errors_test.go` that `NewError` accepts `KindAlreadyExists`;
  `make check` passes
- [x] 1.2 Add `internal/authz/app/add_resource.go` with `AddResourceCommand`, `AddResource`,
  `NewAddResource` and `Execute` (design D2); verify with unit tests in `add_resource_test.go`
  using a fake `domain.ResourceRepository`, as listed in design D8: nil repository rejected;
  "Forbidden character in a created part is rejected", "Missing or null part is rejected" and
  "Created part longer than 64 characters is rejected" (`KindInvalidInput`, `invalid resource
  URN`, repository not called, message without the received value); "Stored URN is a conflict"
  (`KindAlreadyExists`, `resource already exists`, message without the received value); another
  repository error is not an `*Error`, still `errors.Is` the cause and names the URN; success
  passes the URN to `Add` and returns a resource with it; `make check` passes
- [x] 1.3 Add `internal/authz/app/delete_resource.go` with `DeleteResourceCommand`,
  `DeleteResource`, `NewDeleteResource` and `Execute` (design D3); verify with unit tests in
  `delete_resource_test.go`: nil repository rejected; "Forbidden character in a deleted part is
  rejected" (`my_doc` and `my:doc`; `KindInvalidInput`, repository not called, message without the
  received value); "Deleting an unknown resource is not found" (`KindNotFound`, message without the
  received value); another repository error is not an `*Error`, still `errors.Is` the cause and
  names the URN; success passes the URN to `Delete`; `go list -deps ./internal/authz/app` shows no
  `infra`, `net/http` or `database/sql` package; `make check` passes

## 2. Create endpoint

- [x] 2.1 Change `NewResourceHandler` to take the `resourceAdder` and `resourceDeleter` interfaces
  (design D6) and wire `AddResource` and `DeleteResource` in `cmd/gac` (design D7); add the
  `POST /api/v1/resources` route with the body decoding of design D4, `KindAlreadyExists` → `409`
  in `writeError`, and `listPathMethods = "GET, HEAD, POST"` for the list path's `405` fallback
  (design D6; the resource path keeps `GET, HEAD` until task 3.1); verify with `httptest` unit
  tests: "Resource is created", "Missing or null part is rejected" (translation: missing and
  `null` fields reach the fake as `""`), "Malformed body is rejected" (one subtest per body, plus
  `null`; adder not called), "Oversized body is rejected", "Body at the limit is accepted", a
  `KindAlreadyExists` error → `409 {"error":"resource already exists"}` not logged, "Other method on
  the list path is rejected" (`PUT` and `DELETE`, `Allow: GET, HEAD, POST`), `GET` and `HEAD` on the
  list path still reach the lister, and "Database failure is reported as an internal error" for
  the adder; `make check` passes
- [x] 2.2 Add `send(t, method, path, body string)` (with `do` calling it with an empty body) and
  `createResource(t, gac, tenant, type, id)` to `service-tests/harness_test.go` (design D8); add
  service tests for "Created resource can be read back", "Stored URN is a conflict", "Parts
  differing only in case create distinct resources" and "Created part longer than 64 characters is
  rejected"; in `TestPostToAResourceEndpointIsRejected`, change the list-route case to "Other
  method on the list path is rejected" (`PUT`, `Allow: GET, HEAD, POST`); add `POST` to the paths
  of `TestDatabaseFailureIsReportedAsAnInternalError`; `make service-test` passes
- [x] 2.3 Document `POST /api/v1/resources` in the "Resource endpoints" section of `README.md`:
  request body, `201` with `Location`, and the `400`, `409` and `413` bodies; verify that the
  documented examples match the service tests' expectations

## 3. Delete endpoint

- [x] 3.1 Add the `DELETE /api/v1/resources/{tenant}/{type}/{id}` route (design D5) and
  `resourcePathMethods = "GET, HEAD, DELETE"` for the resource path's `405` fallback, removing
  `allowedMethods` (design D6); verify with `httptest` unit tests: "Resource is deleted"
  (translation: decoded path values reach the fake deleter; `204`, empty body), "Deleting an
  unknown resource is not found" (a `KindNotFound` error → `404 {"error":"resource not found"}`),
  "Forbidden character in a deleted part is rejected" (a `KindInvalidInput` error → `400`),
  "Other method on a resource path is rejected" (`PUT`, `PATCH`, `POST`; `Allow: GET, HEAD,
  DELETE`), `GET` and `HEAD` on the resource path still reach the getter, "Writes without
  credentials succeed" (`POST` then `DELETE` without `Authorization`) and "Database failure is
  reported as an internal error" for the deleter; `make check` passes
- [x] 3.2 Add service tests for "Resource is deleted", "Deleted resource can be created again" and
  "Deleting twice is not found the second time"; replace `TestPostToAResourceEndpointIsRejected`
  with tests named "Other method on the list path is rejected" and "Other method on a resource
  path is rejected" (`PUT` on the resource path, `Allow: GET, HEAD, DELETE`); add `DELETE` to the
  paths of `TestDatabaseFailureIsReportedAsAnInternalError`; `make service-test` passes
- [x] 3.3 Document `DELETE /api/v1/resources/{tenant}/{type}/{id}` in `README.md` (`204`, `404`,
  `400`) and replace the sentence on accepted methods with each path's methods and `Allow` value;
  verify that the documented examples match the service tests' expectations

## 4. Service-test setup through the API

- [ ] 4.1 Change the resource service tests that store resources with `insertResource` to create
  them with `createResource` (design D8), then remove `insertResource`, and `execSQL` if nothing
  uses it any more; `make service-test` and `make check` pass

## 5. Final verification

- [ ] 5.1 Run `make check`, `make service-test`, then `git fetch` and `make check-branch-name`;
  all pass. Check that every scenario added or modified in `specs/resource-api/spec.md` has a test
  named after it, that every `*app.Error` the new use cases return has a test checking its message
  does not contain the received value, and that `go.mod` gained no dependency

## Workflow follow-up

- Once the pull request is approved, run `openspec archive add-resource-write-api` on the branch
  and commit the result, so CI lets the pull request merge.
