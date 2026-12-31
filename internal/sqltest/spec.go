package sqltest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Backend values for a fixture.
const (
	BackendOracle = "oracle"
	BackendDSDB   = "dsdb"
)

// KnownErrorCategories lists the public error categories that fixtures may use.
var KnownErrorCategories = []string{
	"ErrSyntax", "ErrUnsupported", "ErrBind", "ErrExists", "ErrType",
	"ErrNumeric", "ErrConstraint", "ErrReadOnly", "ErrBusy", "ErrTxAborted",
	"ErrTxDone", "ErrClosed", "ErrInvalid", "ErrResource", "ErrSize",
	"ErrIO", "ErrCorrupt",
}

// KnownConstraintKinds lists the constraint kinds that may appear as
// ErrConstraint(ConstraintKind).
var KnownConstraintKinds = []string{
	"ConstraintNotNull", "ConstraintUnique", "ConstraintPrimaryKey",
}

// Fixture is one .spec file: a sequence of single-statement cases with
// expected results.
type Fixture struct {
	Name        string
	Description string
	Backend     string // BackendOracle or BackendDSDB
	Covers      []string
	Cases       []Case
	Path        string
}

// Case is one single-statement case.
type Case struct {
	Name string
	Kind string // "exec" or "query"
	SQL  string

	Args []Value // positional ? parameters

	// Query expectations.
	Order    string       // "sorted" (default) or "multiset"
	Columns  []ColumnSpec // optional; only meaningful for DSDB fixtures
	Rows     [][]Value
	HasRows  bool
	AnyRows  bool           // rows: any -- do not compare content, require at least one row
	Expected *ExpectedError // optional; query or exec
	State    string         // optional: "", "idle", "in-tx", "aborted"

	// Exec expectations.
	Affected *int64

	// Budget, when non-nil, overrides Options.MemoryBudget for this case
	// only. It exists so fixtures can prove the deterministic ErrResource
	// contract (sql.md §11) without changing the default budget.
	Budget *int64
}

// ColumnSpec is an expected result column name and static type.
type ColumnSpec struct {
	Name string
	Type string
}

// ExpectedError is a fixture-level error expectation.
type ExpectedError struct {
	Category       string
	ConstraintKind string // only for ErrConstraint
}

func (e *ExpectedError) String() string {
	if e.ConstraintKind != "" {
		return e.Category + "(" + e.ConstraintKind + ")"
	}
	return e.Category
}

// fieldPrefixes are the lines that terminate the SQL body of a case. The
// format requires SQL not to contain a line starting with one of these.
var fieldPrefixes = []string{
	"args:", "order:", "columns:", "rows:", "affected:", "error:", "state:", "budget:",
}

