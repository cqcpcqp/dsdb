# name: oracle-types-expressions
# description: Shared-subset literals, typed columns, arithmetic, comparison, NULL logic and ordering.
# backend: oracle
# covers: SQL-TYPES, SQL-LITERAL, SQL-ARITH, SQL-NULL, SQL-ORDER, SQL-WHERE, SQL-LIMIT, SQL-SELECT, SQL-EXPRESSION, SQL-PARAM, SQL-COMMENTS

=== name: create-one
exec
CREATE TABLE one (x INTEGER)
affected: 0

=== name: insert-one
exec
INSERT INTO one VALUES (1)
affected: 1


=== name: create
exec
CREATE TABLE t (i INTEGER, r REAL, s TEXT, b BLOB)
affected: 0

=== name: insert-literals
exec
INSERT INTO t VALUES (1, 1.5, 'a', X'00ff'), (-2, -0.0, 'b', X''), (9223372036854775807, 2.0, NULL, NULL)
affected: 3

=== name: select-literals-and-types
query
SELECT i, r, s, b FROM t ORDER BY i
rows:
i:-2 | r:0 | t:"b" | b:
i:1 | r:1.5 | t:"a" | b:00ff
i:9223372036854775807 | r:2 | null | null

=== name: min-int-literal
query
SELECT -9223372036854775808 AS a, 9223372036854775807 AS b FROM one
rows:
i:-9223372036854775808 | i:9223372036854775807

=== name: integer-arithmetic
query
SELECT 1 + 2 AS a, 7 - 10 AS b, 6 * 7 AS c, (-7) / 2 AS d, (-7) % 2 AS e, 7 % (-2) AS f FROM one
rows:
i:3 | i:-3 | i:42 | i:-3 | i:-1 | i:1

=== name: real-arithmetic
query
SELECT 1.5 + 2.25 AS a, 1.0 / 4.0 AS b, 2.0 * 1.5 AS c FROM one
rows:
r:3.75 | r:0.25 | r:3

=== name: mixed-arithmetic-is-real
query
SELECT 1 + 2.5 AS a, 4 / 2.0 AS b, 2 * 1.5 AS c FROM one
rows:
r:3.5 | r:2 | r:3

=== name: unary-operators
query
SELECT -(-3) AS a, -(2.5) AS b, +5 AS c, -(1 + 2) AS d FROM one
rows:
i:3 | r:-2.5 | i:5 | i:-3

=== name: precedence
query
SELECT 1 + 2 * 3 AS a, (1 + 2) * 3 AS b, -2 * 3 AS c, 10 - 3 - 2 AS d FROM one
rows:
i:7 | i:9 | i:-6 | i:5

=== name: comparison-integers
query
SELECT 1 = 1, 1 != 2, 2 <> 2, 1 < 2, 2 <= 2, 3 > 2, 3 >= 4 FROM one
rows:
i:1 | i:1 | i:0 | i:1 | i:1 | i:1 | i:0

=== name: numeric-cross-type-comparison
query
SELECT 1 = 1.0, 1 < 1.5, 2.0 > 2, 2.5 <= 3 FROM one
rows:
i:1 | i:1 | i:0 | i:1

=== name: text-and-blob-ordering
query
SELECT 'a' < 'b', 'a' < 'ab', 'B' < 'a', X'00' < X'0001', X'01' < X'02' FROM one
rows:
i:1 | i:1 | i:1 | i:1 | i:1

=== name: null-comparison-is-null
query
SELECT NULL = NULL, NULL != 1, NULL < 1, 1 = NULL FROM one
rows:
null | null | null | null

=== name: null-is-null
query
SELECT NULL IS NULL, 1 IS NULL, NULL IS NOT NULL, 1 IS NOT NULL FROM one
rows:
i:1 | i:0 | i:0 | i:1

=== name: three-valued-logic
query
SELECT (1 AND 1), (1 AND 0), (0 AND NULL), (1 OR NULL), (0 OR NULL), (NOT 0), (NOT 1), (NOT NULL) FROM one
rows:
i:1 | i:0 | i:0 | i:1 | null | i:1 | i:0 | null

=== name: null-and-false-is-false
query
SELECT (NULL AND 0), (NULL OR 1), (NULL AND 1), (NULL OR 0) FROM one
rows:
i:0 | i:1 | null | null

=== name: precedence-not-and-or
query
SELECT (NOT 1 = 2), (NOT 0 AND 0), (1 OR 0 AND 0), ((1 OR 0) AND 0) FROM one
rows:
i:1 | i:0 | i:1 | i:0

=== name: short-circuit-and
query
SELECT 0 AND (1 / 0), 1 OR (1 / 0) FROM one
rows:
i:0 | i:1

=== name: where-true-only
query
SELECT i FROM t WHERE i > 0 ORDER BY i
rows:
i:1
i:9223372036854775807

=== name: where-null-drops
query
SELECT i FROM t WHERE s = 'a' OR s = NULL ORDER BY i
rows:
i:1

=== name: where-is-null
query
SELECT i FROM t WHERE s IS NULL
rows:
i:9223372036854775807

=== name: order-asc-null-first
query
SELECT s FROM t ORDER BY s ASC, i ASC
rows:
null
t:"a"
t:"b"

=== name: order-desc-null-last
query
SELECT s FROM t ORDER BY s DESC, i ASC
rows:
t:"b"
t:"a"
null

=== name: order-real
query
SELECT r FROM t ORDER BY r ASC, i ASC
rows:
r:0
r:1.5
r:2

=== name: order-blob
query
SELECT b FROM t ORDER BY b ASC, i ASC
rows:
null
b:
b:00ff

=== name: limit-offset
query
SELECT i FROM t ORDER BY i ASC LIMIT 2 OFFSET 1
rows:
i:1
i:9223372036854775807

=== name: limit-zero
query
SELECT i FROM t ORDER BY i LIMIT 0
rows:

=== name: limit-beyond-rows
query
SELECT i FROM t ORDER BY i LIMIT 100 OFFSET 1
rows:
i:1
i:9223372036854775807

=== name: parameter-all-types
query
SELECT ?, ?, ?, ? FROM one
args: i:42 | r:1.25 | t:"x'y" | b:00ff
rows:
i:42 | r:1.25 | t:"x'y" | b:00ff

=== name: parameter-null
query
SELECT ? IS NULL AS is_null FROM one
args: null
rows:
i:1

=== name: parameter-in-where
query
SELECT i FROM t WHERE i >= ? AND s <> ? ORDER BY i
args: i:0 | t:"z"
rows:
i:1

=== name: parameters-in-expression
query
SELECT i + ? AS n FROM t WHERE s = ? ORDER BY i
args: i:10 | t:"a"
rows:
i:11

=== name: text-special-characters
query
SELECT 'a''b' AS a, '' AS b, 'line1
line2' AS c FROM one
rows:
t:"a'b" | t:"" | t:"line1\nline2"

=== name: comment
query
SELECT 1 AS x FROM one -- trailing comment
rows:
i:1

=== name: boolean-result-is-integer-one-or-zero
query
SELECT (1 = 1), (1 = 2), (1 = NULL) FROM one
rows:
i:1 | i:0 | null
