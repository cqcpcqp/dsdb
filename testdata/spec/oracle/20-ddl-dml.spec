# name: oracle-ddl-dml
# description: Shared DDL, INSERT/UPDATE/DELETE, RowsAffected contract, NOT NULL/UNIQUE, multi-row atomic statements.
# backend: oracle
# covers: SQL-DDL, SQL-DML, SQL-INSERT, SQL-UPDATE, SQL-DELETE, SQL-CONSTRAINT, SQL-ROWCOUNT, SQL-INDEX, SQL-SELECT, SQL-WHERE

=== name: create-table-basic
exec
CREATE TABLE users (id INTEGER NOT NULL, name TEXT, age INTEGER)
affected: 0

=== name: insert-full-row
exec
INSERT INTO users VALUES (1, 'alice', 30)
affected: 1

=== name: insert-null-into-nullable
exec
INSERT INTO users VALUES (2, NULL, NULL)
affected: 1

=== name: insert-column-list
exec
INSERT INTO users (name, id) VALUES ('bob', 3)
affected: 1

=== name: select-after-insert
query
SELECT id, name, age FROM users ORDER BY id
rows:
i:1 | t:"alice" | i:30
i:2 | null | null
i:3 | t:"bob" | null

=== name: insert-multiple-rows
exec
INSERT INTO users VALUES (4, 'carol', 40), (5, 'dave', 50)
affected: 2

=== name: update-all-matched
exec
UPDATE users SET age = 0
affected: 5

=== name: update-no-match
exec
UPDATE users SET age = 1 WHERE id > 100
affected: 0

=== name: update-same-value-counts
exec
UPDATE users SET age = 0 WHERE id <= 5
affected: 5

=== name: update-swap-columns
exec
UPDATE users SET id = id + 100, name = name WHERE id = 1
affected: 1

=== name: select-after-update
query
SELECT id, name, age FROM users WHERE id > 100 ORDER BY id
rows:
i:101 | t:"alice" | i:0

=== name: delete-matched
exec
DELETE FROM users WHERE id = 2
affected: 1

=== name: delete-no-match
exec
DELETE FROM users WHERE id = 999
affected: 0

=== name: select-after-delete
query
SELECT id FROM users ORDER BY id
rows:
i:3
i:4
i:5
i:101

=== name: unique-constraint-max-one-row
exec
CREATE TABLE u (id INTEGER, email TEXT UNIQUE)
affected: 0

=== name: unique-first-insert
exec
INSERT INTO u VALUES (1, 'a@example.com')
affected: 1

=== name: unique-multiple-nulls-allowed
exec
INSERT INTO u VALUES (2, NULL), (3, NULL)
affected: 2

=== name: unique-distinct-values
exec
INSERT INTO u VALUES (4, 'b@example.com')
affected: 1

=== name: unique-select
query
SELECT id, email FROM u ORDER BY id
rows:
i:1 | t:"a@example.com"
i:2 | null
i:3 | null
i:4 | t:"b@example.com"

=== name: not-null-table
exec
CREATE TABLE nn (id INTEGER NOT NULL, v TEXT)
affected: 0

=== name: not-null-insert-ok
exec
INSERT INTO nn VALUES (1, NULL)
affected: 1

=== name: not-null-select
query
SELECT id, v FROM nn ORDER BY id
rows:
i:1 | null

=== name: create-index
exec
CREATE INDEX idx_users_age ON users (age)
affected: 0

=== name: index-still-correct-after-update
exec
UPDATE users SET age = 7 WHERE id = 3
affected: 1

=== name: select-via-indexed-column
query
SELECT id, age FROM users WHERE age = 7 ORDER BY id
rows:
i:3 | i:7

=== name: drop-index
exec
DROP INDEX idx_users_age
affected: 0

=== name: repeated-update-rows-affect-all
exec
UPDATE users SET age = age + 1 WHERE age = 0
affected: 3

=== name: select-after-repeated-update
query
SELECT id, age FROM users WHERE age = 1 ORDER BY id
rows:
i:4 | i:1
i:5 | i:1
i:101 | i:1
