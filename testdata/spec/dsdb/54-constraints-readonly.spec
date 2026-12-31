# name: dsdb-constraints-readonly
# description: NOT NULL, UNIQUE, PRIMARY KEY constraint kinds; read-only transactions; constraint failures leave no partial writes.
# backend: dsdb
# covers: SQL-CONSTRAINT, SQL-READONLY, ERR-CONSTRAINT, ERR-READONLY, ERR-TXABORTED, SQL-TX

=== name: create-table
exec
CREATE TABLE t (id INTEGER PRIMARY KEY, email TEXT UNIQUE, name TEXT NOT NULL, note TEXT)
affected: 0

=== name: insert-ok
exec
INSERT INTO t VALUES (1, 'a@x', 'alice', 'n1')
affected: 1
state: idle

=== name: insert-ok-2
exec
INSERT INTO t VALUES (2, 'b@x', 'bob', NULL)
affected: 1
state: idle

=== name: primary-key-duplicate
exec
INSERT INTO t VALUES (1, 'c@x', 'carol', NULL)
error: ErrConstraint(ConstraintPrimaryKey)
state: idle

=== name: primary-key-null
exec
INSERT INTO t VALUES (NULL, 'd@x', 'dave', NULL)
error: ErrConstraint(ConstraintPrimaryKey)
state: idle

=== name: unique-duplicate
exec
INSERT INTO t VALUES (3, 'a@x', 'eve', NULL)
error: ErrConstraint(ConstraintUnique)
state: idle

=== name: not-null-violation
exec
INSERT INTO t VALUES (3, 'c@x', NULL, NULL)
error: ErrConstraint(ConstraintNotNull)
state: idle

=== name: multi-row-insert-partial-failure-atomic
exec
INSERT INTO t VALUES (3, 'c@x', 'carol', NULL), (4, 'a@x', 'dave', NULL)
error: ErrConstraint(ConstraintUnique)
state: idle

=== name: insert-partial-failure-left-no-rows
exec
INSERT INTO t VALUES (3, 'c@x', 'carol', NULL), (4, 'd@x', 'dave', NULL), (5, NULL, 'eve', NULL)
error: ErrConstraint(ConstraintNotNull)
state: idle

=== name: verify-no-partial-insert
query
SELECT id FROM t ORDER BY id
rows:
i:1
i:2

=== name: update-primary-key-duplicate
exec
UPDATE t SET id = 1 WHERE id = 2
error: ErrConstraint(ConstraintPrimaryKey)
state: idle

=== name: update-unique-duplicate
exec
UPDATE t SET email = 'a@x' WHERE id = 2
error: ErrConstraint(ConstraintUnique)
state: idle

=== name: update-not-null-violation
exec
UPDATE t SET name = NULL WHERE id = 2
error: ErrConstraint(ConstraintNotNull)
state: idle

=== name: update-partial-failure-atomic
exec
UPDATE t SET name = NULL WHERE id = 1
error: ErrConstraint(ConstraintNotNull)
state: idle

=== name: verify-no-partial-update
query
SELECT id, email, name FROM t ORDER BY id
rows:
i:1 | t:"a@x" | t:"alice"
i:2 | t:"b@x" | t:"bob"

=== name: unique-multiple-nulls
exec
INSERT INTO t VALUES (3, NULL, 'carol', NULL), (4, NULL, 'dave', NULL)
affected: 2
state: idle

=== name: verify-null-email-rows
query
SELECT id, email FROM t ORDER BY id
rows:
i:1 | t:"a@x"
i:2 | t:"b@x"
i:3 | null
i:4 | null

=== name: begin-read-only
exec
BEGIN READ ONLY
affected: 0
state: in-tx

=== name: read-in-readonly
query
SELECT id FROM t ORDER BY id
rows:
i:1
i:2
i:3
i:4

=== name: insert-in-readonly-fails
exec
INSERT INTO t VALUES (5, 'e@x', 'eve', NULL)
error: ErrReadOnly
state: aborted

=== name: commit-aborted-readonly
exec
COMMIT
error: ErrTxAborted
state: aborted

=== name: rollback-readonly
exec
ROLLBACK
affected: 0
state: idle

=== name: row-not-inserted
query
SELECT COUNT(*) FROM t
rows:
i:4

=== name: begin-write
exec
BEGIN
affected: 0
state: in-tx

=== name: begin-nested-is-invalid
exec
BEGIN
error: ErrInvalid
state: in-tx

=== name: insert-in-write-tx
exec
INSERT INTO t VALUES (5, 'e@x', 'eve', NULL)
affected: 1
state: in-tx

=== name: read-own-uncommitted
query
SELECT id FROM t WHERE id = 5
rows:
i:5

=== name: commit-write
exec
COMMIT
affected: 0
state: idle

=== name: row-visible-after-commit
query
SELECT id FROM t WHERE id = 5
rows:
i:5

=== name: dangling-transaction-exists
exec
BEGIN
affected: 0
state: in-tx

=== name: insert-then-rollback
exec
INSERT INTO t VALUES (6, 'f@x', 'frank', NULL)
affected: 1
state: in-tx

=== name: rollback-write
exec
ROLLBACK
affected: 0
state: idle

=== name: rolled-back-row-gone
query
SELECT id FROM t WHERE id = 6
rows:

=== name: commit-when-idle-invalid
exec
COMMIT
error: ErrInvalid
state: idle

=== name: rollback-when-idle-invalid
exec
ROLLBACK
error: ErrInvalid
state: idle

=== name: begin-then-constraint-failure-aborts
exec
BEGIN
affected: 0
state: in-tx

=== name: constraint-failure-in-tx
exec
INSERT INTO t VALUES (1, 'z@x', 'zed', NULL)
error: ErrConstraint(ConstraintPrimaryKey)
state: aborted

=== name: select-in-aborted-tx
query
SELECT COUNT(*) FROM t
error: ErrTxAborted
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

=== name: tx-rollback-discards-earlier-work
exec
BEGIN
affected: 0
state: in-tx

=== name: insert-before-error
exec
INSERT INTO t VALUES (7, 'g@x', 'grace', NULL)
affected: 1
state: in-tx

=== name: error-after-insert-aborts
exec
INSERT INTO t VALUES (7, 'h@x', 'heidi', NULL)
error: ErrConstraint(ConstraintPrimaryKey)
state: aborted

=== name: rollback-after-abort
exec
ROLLBACK
affected: 0
state: idle

=== name: earlier-insert-also-rolled-back
query
SELECT id FROM t WHERE id = 7
rows:
