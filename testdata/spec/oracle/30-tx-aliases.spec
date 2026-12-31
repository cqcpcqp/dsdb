# name: oracle-tx-aliases
# description: Explicit BEGIN/COMMIT/ROLLBACK and DDL rollback, plus aliases, SELECT *, parameters, multi-row VALUES.
# backend: oracle
# covers: SQL-TX, SQL-ALIAS, SQL-STAR, SQL-PARAM, SQL-SELECT, SQL-DML

=== name: create
exec
CREATE TABLE t (id INTEGER, v TEXT)
affected: 0

=== name: begin
exec
BEGIN
affected: 0

=== name: insert-in-tx
exec
INSERT INTO t VALUES (1, 'a')
affected: 1

=== name: read-own-write-in-tx
query
SELECT id, v FROM t ORDER BY id
rows:
i:1 | t:"a"

=== name: second-insert-in-tx
exec
INSERT INTO t VALUES (2, 'b')
affected: 1

=== name: commit
exec
COMMIT
affected: 0

=== name: read-after-commit
query
SELECT id, v FROM t ORDER BY id
rows:
i:1 | t:"a"
i:2 | t:"b"

=== name: begin-for-rollback
exec
BEGIN
affected: 0

=== name: insert-then-rollback-1
exec
INSERT INTO t VALUES (3, 'c')
affected: 1

=== name: update-then-rollback
exec
UPDATE t SET v = 'changed' WHERE id = 1
affected: 1

=== name: rollback
exec
ROLLBACK
affected: 0

=== name: data-unchanged-after-rollback
query
SELECT id, v FROM t ORDER BY id
rows:
i:1 | t:"a"
i:2 | t:"b"

=== name: create-table-for-drop-rollback
exec
CREATE TABLE kept (x INTEGER)
affected: 0

=== name: insert-into-kept
exec
INSERT INTO kept VALUES (1)
affected: 1

=== name: begin-ddl-then-rollback
exec
BEGIN
affected: 0

=== name: drop-table-in-tx
exec
DROP TABLE kept
affected: 0

=== name: rollback-ddl
exec
ROLLBACK
affected: 0

=== name: kept-table-survives-rollback
query
SELECT x FROM kept ORDER BY x
rows:
i:1

=== name: create-table-in-tx
exec
BEGIN
affected: 0

=== name: create-temp-in-tx
exec
CREATE TABLE dropped (x INTEGER)
affected: 0

=== name: insert-into-new-table
exec
INSERT INTO dropped VALUES (1)
affected: 1

=== name: rollback-created-table
exec
ROLLBACK
affected: 0

=== name: create-dropped-again
exec
CREATE TABLE dropped (x INTEGER)
affected: 0

=== name: dropped-empty-after-rollback
query
SELECT COUNT(*) FROM dropped
rows:
i:0

=== name: table-aliases
query
SELECT a.id AS aid, b.v AS bv FROM t AS a INNER JOIN t AS b ON a.id = b.id ORDER BY a.id
rows:
i:1 | t:"a"
i:2 | t:"b"

=== name: inner-join-empty
query
SELECT t.id, t.v FROM t INNER JOIN dropped ON t.id = dropped.x ORDER BY t.id
rows:

=== name: self-join-two-rows
query
SELECT a.id AS left_id, b.id AS right_id FROM t AS a INNER JOIN t AS b ON a.id < b.id ORDER BY a.id, b.id
rows:
i:1 | i:2

=== name: select-star
query
SELECT * FROM t ORDER BY id
rows:
i:1 | t:"a"
i:2 | t:"b"

=== name: select-qualified-star-with-alias
query
SELECT x.id AS a, x.v AS b FROM t AS x ORDER BY x.id
rows:
i:1 | t:"a"
i:2 | t:"b"

=== name: select-parameter-in-limit
query
SELECT id FROM t ORDER BY id LIMIT ?
args: i:1
rows:
i:1

=== name: insert-parameterized
exec
INSERT INTO t VALUES (?, ?)
args: i:10 | t:"z"
affected: 1

=== name: parameterized-select-result
query
SELECT id, v FROM t WHERE id = ? ORDER BY id
args: i:10
rows:
i:10 | t:"z"

=== name: update-parameterized
exec
UPDATE t SET v = ? WHERE id = ?
args: t:"w" | i:10
affected: 1

=== name: delete-parameterized
exec
DELETE FROM t WHERE id = ?
args: i:10
affected: 1

=== name: delete-all
exec
DELETE FROM t
affected: 2

=== name: empty-table-count
query
SELECT COUNT(*) FROM t
rows:
i:0
