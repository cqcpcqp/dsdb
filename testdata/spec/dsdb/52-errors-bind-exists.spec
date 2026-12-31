# name: dsdb-errors-bind-exists
# description: Name resolution, arity and object-existence errors (ErrBind/ErrExists), and IF [NOT] EXISTS no-ops.
# backend: dsdb
# covers: ERR-BIND, ERR-EXISTS, SQL-IF-EXISTS, SQL-NAMESPACE, SQL-IDENTIFIERS

=== name: setup-table
exec
CREATE TABLE t (a INTEGER, b TEXT)
affected: 0

=== name: setup-row
exec
INSERT INTO t VALUES (1, 'x')
affected: 1

=== name: setup-other
exec
CREATE TABLE other (a INTEGER, c TEXT)
affected: 0

=== name: unknown-table
query
SELECT a FROM missing
error: ErrBind
state: idle

=== name: unknown-column
query
SELECT missing FROM t
error: ErrBind
state: idle

=== name: ambiguous-unqualified-column
query
SELECT a FROM t INNER JOIN other ON t.a = other.a
error: ErrBind
state: idle

=== name: unknown-qualified-column
query
SELECT t.missing FROM t
error: ErrBind
state: idle

=== name: unknown-table-alias
query
SELECT x.a FROM t AS x
rows:
i:1

=== name: alias-hides-table-name
query
SELECT t.a FROM t AS x
error: ErrBind
state: idle

=== name: duplicate-table-alias
query
SELECT x.a FROM t AS x INNER JOIN t AS x ON x.a = x.a
error: ErrBind
state: idle

=== name: self-join-without-alias
query
SELECT t.a FROM t INNER JOIN t ON t.a = t.a
error: ErrBind
state: idle

=== name: unknown-star-qualifier
query
SELECT missing.* FROM t
error: ErrBind
state: idle

=== name: unknown-order-alias
query
SELECT a FROM t ORDER BY missing
error: ErrBind
state: idle

=== name: group-by-ordinal-out-of-range
query
SELECT a FROM t GROUP BY 2
error: ErrBind
state: idle

=== name: order-by-ordinal-out-of-range
query
SELECT a FROM t ORDER BY 2
error: ErrBind
state: idle

=== name: group-by-zero
query
SELECT a FROM t GROUP BY 0
error: ErrBind
state: idle

=== name: ungrouped-column-in-aggregate-query
query
SELECT a, COUNT(*) FROM t
error: ErrBind
state: idle

=== name: ungrouped-column-with-group-by-other
query
SELECT a, b FROM t GROUP BY a
error: ErrBind
state: idle

=== name: having-un-grouped-column
query
SELECT a, COUNT(*) FROM t GROUP BY a HAVING b = 'x'
error: ErrBind
state: idle

=== name: order-by-un-grouped-column-in-aggregate
query
SELECT COUNT(*) FROM t ORDER BY a
error: ErrBind
state: idle

=== name: drop-missing-table
exec
DROP TABLE missing
error: ErrBind
state: idle

=== name: create-index-unknown-table
exec
CREATE INDEX idx ON missing (a)
error: ErrBind
state: idle

=== name: create-index-unknown-column
exec
CREATE INDEX idx ON t (missing)
error: ErrBind
state: idle

=== name: insert-unknown-column
exec
INSERT INTO t (missing) VALUES (1)
error: ErrBind
state: idle

=== name: insert-duplicate-column
exec
INSERT INTO t (a, a) VALUES (1, 2)
error: ErrBind
state: idle

=== name: insert-value-count-mismatch
exec
INSERT INTO t (a, b) VALUES (1)
error: ErrBind
state: idle

=== name: insert-too-many-values
exec
INSERT INTO t VALUES (1, 'x', 3)
error: ErrBind
state: idle

=== name: update-unknown-column
exec
UPDATE t SET missing = 1
error: ErrBind
state: idle

=== name: update-duplicate-column
exec
UPDATE t SET a = 1, a = 2
error: ErrBind
state: idle

=== name: delete-unknown-column
exec
DELETE FROM t WHERE missing = 1
error: ErrBind
state: idle

=== name: parameter-too-few
query
SELECT a FROM t WHERE a = ? AND b = ?
args: i:1
error: ErrBind
state: idle

=== name: parameter-too-many
query
SELECT a FROM t WHERE a = ?
args: i:1 | i:2
error: ErrBind
state: idle

=== name: too-many-values-for-insert-named-columns
exec
INSERT INTO t (a) VALUES (1, 'x')
error: ErrBind
state: idle

=== name: table-already-exists
exec
CREATE TABLE t (a INTEGER)
error: ErrExists
state: idle

=== name: create-index-name-taken-by-table
exec
CREATE INDEX other ON t (a)
error: ErrExists
state: idle

=== name: drop-index-as-table
exec
DROP TABLE other
affected: 0

=== name: create-table-name-taken-by-index
exec
CREATE INDEX idx ON t (a)
affected: 0

=== name: table-name-collides-with-index
exec
CREATE TABLE idx (x INTEGER)
error: ErrExists
state: idle

=== name: duplicate-column-name
exec
CREATE TABLE bad (a INTEGER, A TEXT)
error: ErrExists
state: idle

=== name: create-table-if-not-exists
exec
CREATE TABLE IF NOT EXISTS t (completely_ignored INTEGER)
affected: 0
state: idle

=== name: create-table-if-not-exists-ignores-index-collision
exec
CREATE TABLE IF NOT EXISTS idx (x INTEGER)
affected: 0
state: idle

=== name: create-index-if-not-exists-ignores-table-collision
exec
CREATE INDEX IF NOT EXISTS t ON missing (missing)
affected: 0
state: idle

=== name: create-index-if-not-exists-existing-index
exec
CREATE INDEX IF NOT EXISTS idx ON missing (missing)
affected: 0
state: idle

=== name: drop-index
exec
DROP INDEX idx
affected: 0

=== name: drop-index-if-exists-missing
exec
DROP INDEX IF EXISTS idx
affected: 0

=== name: drop-table-if-exists-missing
exec
DROP TABLE IF EXISTS missing
affected: 0

=== name: drop-table-if-exists-ignores-index-name
exec
CREATE INDEX idx2 ON t (a)
affected: 0

=== name: drop-table-if-exists-index-only
exec
DROP TABLE IF EXISTS idx2
affected: 0

=== name: drop-index-on-table-name-fails
exec
DROP INDEX t
error: ErrBind
state: idle

=== name: create-index-name-taken
exec
CREATE INDEX idx2 ON t (a)
error: ErrExists
state: idle

=== name: drop-index-original
exec
DROP INDEX idx2
affected: 0
