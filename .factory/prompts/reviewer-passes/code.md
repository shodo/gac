Your question: is the production code outside the layers correct on its own? Code can match every
scenario and still be wrong. Categories: **bug**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the
   production files that no layer pass reads: every file of the diff except the tests (`*_test.go`,
   `service-tests/`), `openspec/`, Markdown, and the layers (`internal/<context>/domain/`, `app/`,
   `infra/`, `http/`, `internal/platform/postgres/`, `migrations/`, `cmd/`). For example
   configuration, shared packages, scripts, the Dockerfile, the Makefile. Read each of them in
   full, not only its changed lines, and list them in `examined`.
2. For each function the change adds or touches, try to break it: think of the inputs and
   situations no scenario mentions, and follow what the code does with them:
   - empty, missing, `null`, zero, negative, maximum and just-over-maximum values; Unicode, case
     and whitespace; duplicates;
   - a failure halfway: an error from the database or from a later step, a context cancelled or
     timed out; what is left written, what the caller is told;
   - errors: ignored, swallowed, wrapped so that `errors.Is` no longer matches, mapped to the
     wrong status code, or leaking internal details to the caller;
   - resources not closed (rows, transactions, bodies), unbounded input or memory, a query or a
     round trip to the database for each item of a list;
   - SQL built from strings, input used without validation.
   Races and locks are the concurrency pass's: leave them to it.
3. Only then write your findings.