func isFieldLine(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")
	for _, p := range fieldPrefixes {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	return false
}

// ParseFixture parses one .spec fixture. path is used only for diagnostics.
func ParseFixture(data []byte, path string) (*Fixture, error) {
	f := &Fixture{Path: path}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")

	// Split into metadata lines and raw case chunks at "=== " delimiter lines.
	type rawCase struct {
		name  string
		line  int
		lines []string
		start int // line number of first content line
	}
	var meta []string
	var raws []rawCase
	for i, line := range lines {
		if strings.HasPrefix(line, "=== ") {
			head := strings.TrimSpace(strings.TrimPrefix(line, "==="))
			if !strings.HasPrefix(head, "name:") {
				return nil, fmt.Errorf("%s:%d: case header must be '=== name: <name>', got %q", path, i+1, line)
			}
			raws = append(raws, rawCase{
				name: strings.TrimSpace(strings.TrimPrefix(head, "name:")),
				line: i + 1,
				// We record the start of content later; lines fill below.
			})
			raws[len(raws)-1].start = i + 2
			continue
		}
		if len(raws) == 0 {
			meta = append(meta, line)
			continue
		}
		raws[len(raws)-1].lines = append(raws[len(raws)-1].lines, line)
	}

	for _, line := range meta {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "#") {
			return nil, fmt.Errorf("%s: unexpected text before first case: %q", path, t)
		}
		body := strings.TrimSpace(strings.TrimPrefix(t, "#"))
		key, val, ok := strings.Cut(body, ":")
		if !ok {
			continue // plain comment
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "name":
			f.Name = val
		case "description":
			f.Description = val
		case "backend":
			f.Backend = val
		case "covers":
			f.Covers = splitList(val)
		}
	}

	if f.Name == "" {
		return nil, fmt.Errorf("%s: missing '# name:' header", path)
	}
	if f.Backend != BackendOracle && f.Backend != BackendDSDB {
		return nil, fmt.Errorf("%s: '# backend:' must be %q or %q, got %q", path, BackendOracle, BackendDSDB, f.Backend)
	}
	if len(f.Covers) == 0 {
		return nil, fmt.Errorf("%s: missing '# covers:' header", path)
	}
	if len(raws) == 0 {
		return nil, fmt.Errorf("%s: fixture has no cases", path)
	}

	seen := map[string]bool{}
	for _, rc := range raws {
		if rc.name == "" {
			return nil, fmt.Errorf("%s:%d: empty case name", path, rc.line)
		}
		if seen[rc.name] {
			return nil, fmt.Errorf("%s:%d: duplicate case name %q", path, rc.line, rc.name)
		}
		seen[rc.name] = true
		c, err := parseCase(rc.name, rc.lines, f.Backend, path, rc.line)
		if err != nil {
			return nil, err
		}
		f.Cases = append(f.Cases, c)
	}
	if err := validateFixture(f); err != nil {
		return nil, err
	}
	return f, nil
}

