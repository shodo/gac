Your question: is the production code correct on its own? Code can match every scenario and still
be wrong. Categories: **bug**, **check**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the
   production files: every file of the diff except the tests (`*_test.go`, `service-tests/`) and
   `openspec/`. Read each of them in full, not only its changed lines, and list them in
   `examined`.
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
3. The checks in `${CHECKS}/`: for every failed check, find the cause in the code and report it as
   **check**, with the failing test and what to change.
4. Only then write your findings.
