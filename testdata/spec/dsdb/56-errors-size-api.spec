# name: dsdb-errors-size-api
# description: Name-size limits (ErrSize) and Query/Exec statement-kind contract (ErrInvalid without state change).
# backend: dsdb
# covers: ERR-SIZE, ERR-INVALID, API-QUERY-VS-EXEC, SQL-IDENTIFIERS

=== name: setup
exec
CREATE TABLE t (id INTEGER, name TEXT)
affected: 0

=== name: setup-row
exec
INSERT INTO t VALUES (1, 'a')
affected: 1

=== name: empty-quoted-identifier-in-select
query
SELECT "" FROM t
error: ErrSize
state: idle

=== name: empty-quoted-identifier-in-create-column
exec
CREATE TABLE bad ("" INTEGER)
error: ErrSize
state: idle

=== name: identifier-too-long-table
exec
CREATE TABLE aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa (a INTEGER)
error: ErrSize
state: idle

=== name: identifier-too-long-column
exec
CREATE TABLE bad (bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb INTEGER)
error: ErrSize
state: idle

=== name: identifier-at-limit-128
exec
CREATE TABLE cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc (x INTEGER)
affected: 0
state: idle

=== name: query-insert-is-invalid-and-not-executed
query
INSERT INTO t VALUES (2, 'b')
error: ErrInvalid
state: idle

=== name: query-delete-is-invalid-and-not-executed
query
DELETE FROM t
error: ErrInvalid
state: idle

=== name: query-create-is-invalid-and-not-executed
query
CREATE TABLE nope (x INTEGER)
error: ErrInvalid
state: idle

=== name: query-begin-is-invalid
query
BEGIN
error: ErrInvalid
state: idle

=== name: query-commit-is-invalid
query
COMMIT
error: ErrInvalid
state: idle

=== name: query-rollback-is-invalid
query
ROLLBACK
error: ErrInvalid
state: idle

=== name: verify-insert-not-executed
query
SELECT id FROM t ORDER BY id
rows:
i:1

=== name: verify-delete-not-executed
query
SELECT COUNT(*) FROM t
rows:
i:1

=== name: verify-create-not-executed
exec
CREATE TABLE nope (x INTEGER)
affected: 0
state: idle

=== name: exec-select-runs-and-reports-zero-affected
exec
SELECT id FROM t ORDER BY id
affected: 0
state: idle

=== name: exec-explain-runs-and-reports-zero-affected
exec
EXPLAIN SELECT id FROM t
affected: 0
state: idle

=== name: cleanup
exec
DROP TABLE nope
affected: 0
state: idle