func parseCase(name string, lines []string, backend, path string, startLine int) (Case, error) {
	c := Case{Name: name, Order: "sorted"}
	lineNo := func(offset int) int { return startLine + offset }

	// Find kind line.
	i := 0
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i >= len(lines) {
		return c, fmt.Errorf("%s:%d: case %q has no 'exec'/'query' line", path, lineNo(i), name)
	}
	switch strings.TrimSpace(lines[i]) {
	case "exec":
		c.Kind = "exec"
	case "query":
		c.Kind = "query"
	default:
		return c, fmt.Errorf("%s:%d: case %q: expected 'exec' or 'query', got %q", path, lineNo(i), name, lines[i])
	}
	i++

	// Collect SQL until a field line or end.
	var sqlLines []string
	for i < len(lines) && !isFieldLine(lines[i]) {
		sqlLines = append(sqlLines, lines[i])
		i++
	}
	// Trim leading and trailing blank lines from SQL, preserving internal ones.
	for len(sqlLines) > 0 && strings.TrimSpace(sqlLines[0]) == "" {
		sqlLines = sqlLines[1:]
	}
	for len(sqlLines) > 0 && strings.TrimSpace(sqlLines[len(sqlLines)-1]) == "" {
		sqlLines = sqlLines[:len(sqlLines)-1]
	}
	c.SQL = strings.Join(sqlLines, "\n")
	if strings.TrimSpace(c.SQL) == "<empty>" {
		c.SQL = ""
	}
	if c.SQL == "" && c.Kind == "exec" && name != "empty-sql" {
		// An empty exec is only meaningful for the explicit <empty> case.
		if !strings.Contains(strings.Join(sqlLines, "\n"), "<empty>") {
			return c, fmt.Errorf("%s:%d: case %q has no SQL", path, lineNo(i), name)
		}
	}

	// Parse fields.
	rowsMode := false
	for i < len(lines) {
		raw := lines[i]
		t := strings.TrimSpace(raw)
		i++
		if t == "" {
			continue
		}
		if rowsMode {
			// After rows: only row lines are allowed; any field line is an error
			// because rows must be the last field.
			if isFieldLine(raw) {
				return c, fmt.Errorf("%s:%d: case %q: 'rows:' must be the last field", path, lineNo(i-1), name)
			}
			row, err := ParseRow(t)
			if err != nil {
				return c, fmt.Errorf("%s:%d: case %q: bad row %q: %w", path, lineNo(i-1), name, raw, err)
			}
			c.Rows = append(c.Rows, row)
			continue
		}
		switch {
		case strings.HasPrefix(t, "args:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "args:"))
			if v == "" {
				return c, fmt.Errorf("%s:%d: case %q: empty args field", path, lineNo(i-1), name)
			}
			args, err := ParseRow(v)
			if err != nil {
				return c, fmt.Errorf("%s:%d: case %q: bad args: %w", path, lineNo(i-1), name, err)
			}
			c.Args = args
		case strings.HasPrefix(t, "order:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "order:"))
			if v != "sorted" && v != "multiset" {
				return c, fmt.Errorf("%s:%d: case %q: order must be sorted or multiset, got %q", path, lineNo(i-1), name, v)
			}
			c.Order = v
		case strings.HasPrefix(t, "columns:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "columns:"))
			cols, err := parseColumns(v)
			if err != nil {
				return c, fmt.Errorf("%s:%d: case %q: %w", path, lineNo(i-1), name, err)
			}
			c.Columns = cols
		case strings.HasPrefix(t, "rows:"):
			c.HasRows = true
			rowsMode = true
			if v := strings.TrimSpace(strings.TrimPrefix(t, "rows:")); v == "any" {
				c.AnyRows = true
				rowsMode = false
			} else if v != "" {
				return c, fmt.Errorf("%s:%d: case %q: put rows on following lines, not on the 'rows:' line", path, lineNo(i-1), name)
			}
		case strings.HasPrefix(t, "affected:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "affected:"))
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				return c, fmt.Errorf("%s:%d: case %q: bad affected count %q", path, lineNo(i-1), name, v)
			}
			c.Affected = &n
		case strings.HasPrefix(t, "error:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "error:"))
			ee, err := parseExpectedError(v)
			if err != nil {
				return c, fmt.Errorf("%s:%d: case %q: %w", path, lineNo(i-1), name, err)
			}
			c.Expected = ee
		case strings.HasPrefix(t, "state:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "state:"))
			if v != "idle" && v != "in-tx" && v != "aborted" {
				return c, fmt.Errorf("%s:%d: case %q: state must be idle, in-tx or aborted, got %q", path, lineNo(i-1), name, v)
			}
			c.State = v
		case strings.HasPrefix(t, "budget:"):
			v := strings.TrimSpace(strings.TrimPrefix(t, "budget:"))
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				return c, fmt.Errorf("%s:%d: case %q: budget must be a positive byte count, got %q", path, lineNo(i-1), name, v)
			}
			c.Budget = &n
		default:
			return c, fmt.Errorf("%s:%d: case %q: unexpected line %q (SQL must precede all expectation fields)", path, lineNo(i-1), name, t)
		}
	}

	// Required expectations.
	if c.Kind == "query" {
		if c.HasRows && c.Expected != nil {
			return c, fmt.Errorf("%s:%d: case %q: query cannot have both rows and error", path, startLine, name)
		}
		if c.AnyRows && c.Order != "sorted" {
			return c, fmt.Errorf("%s:%d: case %q: rows: any cannot be combined with an order: field", path, startLine, name)
		}
		if c.AnyRows && c.Kind != "query" {
			return c, fmt.Errorf("%s:%d: case %q: rows: any is only valid for query", path, startLine, name)
		}
		if !c.HasRows && c.Expected == nil {
			return c, fmt.Errorf("%s:%d: case %q: query must have rows: or error:", path, startLine, name)
		}
		if c.Affected != nil {
			return c, fmt.Errorf("%s:%d: case %q: query cannot have affected:", path, startLine, name)
		}
	} else {
		if c.HasRows {
			return c, fmt.Errorf("%s:%d: case %q: exec cannot have rows:", path, startLine, name)
		}
		if c.Expected == nil && c.Affected == nil {
			return c, fmt.Errorf("%s:%d: case %q: exec must have affected: or error:", path, startLine, name)
		}
		if c.Expected != nil && c.Affected != nil {
			return c, fmt.Errorf("%s:%d: case %q: exec cannot have both affected and error", path, startLine, name)
		}
	}
	if c.SQL == "" && c.Kind == "query" {
		return c, fmt.Errorf("%s:%d: case %q: query has no SQL", path, startLine, name)
	}
	return c, nil
}

func parseColumns(s string) ([]ColumnSpec, error) {
	if s == "" {
		return nil, fmt.Errorf("empty columns field")
	}
	parts := strings.Split(s, "|")
	var cols []ColumnSpec
	for _, p := range parts {
		p = strings.TrimSpace(p)
		idx := strings.LastIndex(p, ":")
		if idx <= 0 || idx == len(p)-1 {
			return nil, fmt.Errorf("bad column spec %q (want name:TYPE)", p)
		}
		name := strings.TrimSpace(p[:idx])
		typ := strings.TrimSpace(p[idx+1:])
		switch typ {
		case "INTEGER", "REAL", "TEXT", "BLOB", "NULL":
		default:
			return nil, fmt.Errorf("bad column type %q in %q", typ, p)
		}
		cols = append(cols, ColumnSpec{Name: name, Type: typ})
	}
	return cols, nil
}

func parseExpectedError(s string) (*ExpectedError, error) {
	if s == "" {
		return nil, fmt.Errorf("empty error field")
	}
	name, rest, hasParen := strings.Cut(s, "(")
	name = strings.TrimSpace(name)
	if !contains(KnownErrorCategories, name) {
		return nil, fmt.Errorf("unknown error category %q", name)
	}
	ee := &ExpectedError{Category: name}
	if hasParen {
		if !strings.HasSuffix(rest, ")") {
			return nil, fmt.Errorf("unclosed '(' in error %q", s)
		}
		kind := strings.TrimSpace(strings.TrimSuffix(rest, ")"))
		if name != "ErrConstraint" {
			return nil, fmt.Errorf("only ErrConstraint may carry a constraint kind, got %q", s)
		}
		if !contains(KnownConstraintKinds, kind) {
			return nil, fmt.Errorf("unknown constraint kind %q", kind)
		}
		ee.ConstraintKind = kind
	}
	return ee, nil
}

func validateFixture(f *Fixture) error {
	// Oracle fixtures run against SQLite, which cannot express DSDB error
	// categories, column metadata, or session states. Keep the shared fixtures
	// strictly positive and comparable.
	if f.Backend == BackendOracle {
		for _, c := range f.Cases {
			if c.Expected != nil {
				return fmt.Errorf("%s: oracle fixture case %q has error:; error categories are DSDB-specific (put it in a dsdb fixture)", f.Path, c.Name)
			}
			if len(c.Columns) > 0 {
				return fmt.Errorf("%s: oracle fixture case %q has columns:; column names differ in SQLite (put it in a dsdb fixture)", f.Path, c.Name)
			}
			if c.State != "" {
				return fmt.Errorf("%s: oracle fixture case %q has state:; session states are DSDB-specific (put it in a dsdb fixture)", f.Path, c.Name)
			}
			if c.Budget != nil {
				return fmt.Errorf("%s: oracle fixture case %q has budget:; MemoryBudget is DSDB-specific (put it in a dsdb fixture)", f.Path, c.Name)
			}
			if c.Kind == "query" && !c.AnyRows && len(c.Rows) > 1 && c.Order == "sorted" && !hasOrderBy(c.SQL) {
				return fmt.Errorf("%s: oracle fixture case %q returns multiple rows without ORDER BY; set order: multiset (or add a unique ORDER BY)", f.Path, c.Name)
			}
		}
		if err := validateOracleTx(f); err != nil {
			return err
		}
	} else {
		for _, c := range f.Cases {
			if c.Kind == "query" && len(c.Rows) > 1 && c.Order == "sorted" && c.Expected == nil && !hasOrderBy(c.SQL) {
				return fmt.Errorf("%s: dsdb fixture case %q returns multiple rows without ORDER BY; set order: multiset (or add a unique ORDER BY)", f.Path, c.Name)
			}
		}
	}
	return nil
}

// validateOracleTx does a light transaction balance check on shared fixtures:
// the sequence must start and end outside a transaction, and only the
// supported BEGIN/COMMIT/ROLLBACK forms may appear. This is not the DSDB
// transaction state machine; it only catches fixtures that accidentally leave
// an open transaction or nest one.
func validateOracleTx(f *Fixture) error {
	inTx := false
	for _, c := range f.Cases {
		if c.Kind != "exec" {
			continue
		}
		kw := firstKeyword(c.SQL)
		switch kw {
		case "BEGIN":
			if inTx {
				return fmt.Errorf("%s: case %q: BEGIN while already in a transaction", f.Path, c.Name)
			}
			// Only plain BEGIN is shared; READ ONLY is not supported by SQLite.
			if strings.Contains(strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(c.SQL, ";"))), "READ ONLY") {
				return fmt.Errorf("%s: case %q: BEGIN READ ONLY is not supported by SQLite; use a dsdb fixture", f.Path, c.Name)
			}
			inTx = true
		case "COMMIT", "ROLLBACK":
			if !inTx {
				return fmt.Errorf("%s: case %q: %s while no transaction is active", f.Path, c.Name, kw)
			}
			inTx = false
		}
	}
	if inTx {
		return fmt.Errorf("%s: fixture ends inside a transaction (missing COMMIT/ROLLBACK)", f.Path)
	}
	return nil
}

func firstKeyword(sql string) string {
	s := sql
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if strings.HasPrefix(s, "--") {
			if i := strings.IndexByte(s, '\n'); i >= 0 {
				s = s[i+1:]
				continue
			}
			return ""
		}
		break
	}
	end := 0
	for end < len(s) && (s[end] == '_' || s[end] >= 'A' && s[end] <= 'Z' || s[end] >= 'a' && s[end] <= 'z') {
		end++
	}
	return strings.ToUpper(s[:end])
}

// hasOrderBy reports whether the SQL contains an ORDER BY clause at top level.
// It scans outside strings, quoted identifiers and comments.
func hasOrderBy(sql string) bool {
	tokens := topLevelTokens(sql)
	for i := 0; i+1 < len(tokens); i++ {
		if strings.EqualFold(tokens[i], "ORDER") && strings.EqualFold(tokens[i+1], "BY") {
			return true
		}
	}
	return false
}

// topLevelTokens returns bare words at top level (outside quotes and
// comments), plus the words inside parenthesized expressions, since ORDER BY
// may legitimately appear inside a nested expression? DSDB has no subqueries,
// so top-level only is sufficient; but scanning all bare words is safer for
// detecting ORDER BY. Quoted strings/identifiers and comments are excluded.
func topLevelTokens(sql string) []string {
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		switch {
		case ch == '\'' || ch == '"':
			quote := ch
			flush()
			i++
			for i < len(sql) {
				if sql[i] == quote {
					if i+1 < len(sql) && sql[i+1] == quote {
						i += 2
						continue
					}
					break
				}
				i++
			}
		case ch == '-' && i+1 < len(sql) && sql[i+1] == '-':
			flush()
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case ch == '_' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9':
			b.WriteByte(ch)
		default:
			flush()
		}
	}
	flush()
	return tokens
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// LoadFixtures parses every *.spec file under dir, sorted by path.
func LoadFixtures(dir string) ([]*Fixture, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".spec") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []*Fixture
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		f, err := ParseFixture(data, p)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
