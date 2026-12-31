# name: dsdb-errors-type-numeric
# description: Static type errors (ErrType) and numeric errors (ErrNumeric), distinct from SQLite semantics.
# backend: dsdb
# covers: ERR-TYPE, ERR-NUMERIC, SQL-ARITH, SQL-NULL, SQL-TYPES, SQL-STATIC-TYPE

=== name: create-one
exec
CREATE TABLE one (x INTEGER)
affected: 0

=== name: insert-one
exec
INSERT INTO one VALUES (1)
affected: 1


=== name: setup
exec
CREATE TABLE t (i INTEGER, r REAL, s TEXT, b BLOB)
affected: 0

=== name: setup-row
exec
INSERT INTO t VALUES (1, 1.5, 'x', X'00')
affected: 1

=== name: numeric-plus-text
query
SELECT i + s FROM t
error: ErrType
state: idle

=== name: text-times-number
query
SELECT s * 2 FROM t
error: ErrType
state: idle

=== name: modulo-real
query
SELECT r % 2 FROM t
error: ErrType
state: idle

=== name: modulo-text
query
SELECT s % 2 FROM t
error: ErrType
state: idle

=== name: unary-minus-text
query
SELECT -s FROM t
error: ErrType
state: idle

=== name: compare-integer-text
query
SELECT i = s FROM t
error: ErrType
state: idle

=== name: compare-text-blob
query
SELECT s = b FROM t
error: ErrType
state: idle

=== name: where-text-is-not-boolean
query
SELECT i FROM t WHERE s
error: ErrType
state: idle

=== name: and-with-text
query
SELECT i AND s FROM t
error: ErrType
state: idle

=== name: not-with-text
query
SELECT NOT s FROM t
error: ErrType
state: idle

=== name: sum-text
query
SELECT SUM(s) FROM t
error: ErrType
state: idle

=== name: avg-blob
query
SELECT AVG(b) FROM t
error: ErrType
state: idle

=== name: aggregate-in-where
query
SELECT i FROM t WHERE COUNT(*) > 0
error: ErrType
state: idle

=== name: aggregate-in-group-by
query
SELECT i FROM t GROUP BY COUNT(*)
error: ErrType
state: idle

=== name: aggregate-in-insert-values
exec
INSERT INTO t (i) VALUES (COUNT(*))
error: ErrType
state: idle

=== name: aggregate-in-update-set
exec
UPDATE t SET i = COUNT(*)
error: ErrType
state: idle

=== name: nested-aggregate
query
SELECT SUM(COUNT(*)) FROM t
error: ErrType
state: idle

=== name: order-by-grouped-aggregate-ok
query
SELECT i, COUNT(*) FROM t GROUP BY i ORDER BY COUNT(*)
rows:
i:1 | i:1

=== name: insert-type-mismatch
exec
INSERT INTO t (i) VALUES ('not an int')
error: ErrType
state: idle

=== name: insert-real-into-integer
exec
INSERT INTO t (i) VALUES (1.5)
error: ErrType
state: idle

=== name: insert-null-types-ok
exec
INSERT INTO t (i, r, s, b) VALUES (NULL, NULL, NULL, NULL)
affected: 1
state: idle

=== name: update-type-mismatch-even-no-match
exec
UPDATE t SET i = 'x' WHERE i = 999
error: ErrType
state: idle

=== name: having-non-boolean
query
SELECT i, COUNT(*) FROM t GROUP BY i HAVING i
error: ErrType
state: idle

=== name: limit-negative
query
SELECT i FROM t LIMIT -1
error: ErrType
state: idle

=== name: limit-real
query
SELECT i FROM t LIMIT 1.5
error: ErrType
state: idle

=== name: offset-negative
query
SELECT i FROM t OFFSET -1
error: ErrType
state: idle

=== name: limit-text
query
SELECT i FROM t LIMIT 'x'
error: ErrType
state: idle

=== name: limit-null
query
SELECT i FROM t LIMIT NULL
error: ErrType
state: idle

=== name: group-by-ordinal-to-aggregate
query
SELECT i, COUNT(*) FROM t GROUP BY 2
error: ErrType
state: idle

=== name: integer-division-by-zero
query
SELECT 1 / 0 FROM one
error: ErrNumeric
state: idle

=== name: integer-modulo-by-zero
query
SELECT 1 % 0 FROM one
error: ErrNumeric
state: idle

=== name: real-division-by-zero
query
SELECT 1.0 / 0.0 FROM one
error: ErrNumeric
state: idle

=== name: real-divided-by-integer-zero
query
SELECT 1.0 / 0 FROM one
error: ErrNumeric
state: idle

=== name: integer-add-overflow
query
SELECT 9223372036854775807 + 1 FROM one
error: ErrNumeric
state: idle

=== name: integer-sub-overflow
query
SELECT -9223372036854775808 - 1 FROM one
error: ErrNumeric
state: idle

=== name: integer-mul-overflow
query
SELECT 9223372036854775807 * 2 FROM one
error: ErrNumeric
state: idle

=== name: integer-negation-overflow
query
SELECT -(-9223372036854775808) FROM one
error: ErrNumeric
state: idle

=== name: setup-max-rows
exec
CREATE TABLE big (x INTEGER)
affected: 0

=== name: insert-max-row-1
exec
INSERT INTO big VALUES (9223372036854775807)
affected: 1

=== name: insert-max-row-2
exec
INSERT INTO big VALUES (9223372036854775807)
affected: 1

=== name: integer-sum-overflow
query
SELECT SUM(x) FROM big
error: ErrNumeric
state: idle

=== name: nan-from-inf-subtraction
query
SELECT (1e308 * 10) - (1e308 * 10) FROM one
error: ErrNumeric
state: idle

=== name: nan-from-zero-times-inf
query
SELECT 0.0 * (1e308 * 10) FROM one
error: ErrNumeric
state: idle

=== name: nan-from-inf-div-inf
query
SELECT (1e308 * 10) / (1e308 * 10) FROM one
error: ErrNumeric
state: idle

=== name: null-divided-by-zero-is-null
query
SELECT NULL / 0 FROM one
rows:
null

=== name: null-modulo-zero-is-null
query
SELECT NULL % 0 FROM one
rows:
null

=== name: real-overflow-is-positive-inf
query
SELECT 1e308 * 10 FROM one
rows:
r:+inf

=== name: real-negative-overflow-is-negative-inf
query
SELECT -1e308 * 10 FROM one
rows:
r:-inf

=== name: real-literal-overflow
query
SELECT 1e400 FROM one
error: ErrNumeric
state: idle

=== name: negative-real-literal-overflow
query
SELECT -1e400 FROM one
error: ErrNumeric
state: idle

=== name: negative-zero-normalized
query
SELECT -0.0, -1.0 * 0.0 FROM one
rows:
r:0 | r:0

=== name: string-to-bigint-literal-is-syntax
query
SELECT 9223372036854775808 FROM one
error: ErrSyntax
state: idle

=== name: min-int-literal-folded
query
SELECT -9223372036854775808 FROM one
rows:
i:-9223372036854775808

=== name: clean-up-extra-row
exec
DELETE FROM t WHERE i IS NULL
affected: 1
state: idle
