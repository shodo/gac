# PostgreSQL row locks: reference

A summary of the PostgreSQL documentation, chapter "Concurrency Control", section "Explicit
Locking" (row-level locks) and section "Transaction Isolation". Read it to judge a lock in the
code; it says what each lock does, not which one the code should take.

## The four row-level lock modes

A row lock is taken by `SELECT ... FOR <mode>`, or implicitly by a write. It is held until the end
of the transaction (commit or rollback), never released earlier. A plain `SELECT` takes no row
lock and is never blocked by one.

| Mode | Taken explicitly by | Taken implicitly by |
|---|---|---|
| `FOR UPDATE` | `SELECT ... FOR UPDATE` | `DELETE` of the row; `UPDATE` that changes a key column |
| `FOR NO KEY UPDATE` | `SELECT ... FOR NO KEY UPDATE` | `UPDATE` that changes no key column |
| `FOR SHARE` | `SELECT ... FOR SHARE` | (none) |
| `FOR KEY SHARE` | `SELECT ... FOR KEY SHARE` | the foreign key check of an `INSERT` into a referencing table, or of an `UPDATE` there that changes the referencing column: it locks the referenced row |

A key column is one that has a unique index usable by a foreign key (not a partial or expression
index).

## Which modes conflict

A request waits while another transaction holds a conflicting lock on the same row. X = conflict.

| Requested \ held | `FOR KEY SHARE` | `FOR SHARE` | `FOR NO KEY UPDATE` | `FOR UPDATE` |
|---|---|---|---|---|
| `FOR KEY SHARE` | | | | X |
| `FOR SHARE` | | | X | X |
| `FOR NO KEY UPDATE` | | X | X | X |
| `FOR UPDATE` | X | X | X | X |

So, for example: two `FOR NO KEY UPDATE` on the same row serialize; `FOR SHARE` lets other
`FOR SHARE` through but blocks writers; a row locked `FOR UPDATE` also blocks the foreign key
checks of writes in referencing tables, while `FOR NO KEY UPDATE` does not.

## Behaviour that matters when judging a lock

- At READ COMMITTED (the default), a `SELECT ... FOR <mode>` that waited for another transaction
  re-reads the row as that transaction left it and checks its `WHERE` again: a row that was deleted
  or no longer matches is not returned.
- A lock covers only the rows the statement returned. A row that did not exist when it ran (an
  insert by another transaction afterwards) is not locked: a decision that depends on "no other row
  like this exists" needs another mechanism (a unique constraint, a lock on a parent row, an
  advisory lock, or SERIALIZABLE).
- `NOWAIT` makes a request fail at once instead of waiting; `SKIP LOCKED` skips locked rows.
- Advisory locks (`pg_advisory_xact_lock(key)`) lock an application-chosen number, not a row; the
  transaction-level ones are released at commit or rollback.
- Every statement run while a lock is held makes others wait longer: round trips, work in the
  application and calls to other services between taking the lock and the commit all count.
