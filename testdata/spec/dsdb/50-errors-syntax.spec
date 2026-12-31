# name: dsdb-errors-syntax
# description: Lexical/grammar errors (ErrSyntax) in auto-commit statements; each leaves the session idle.
# backend: dsdb
# covers: ERR-SYNTAX, SQL-SYNTAX, SQL-SELECT-NO-FROM, SQL-COMMENTS, SQL-IDENTIFIERS, SESSION-AUTOCOMMIT-ERROR

=== name: setup-table
exec
CREATE TABLE t (a INTEGER, b TEXT)
affected: 0
state: idle

=== name: setup-row
exec
INSERT INTO t VALUES (1, 'x')
affected: 1
state: idle

=== name: empty-input
exec
<empty>
error: ErrSyntax
state: idle

=== name: unterminated-string
query
SELECT 'abc
error: ErrSyntax
state: idle

=== name: unterminated-quoted-identifier
query
SELECT "abc FROM t
error: ErrSyntax
state: idle

=== name: unterminated-blob
query
SELECT X'0
error: ErrSyntax
state: idle

=== name: odd-hex-blob
query
SELECT X'0g'
error: ErrSyntax
state: idle

=== name: integer-literal-overflow
query
SELECT 99999999999999999999
error: ErrSyntax
state: idle

=== name: reserved-word-as-identifier
exec
CREATE TABLE select (a INTEGER)
error: ErrSyntax
state: idle

=== name: alias-without-as
query
SELECT a x FROM t
error: ErrSyntax
state: idle

=== name: comparison-chain
query
SELECT a = a = a FROM t
error: ErrSyntax
state: idle

=== name: star-in-expression
query
SELECT a + * FROM t
error: ErrSyntax
state: idle

=== name: trailing-comma-in-select
query
SELECT a, FROM t
error: ErrSyntax
state: idle

=== name: clauses-out-of-order
query
SELECT a FROM t ORDER BY a WHERE a = 1
error: ErrSyntax
state: idle

=== name: double-semicolon
query
SELECT a FROM t;;
error: ErrSyntax
state: idle

=== name: two-statements
query
SELECT a FROM t; SELECT a FROM t
error: ErrSyntax
state: idle

=== name: comment-only-input
exec
-- nothing here
error: ErrSyntax
state: idle

=== name: block-comment-unsupported
query
SELECT /* c */ a FROM t
error: ErrSyntax
state: idle

=== name: duplicate-constraint
exec
CREATE TABLE bad (a INTEGER NOT NULL NOT NULL)
error: ErrSyntax
state: idle

=== name: empty-column-list
exec
CREATE TABLE bad ()
error: ErrSyntax
state: idle

=== name: select-without-from
query
SELECT 1
error: ErrUnsupported
state: idle
