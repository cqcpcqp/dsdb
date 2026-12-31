# name: oracle-smoke
# description: Smoke fixture proving the oracle runner, typed parsing, markers and parameters work.
# backend: oracle
# covers: ORACLE-SMOKE

=== name: create-table
exec
CREATE TABLE t (id INTEGER, name TEXT, score REAL, payload BLOB)
affected: 0

=== name: insert-typed-values
exec
INSERT INTO t VALUES (1, 'alice', 1.5, X'00ff'), (2, NULL, -0.0, X'')
affected: 2

=== name: select-all-sorted
query
SELECT id, name, score, payload FROM t ORDER BY id
rows:
i:1 | t:"alice" | r:1.5 | b:00ff
i:2 | null | r:0 | b:

=== name: select-empty
query
SELECT id, name FROM t WHERE id > 100
rows:

=== name: select-parameter
query
SELECT id, name FROM t WHERE id = ?
args: i:1
rows:
i:1 | t:"alice"

=== name: update-affected
exec
UPDATE t SET score = score WHERE id = 1
affected: 1

=== name: delete-affected
exec
DELETE FROM t WHERE id = 2
affected: 1

=== name: count
query
SELECT COUNT(*) FROM t
rows:
i:1
