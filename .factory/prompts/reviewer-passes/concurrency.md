Your question: can two operations at the same time, or one that fails halfway, leave the stored
data wrong or give a caller a wrong answer? Categories: **bug**, **design**, **test-useless**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`, and find every operation of
   the change that writes data: the repositories, their SQL, the use cases that call them.
2. List the invariants the specs and the design promise about the stored data: limits,
   uniqueness, references between rows, all-or-nothing updates, values that must agree.
3. For each invariant, name what enforces it: a database constraint, a transaction, a lock, a
   check in the code. A check in the code alone does not hold under concurrency.
4. Interleave two of these operations on the same data, and one of them with a delete, step by
   step, at the isolation level the code uses (PostgreSQL's default is READ COMMITTED). Can the
   invariant break, can an update be lost, can the caller get a wrong answer or a wrong status
   code?
   For what each lock blocks and which statements take which lock, read
   `${REFERENCE}/postgres-locks.md`.
5. Make each operation fail halfway (an error from the database, a cancelled context): what is
   left stored?
6. For each lock and transaction: does it cover every read the decision depends on and every
   write? Does it also block operations it does not need to?
7. The tests that should prove these guarantees: would they fail if the lock, the transaction or
   the constraint were removed? A concurrency test whose operations may run one after the other
   proves nothing.
8. Only then write your findings: what breaks as **bug**, an invariant the specs or the design
   leave unprotected as **design**, a test of these guarantees that cannot fail as
   **test-useless**.
