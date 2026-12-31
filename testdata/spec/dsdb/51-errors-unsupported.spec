# name: dsdb-errors-unsupported
# description: Recognized but unsupported v1 constructs (ErrUnsupported); session stays idle under auto-commit.
# backend: dsdb
# covers: ERR-UNSUPPORTED, SQL-UNSUPPORTED

=== name: setup
exec
CREATE TABLE t (a INTEGER, b TEXT, c REAL)
affected: 0

=== name: setup-row
exec
INSERT INTO t VALUES (1, 'x', 1.5)
affected: 1

=== name: true-literal
query
SELECT TRUE FROM t
error: ErrUnsupported
state: idle

=== name: false-literal
query
SELECT FALSE FROM t
error: ErrUnsupported
state: idle

=== name: hex-integer-literal
query
SELECT 0x10 FROM t
error: ErrUnsupported
state: idle

=== name: in-list
query
SELECT a FROM t WHERE a IN (1, 2)
error: ErrUnsupported
state: idle

=== name: between
query
SELECT a FROM t WHERE a BETWEEN 1 AND 2
error: ErrUnsupported
state: idle

=== name: case-expression
query
SELECT CASE WHEN a = 1 THEN 'y' ELSE 'n' END FROM t
error: ErrUnsupported
state: idle

=== name: cast
query
SELECT CAST(a AS TEXT) FROM t
error: ErrUnsupported
state: idle

=== name: like
query
SELECT a FROM t WHERE b LIKE 'x%'
error: ErrUnsupported
state: idle

=== name: distinct
query
SELECT DISTINCT a FROM t
error: ErrUnsupported
state: idle

=== name: exists
query
SELECT a FROM t WHERE EXISTS (SELECT 1)
error: ErrUnsupported
state: idle

=== name: scalar-subquery
query
SELECT (SELECT 1) FROM t
error: ErrUnsupported
state: idle

=== name: from-subquery
query
SELECT a FROM (SELECT a FROM t) AS s
error: ErrUnsupported
state: idle

=== name: cte
query
WITH c AS (SELECT a FROM t) SELECT a FROM c
error: ErrUnsupported
state: idle

=== name: union
query
SELECT a FROM t UNION SELECT a FROM t
error: ErrUnsupported
state: idle

=== name: window-function
query
SELECT COUNT(*) OVER () FROM t
error: ErrUnsupported
state: idle

=== name: left-join
query
SELECT t.a FROM t LEFT JOIN t AS u ON t.a = u.a
error: ErrUnsupported
state: idle

=== name: cross-join
query
SELECT t.a FROM t CROSS JOIN t AS u
error: ErrUnsupported
state: idle

=== name: bare-join
query
SELECT t.a FROM t JOIN t AS u ON t.a = u.a
error: ErrUnsupported
state: idle

=== name: join-without-on
query
SELECT t.a FROM t INNER JOIN t AS u
error: ErrUnsupported
state: idle

=== name: using-clause
query
SELECT t.a FROM t INNER JOIN t AS u USING (a)
error: ErrUnsupported
state: idle

=== name: comma-join
query
SELECT t.a FROM t, t AS u
error: ErrUnsupported
state: idle

=== name: limit-comma-form
query
SELECT a FROM t LIMIT 1, 2
error: ErrUnsupported
state: idle

=== name: standalone-offset
query
SELECT a FROM t OFFSET 1
error: ErrUnsupported
state: idle

=== name: unknown-function
query
SELECT unknown_fn(a) FROM t
error: ErrUnsupported
state: idle

=== name: count-distinct
query
SELECT COUNT(DISTINCT a) FROM t
error: ErrUnsupported
state: idle

=== name: integer-aliases-rowid
query
SELECT rowid FROM t
error: ErrBind
state: idle

=== name: multi-column-index
exec
CREATE INDEX idx ON t (a, b)
error: ErrUnsupported
state: idle

=== name: partial-index
exec
CREATE INDEX idx ON t (a) WHERE a > 0
error: ErrUnsupported
state: idle

=== name: expression-index
exec
CREATE INDEX idx ON t (a + 1)
error: ErrUnsupported
state: idle

=== name: table-level-primary-key
exec
CREATE TABLE bad (a INTEGER, b INTEGER, PRIMARY KEY (a, b))
error: ErrUnsupported
state: idle

=== name: column-check
exec
CREATE TABLE bad (a INTEGER CHECK (a > 0))
error: ErrUnsupported
state: idle

=== name: column-default
exec
CREATE TABLE bad (a INTEGER DEFAULT 0)
error: ErrUnsupported
state: idle

=== name: foreign-key
exec
CREATE TABLE bad (a INTEGER REFERENCES t(a))
error: ErrUnsupported
state: idle

=== name: unknown-type-name
exec
CREATE TABLE bad (a INT)
error: ErrUnsupported
state: idle

=== name: column-type-parameter
exec
CREATE TABLE bad (a TEXT(20))
error: ErrUnsupported
state: idle

=== name: insert-select
exec
INSERT INTO t (a) SELECT a FROM t
error: ErrUnsupported
state: idle

=== name: insert-or-replace
exec
INSERT OR REPLACE INTO t VALUES (9, 'z', 9.0)
error: ErrUnsupported
state: idle

=== name: insert-returning
exec
INSERT INTO t VALUES (9, 'z', 9.0) RETURNING a
error: ErrUnsupported
state: idle

=== name: update-order-by
exec
UPDATE t SET a = 2 ORDER BY a
error: ErrUnsupported
state: idle

=== name: delete-limit
exec
DELETE FROM t LIMIT 1
error: ErrUnsupported
state: idle

=== name: savepoint
exec
SAVEPOINT s1
error: ErrUnsupported
state: idle

=== name: alter-table
exec
ALTER TABLE t ADD COLUMN c INTEGER
error: ErrUnsupported
state: idle

=== name: create-view
exec
CREATE VIEW v AS SELECT a FROM t
error: ErrUnsupported
state: idle

=== name: named-parameter
query
SELECT a FROM t WHERE a = :x
error: ErrUnsupported
state: idle

=== name: is-distinct-from
query
SELECT a IS DISTINCT FROM 1 FROM t
error: ErrUnsupported
state: idle

=== name: is-true
query
SELECT a IS TRUE FROM t
error: ErrUnsupported
state: idle

=== name: schema-qualified-table
query
SELECT a FROM main.t
error: ErrUnsupported
state: idle

=== name: select-star-count
query
SELECT SUM(*) FROM t
error: ErrSyntax
state: idle

=== name: explaining-dml
exec
EXPLAIN INSERT INTO t VALUES (9, 'z', 9.0)
error: ErrUnsupported
state: idle
