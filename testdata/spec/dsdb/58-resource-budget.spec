# name: dsdb-resource-budget
# description: Low MemoryBudget deterministically yields ErrResource for ORDER BY (sql.md §11); auto-commit keeps the session idle and an explicit transaction becomes aborted.
# backend: dsdb
# covers: ERR-RESOURCE, SQL-TX, SESSION-AUTOCOMMIT-ERROR

=== name: create-table
exec
CREATE TABLE t (id INTEGER, v TEXT)
affected: 0

=== name: insert-rows
exec
INSERT INTO t VALUES (1, 'a'), (2, 'b'), (3, 'c')
affected: 3

=== name: order-by-exceeds-budget
query
SELECT id, v FROM t ORDER BY id
budget: 1
error: ErrResource
state: idle

=== name: statement-error-leaves-data-unchanged
query
SELECT id FROM t ORDER BY id
rows:
i:1
i:2
i:3

=== name: begin-write-tx
exec
BEGIN
affected: 0
state: in-tx

=== name: resource-error-aborts-tx
query
SELECT id, v FROM t ORDER BY v
budget: 1
error: ErrResource
state: aborted

=== name: commit-in-aborted-tx
exec
COMMIT
error: ErrTxAborted
state: aborted

=== name: rollback-aborted-tx
exec
ROLLBACK
affected: 0
state: idle
