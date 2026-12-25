Your question: does the HTTP API answer every request as the specs say, the bad ones included?
Categories: **bug**, **design**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the API's
   production files: `internal/<context>/http/` and `cmd/`, except the tests. Read each of them in
   full and list them in `examined`, and read the use cases they call.
2. For each route of the specs: is it registered, with the method and path the specs give? Follow
   one request of each scenario through the handler: the status code, the body and the headers
   the specs promise.
3. Bad requests: a wrong or missing content type, a body that is not JSON, unknown or missing
   fields, wrong types, an empty body, a body over the size limit (`http.MaxBytesReader`), path
   parameters that are invalid or out of range. Each must get the status the specs name, before
   any effect.
4. Errors: every error of the use cases mapped to its status code; none falls through to 500 when
   the specs name another; no internal detail (SQL, stack, file paths) in a response.
5. The handler stops after writing an error; the response is written once; the request's context
   is passed on.
6. `cmd/`: server timeouts, shutdown, configuration read and checked at start.
7. Only then write your findings.
