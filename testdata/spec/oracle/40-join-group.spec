# name: oracle-join-group
# description: INNER JOIN, aggregate functions, GROUP BY, HAVING, empty-set aggregation, ORDER BY aliases and ordinals.
# backend: oracle
# covers: SQL-JOIN, SQL-AGG, SQL-GROUP, SQL-HAVING, SQL-ORDER, SQL-SELECT, SQL-WHERE

=== name: create-dept
exec
CREATE TABLE dept (id INTEGER, name TEXT)
affected: 0

=== name: insert-dept
exec
INSERT INTO dept VALUES (1, 'eng'), (2, 'sales'), (3, 'empty')
affected: 3

=== name: create-emp
exec
CREATE TABLE emp (id INTEGER, dept_id INTEGER, salary INTEGER, bonus REAL)
affected: 0

=== name: insert-emp
exec
INSERT INTO emp VALUES (1, 1, 100, 1.5), (2, 1, 200, NULL), (3, 2, 300, 2.5), (4, 2, 300, 0.0), (5, 3, NULL, NULL)
affected: 5

=== name: inner-join
query
SELECT e.id, d.name FROM emp AS e INNER JOIN dept AS d ON e.dept_id = d.id ORDER BY e.id
rows:
i:1 | t:"eng"
i:2 | t:"eng"
i:3 | t:"sales"
i:4 | t:"sales"
i:5 | t:"empty"

=== name: inner-join-drops-nonmatching
query
SELECT e.id FROM emp AS e INNER JOIN dept AS d ON e.dept_id = d.id WHERE d.name = 'eng' ORDER BY e.id
rows:
i:1
i:2

=== name: inner-join-on-false
query
SELECT e.id FROM emp AS e INNER JOIN dept AS d ON 0 ORDER BY e.id
rows:

=== name: count-star
query
SELECT COUNT(*) FROM emp
rows:
i:5

=== name: count-column-ignores-null
query
SELECT COUNT(salary) FROM emp
rows:
i:4

=== name: count-null
query
SELECT COUNT(NULL) FROM emp
rows:
i:0

=== name: sum-integer
query
SELECT SUM(salary) FROM emp
rows:
i:900

=== name: sum-real
query
SELECT SUM(bonus) FROM emp
rows:
r:4

=== name: avg-integer-is-real
query
SELECT AVG(salary) FROM emp
rows:
r:225

=== name: avg-real
query
SELECT AVG(bonus) FROM emp
rows:
r:1.3333333333333333

=== name: min-max-integer
query
SELECT MIN(salary), MAX(salary) FROM emp
rows:
i:100 | i:300

=== name: min-max-text
query
SELECT MIN(name), MAX(name) FROM dept
rows:
t:"empty" | t:"sales"

=== name: agg-empty-table
query
SELECT COUNT(*), COUNT(salary), SUM(salary), AVG(salary), MIN(salary), MAX(salary) FROM emp WHERE id > 100
rows:
i:0 | i:0 | null | null | null | null

=== name: group-by-tree
query
SELECT dept_id, COUNT(*), SUM(salary) FROM emp GROUP BY dept_id ORDER BY dept_id
rows:
i:1 | i:2 | i:300
i:2 | i:2 | i:600
i:3 | i:1 | null

=== name: group-by-having
query
SELECT dept_id, COUNT(*) AS c FROM emp GROUP BY dept_id HAVING COUNT(*) > 1 ORDER BY dept_id
rows:
i:1 | i:2
i:2 | i:2

=== name: group-by-ordinal
query
SELECT dept_id, COUNT(*) FROM emp GROUP BY 1 ORDER BY 1
rows:
i:1 | i:2
i:2 | i:2
i:3 | i:1

=== name: having-no-group-by
query
SELECT COUNT(*) FROM emp HAVING COUNT(*) > 0
rows:
i:5

=== name: having-no-group-by-false
query
SELECT COUNT(*) FROM emp HAVING COUNT(*) > 100
rows:

=== name: group-by-null-key
query
SELECT bonus, COUNT(*) FROM emp GROUP BY bonus ORDER BY bonus
rows:
null | i:2
r:0 | i:1
r:1.5 | i:1
r:2.5 | i:1

=== name: group-by-expression
query
SELECT dept_id * 10 AS d10, COUNT(*) FROM emp GROUP BY dept_id * 10 ORDER BY d10
rows:
i:10 | i:2
i:20 | i:2
i:30 | i:1

=== name: order-by-alias
query
SELECT dept_id AS d, COUNT(*) AS c FROM emp GROUP BY dept_id ORDER BY c DESC, d ASC
rows:
i:1 | i:2
i:2 | i:2
i:3 | i:1

=== name: order-by-ordinal
query
SELECT dept_id, COUNT(*) FROM emp GROUP BY dept_id ORDER BY 2 DESC, 1 ASC
rows:
i:1 | i:2
i:2 | i:2
i:3 | i:1

=== name: order-by-aggregate-not-in-select
query
SELECT dept_id FROM emp GROUP BY dept_id ORDER BY SUM(salary) DESC, dept_id ASC
rows:
i:2
i:1
i:3

=== name: join-with-group-by
query
SELECT d.name, COUNT(*) AS n FROM emp AS e INNER JOIN dept AS d ON e.dept_id = d.id GROUP BY d.name ORDER BY n DESC, d.name ASC
rows:
t:"eng" | i:2
t:"sales" | i:2
t:"empty" | i:1

=== name: where-then-group
query
SELECT dept_id, COUNT(*) FROM emp WHERE salary >= 200 GROUP BY dept_id ORDER BY dept_id
rows:
i:1 | i:1
i:2 | i:2

=== name: count-only-no-from-not-supported-here
query
SELECT COUNT(*) FROM emp WHERE dept_id = 3
rows:
i:1

=== name: order-by-expression
query
SELECT id, salary FROM emp ORDER BY salary DESC, id ASC
rows:
i:3 | i:300
i:4 | i:300
i:2 | i:200
i:1 | i:100
i:5 | null

=== name: order-by-desc-null-last-multi
query
SELECT id, salary FROM emp ORDER BY salary ASC, id ASC
rows:
i:5 | null
i:1 | i:100
i:2 | i:200
i:3 | i:300
i:4 | i:300

=== name: aggregate-sum-null-all
query
SELECT SUM(salary) FROM emp WHERE dept_id = 3
rows:
null

=== name: group-by-empty-input
query
SELECT dept_id, COUNT(*) FROM emp WHERE id > 100 GROUP BY dept_id ORDER BY dept_id
rows:
