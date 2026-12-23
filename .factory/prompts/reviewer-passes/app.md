Your question: do the use cases do the right things in the right order, and tell the caller the
truth when something fails? Categories: **bug**, **design**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the use
   cases' production files: `internal/<context>/app/`, except the tests. Read each of them in full
   and list them in `examined`, and read the domain types and ports they call.
2. For each use case, follow it against the scenarios of the specs: is every rule of the specs
   applied, in the domain or here, and none twice in different ways?
3. Order of effects: validation and checks before any write; what if the second step fails after
   the first succeeded: is anything left half done, and does the caller know?
4. Errors: every error of a port handled, mapped to the error the specs name (not found, conflict,
   invalid), wrapped so that `errors.Is` matches, never swallowed or replaced by a generic one.
5. Transactions: who owns the boundary? Do reads that a decision depends on happen inside the same
   transaction or lock as the write?
6. The context passed to every call; no work that outlives the request.
7. Only then write your findings. Races are the concurrency pass's, SQL the persistence pass's.
