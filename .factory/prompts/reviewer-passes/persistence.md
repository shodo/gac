Your question: does the code that talks to the database do it correctly, and at a reasonable cost?
Categories: **bug**, **design**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the
   persistence production files: `internal/<context>/infra/`, `internal/platform/postgres/` and
   `migrations/`, except the tests. Read each of them in full and list them in `examined`, and
   read the domain ports they implement.
2. Round trips: for each operation, count the statements it sends to the database and how the
   count grows with the input. A statement inside a loop over items (one `INSERT`, `UPDATE`,
   `DELETE` or `SELECT` for each item) is a finding when one statement can do the same: a
   multi-row `INSERT ... VALUES`, `unnest($1::text[], $2::jsonb[])`, `WHERE x = ANY($1)`,
   `INSERT ... ON CONFLICT` for many rows, or a `pgx.Batch`. It is worse inside a transaction or
   while a lock is held: the lock is held across every round trip.
3. Locks: for each `SELECT ... FOR UPDATE`, `FOR NO KEY UPDATE`, `FOR SHARE`, `LOCK TABLE` or
   advisory lock:
   - which rows it locks, and whether those are all the rows the decision depends on;
   - its mode: is it the weakest that still blocks every operation that could break the decision?
     Which other operations does it block (writes to the same row, writes elsewhere that lock the
     row implicitly), and should it? Read `${REFERENCE}/postgres-locks.md` for what each mode
     blocks and which statements take which lock; do not rely on memory. A lock too weak to give
     the guarantee is a **bug**; one stronger than needed is a finding with severity `blocking` when
     it blocks operations the specs expect to run side by side, `minor` otherwise;
   - how long it is held: what runs between taking it and the commit (round trips, work in Go).
4. Transactions: all the writes of one operation in one transaction; rolled back on every error
   path; rows closed; the context passed to every statement; no transaction left open on an early
   return.
5. SQL: parameters only, never text built from input; `NULL` handled; types and sizes that match
   the Go types; `ORDER BY` where the order matters; no unbounded result where a limit belongs.
6. Schema and migrations: the rules of the specs enforced by the database too where it can
   (`NOT NULL`, `CHECK`, `UNIQUE`, foreign keys with the right `ON DELETE`); an index for every
   new query's filter and every new foreign key; a migration that would lock a large table for
   long, or whose down step does not undo its up step.
7. Errors: database errors mapped to the domain's (a unique violation to "already exists", a
   foreign key violation to "not found"), checked by their SQLSTATE, never by their message; no
   SQL text reaching the caller.
8. Only then write your findings. Interleavings of two operations are the concurrency pass's;
   leave them to it.
