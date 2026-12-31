# name: dsdb-metadata-rowsaffected
# description: Result column names/types (exprN, aliases, star expansion) and the RowsAffected contract.
# backend: dsdb
# covers: SQL-COLUMN-NAMES, SQL-STATIC-TYPE, SQL-ROWCOUNT, SQL-ALIAS, SQL-SELECT

=== name: create-table
exec
CREATE TABLE t (id INTEGER, name TEXT, score REAL, raw BLOB)
affected: 0

=== name: insert-rows
exec
INSERT INTO t VALUES (1, 'a', 1.5, X'00'), (2, NULL, 2.0, NULL)
affected: 2

=== name: star-columns
query
SELECT * FROM t ORDER BY id
columns: id:INTEGER | name:TEXT | score:REAL | raw:BLOB
rows:
i:1 | t:"a" | r:1.5 | b:00
i:2 | null | r:2 | null

=== name: bare-columns-use-declared-names
query
SELECT ID, NAME FROM t ORDER BY id
columns: id:INTEGER | name:TEXT
rows:
i:1 | t:"a"
i:2 | null

=== name: alias-preserved-verbatim
query
SELECT id AS "MyID", name AS N FROM t ORDER BY id
columns: MyID:INTEGER | N:TEXT
rows:
i:1 | t:"a"
i:2 | null

=== name: expression-column-named-exprN
query
SELECT id, id + 1, name FROM t ORDER BY id
columns: id:INTEGER | expr2:INTEGER | name:TEXT
rows:
i:1 | i:2 | t:"a"
i:2 | i:3 | null

=== name: star-then-expression-uses-final-position
query
SELECT *, id + 1 FROM t ORDER BY id
columns: id:INTEGER | name:TEXT | score:REAL | raw:BLOB | expr5:INTEGER
rows:
i:1 | t:"a" | r:1.5 | b:00 | i:2
i:2 | null | r:2 | null | i:3

=== name: expression-before-star-uses-final-position
query
SELECT id + 1, * FROM t ORDER BY id
columns: expr1:INTEGER | id:INTEGER | name:TEXT | score:REAL | raw:BLOB
rows:
i:2 | i:1 | t:"a" | r:1.5 | b:00
i:3 | i:2 | null | r:2 | null

=== name: comparison-static-type-integer
query
SELECT id = 1, name IS NULL FROM t ORDER BY id
columns: expr1:INTEGER | expr2:INTEGER
rows:
i:1 | i:0
i:0 | i:1

=== name: null-literal-static-type-null
query
SELECT NULL, id FROM t ORDER BY id
columns: expr1:NULL | id:INTEGER
rows:
null | i:1
null | i:2

=== name: zero-rows-still-have-metadata
query
SELECT id, id + 1 FROM t WHERE id > 100
columns: id:INTEGER | expr2:INTEGER
rows:

=== name: aggregate-types
query
SELECT COUNT(*), SUM(id), AVG(id), MIN(name), MAX(score) FROM t
columns: expr1:INTEGER | expr2:INTEGER | expr3:REAL | expr4:TEXT | expr5:REAL
rows:
i:2 | i:3 | r:1.5 | t:"a" | r:2

=== name: sum-of-real-is-real
query
SELECT SUM(score) FROM t
columns: expr1:REAL
rows:
r:3.5

=== name: sum-of-null-literal-is-integer
query
SELECT SUM(NULL) FROM t
columns: expr1:INTEGER
rows:
null

=== name: avg-of-null-literal-is-real
query
SELECT AVG(NULL) FROM t
columns: expr1:REAL
rows:
null

=== name: min-blob-type-is-blob
query
SELECT MIN(raw) FROM t
columns: expr1:BLOB
rows:
b:00

=== name: duplicate-result-names-allowed
query
SELECT id, id FROM t ORDER BY id
columns: id:INTEGER | id:INTEGER
rows:
i:1 | i:1
i:2 | i:2

=== name: qualified-column-uses-declared-name
query
SELECT t.id FROM t ORDER BY t.id
columns: id:INTEGER
rows:
i:1
i:2

=== name: update-all-counts-matched-rows-even-unchanged
exec
UPDATE t SET name = name
affected: 2
state: idle

=== name: update-none-matched
exec
UPDATE t SET name = 'z' WHERE id = 99
affected: 0
state: idle

=== name: delete-none-matched
exec
DELETE FROM t WHERE id = 99
affected: 0
state: idle

=== name: multi-row-insert-count
exec
INSERT INTO t VALUES (3, 'c', 3.0, NULL), (4, 'd', 4.0, NULL), (5, 'e', 5.0, NULL)
affected: 3
state: idle

=== name: delete-multiple-count
exec
DELETE FROM t WHERE id >= 3
affected: 3
state: idle

=== name: explain-shaped-result
query
SELECT id FROM t ORDER BY id
columns: id:INTEGER
rows:
i:1
i:2

=== name: explain-select-shape-only
query
EXPLAIN SELECT id FROM t WHERE id = 1
columns: plan:TEXT
rows: any

=== name: explain-does-not-execute
query
SELECT COUNT(*) FROM t
rows:
i:2

=== name: explain-with-parameter
query
EXPLAIN SELECT id FROM t WHERE id = ?
args: i:1
columns: plan:TEXT
rows: any
