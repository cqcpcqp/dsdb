# name: dsdb-index-explain
# description: Single-column and UNIQUE index DDL, UNIQUE index constraint semantics, DROP TABLE/DROP INDEX interactions, and EXPLAIN shape.
# backend: dsdb
# covers: SQL-INDEX, SQL-EXPLAIN, SQL-NAMESPACE

=== name: create-table
exec
CREATE TABLE t (id INTEGER PRIMARY KEY, email TEXT, score INTEGER)
affected: 0

=== name: insert-rows
exec
INSERT INTO t VALUES (1, 'a@x', 10), (2, NULL, 20)
affected: 2

=== name: create-index
exec
CREATE INDEX idx_score ON t (score)
affected: 0
state: idle

=== name: create-unique-index-multiple-nulls
exec
CREATE UNIQUE INDEX idx_email ON t (email)
affected: 0
state: idle

=== name: unique-index-rejects-duplicate
exec
INSERT INTO t VALUES (3, 'a@x', 30)
error: ErrConstraint(ConstraintUnique)
state: idle

=== name: unique-index-allows-multiple-nulls
exec
INSERT INTO t VALUES (3, NULL, 30), (4, NULL, 40)
affected: 2
state: idle

=== name: create-index-name-already-exists
exec
CREATE INDEX idx_score ON t (score)
error: ErrExists
state: idle

=== name: create-index-table-name-conflict
exec
CREATE INDEX t ON t (score)
error: ErrExists
state: idle

=== name: explain-select-shape
query
EXPLAIN SELECT id FROM t WHERE score = 10
columns: plan:TEXT
rows: any

=== name: explain-does-not-execute
query
SELECT COUNT(*) FROM t
rows:
i:4

=== name: explain-non-query-unsupported
query
EXPLAIN INSERT INTO t VALUES (9, 'z@x', 90)
error: ErrUnsupported
state: idle

=== name: drop-index
exec
DROP INDEX idx_score
affected: 0
state: idle

=== name: drop-index-missing
exec
DROP INDEX idx_score
error: ErrBind
state: idle

=== name: drop-table-drops-its-indexes
exec
DROP TABLE t
affected: 0
state: idle

=== name: table-index-gone-too
exec
DROP INDEX idx_email
error: ErrBind
state: idle
