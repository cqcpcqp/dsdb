package sqltest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PinnedSQLiteVersion is the only SQLite version the oracle suite is written
// against. CI installs it via scripts/install-sqlite.sh.
const PinnedSQLiteVersion = "3.54.0"

// OracleVersionError is returned when the configured sqlite3 binary is not the
// pinned version.
type OracleVersionError struct {
	Path string
	Got  string
}

func (e *OracleVersionError) Error() string {
	return fmt.Sprintf("sqlite3 at %s is version %q, want %s", e.Path, e.Got, PinnedSQLiteVersion)
}

// Oracle runs SQL fixtures against a pinned sqlite3 CLI.
type Oracle struct {
	Path    string
	Timeout time.Duration
}

// NewOracle locates sqlite3 and verifies its version. It uses DSDB_SQLITE3
// when set; otherwise it looks for .tools/sqlite/<version>/bin/sqlite3 under
// the repository root, then falls back to "sqlite3" on PATH.
func NewOracle(repoRoot string) (*Oracle, error) {
	path := os.Getenv("DSDB_SQLITE3")
	var tried []string
	if path != "" {
		tried = append(tried, path)
	} else {
		local := repoRoot + "/.tools/sqlite/" + PinnedSQLiteVersion + "/bin/sqlite3"
		if _, err := os.Stat(local); err == nil {
			path = local
		} else {
			if p, err := exec.LookPath("sqlite3"); err == nil {
				path = p
			}
		}
	}
	if path == "" {
		if len(tried) > 0 {
			return nil, fmt.Errorf("sqlite3 not usable (DSDB_SQLITE3=%q): file not found", path)
		}
		return nil, fmt.Errorf("sqlite3 not found: set DSDB_SQLITE3 or run scripts/install-sqlite.sh")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("sqlite3 at %q: %w", path, err)
	}
	o := &Oracle{Path: path, Timeout: 30 * time.Second}
	got, err := o.Version()
	if err != nil {
		return nil, err
	}
	if got != PinnedSQLiteVersion {
		return nil, &OracleVersionError{Path: path, Got: got}
	}
	return o, nil
}

var versionRe = regexp.MustCompile(`^(\d+\.\d+\.\d+)\b`)

// Version returns the SQLite library version reported by the CLI.
func (o *Oracle) Version() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout())
	defer cancel()
	out, err := exec.CommandContext(ctx, o.Path, "-batch", "-noinit", ":memory:", "SELECT sqlite_version();").Output()
	if err != nil {
		return "", fmt.Errorf("querying sqlite3 version: %w", err)
	}
	v := strings.TrimSpace(string(out))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		return "", fmt.Errorf("unexpected sqlite_version() output %q", v)
	}
	return v, nil
}

func (o *Oracle) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 30 * time.Second
}

// CaseResult is the observed outcome of one oracle case.
type CaseResult struct {
	Rows [][]Value
}

// RunFixture executes all cases of an oracle fixture against a fresh SQLite
// database and returns the observed results in case order.
//
// It uses the sqlite3 CLI in quote mode with escape processing off. Query
// results are parsed from that mode; SQLite always prints unquoted Inf/-Inf
// and includes no header row (headers are disabled), so an empty block means
// zero rows.
//
// Positional "?" parameters are expanded to typed SQL literals by the runner.
// This keeps the shared fixtures focused on semantics SQLite and DSDB agree
// on; DSDB itself receives the arguments through its API when the same
// fixtures are run against the future engine.
func (o *Oracle) RunFixture(f *Fixture) ([]CaseResult, error) {
	if f.Backend != BackendOracle {
		return nil, fmt.Errorf("fixture %s: backend is %q, not oracle", f.Path, f.Backend)
	}
	nonce := markerNonce(f)
	if strings.Contains(strings.Join(allSQL(f), "\n"), nonce) {
		return nil, fmt.Errorf("fixture %s: SQL contains the marker nonce %q", f.Path, nonce)
	}

	var script bytes.Buffer
	script.WriteString(".bail on\n")
	script.WriteString(".headers off\n")
	for i, c := range f.Cases {
		fmt.Fprintf(&script, ".print %s_B_%d\n", nonce, i)
		sql, err := expandParams(c.SQL, c.Args)
		if err != nil {
			return nil, fmt.Errorf("fixture %s: case %q: %w", f.Path, c.Name, err)
		}
		script.WriteString(sql)
		if !strings.HasSuffix(strings.TrimRight(sql, " \t\r\n"), ";") {
			// A trailing "--" comment would swallow a semicolon appended on the
			// same line; put the terminator on its own line.
			script.WriteString("\n;")
		}
		script.WriteString("\n")
		// For DML, also observe SQLite's affected-row count. RowsAffected is part
		// of the shared semantics (UPDATE counts matched rows even when values
		// are unchanged), so the oracle checks it too. DDL/transaction control
		// are excluded because SQLite's changes() is not defined as 0 for them.
		if c.Kind == "exec" && c.Affected != nil && isDML(sql) {
			script.WriteString("SELECT changes();\n")
		}
		fmt.Fprintf(&script, ".print %s_E_%d\n", nonce, i)
	}

	ctx, cancel := context.WithTimeout(context.Background(), o.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, o.Path, "-batch", "-noinit", "-quote", "-escape", "off", ":memory:")
	cmd.Stdin = &script
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("fixture %s: sqlite3 timed out: %w", f.Path, ctx.Err())
	}
	blocks, err := splitBlocks(stdout.String(), nonce, len(f.Cases))
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("fixture %s: sqlite3 failed: %v (stderr: %s)", f.Path, runErr, indentLines(msg, "  "))
		}
		return nil, fmt.Errorf("fixture %s: %w (exit: %v)", f.Path, err, runErr)
	}
	if runErr != nil {
		return nil, fmt.Errorf("fixture %s: sqlite3 failed: %v (stderr: %s)", f.Path, runErr, strings.TrimSpace(stderr.String()))
	}
	if strings.TrimSpace(stderr.String()) != "" {
		return nil, fmt.Errorf("fixture %s: unexpected sqlite3 stderr: %s", f.Path, strings.TrimSpace(stderr.String()))
	}

	results := make([]CaseResult, len(f.Cases))
	for i, block := range blocks {
		rows, err := parseQuoteRows(block)
		if err != nil {
			return nil, fmt.Errorf("fixture %s: case %q: parsing sqlite3 output: %w", f.Path, f.Cases[i].Name, err)
		}
		c := f.Cases[i]
		if c.Kind == "exec" && c.Affected != nil && isDML(c.SQL) {
			// The last row is the changes() probe appended by this runner.
			if len(rows) == 0 || len(rows[len(rows)-1]) != 1 || rows[len(rows)-1][0].Kind != KindInteger {
				return nil, fmt.Errorf("fixture %s: case %q: missing changes() probe in sqlite3 output", f.Path, c.Name)
			}
			affected := rows[len(rows)-1][0].Int
			if affected != *c.Affected {
				return nil, fmt.Errorf("fixture %s: case %q: sqlite3 changes() = %d, expected affected: %d (RowsAffected contract in docs/api.md 5.2)", f.Path, c.Name, affected, *c.Affected)
			}
			rows = rows[:len(rows)-1]
		}
		results[i] = CaseResult{Rows: rows}
	}
	return results, nil
}

// isDML reports whether sql is an INSERT, UPDATE or DELETE statement (the
// statements whose RowsAffected contract matches SQLite's changes()).
func isDML(sql string) bool {
	switch firstKeyword(sql) {
	case "INSERT", "UPDATE", "DELETE":
		return true
	}
	return false
}

func allSQL(f *Fixture) []string {
	out := make([]string, len(f.Cases))
	for i, c := range f.Cases {
		out[i] = c.SQL
	}
	return out
}

// markerNonce derives a deterministic marker prefix from the fixture content.
func markerNonce(f *Fixture) string {
	// FNV-1a over the fixture name and all SQL. Deterministic across runs and
	// platforms.
	var h uint64 = 14695981039346656037
	for _, s := range append([]string{f.Name}, allSQL(f)...) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= 0xff
		h *= 1099511628211
	}
	return fmt.Sprintf("__DSDB_ORACLE_%s_%016x__", f.Name, h)
}

// expandParams replaces each top-level '?' outside strings, quoted identifiers
// and comments with a typed SQL literal. The count must match args exactly.
func expandParams(sql string, args []Value) (string, error) {
	var b strings.Builder
	argIdx := 0
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		switch ch {
		case '\'', '"':
			quote := ch
			b.WriteByte(ch)
			i++
			for i < len(sql) {
				b.WriteByte(sql[i])
				if sql[i] == quote {
					if i+1 < len(sql) && sql[i+1] == quote {
						i++
						b.WriteByte(sql[i])
						i++
						continue
					}
					break
				}
				i++
			}
		case '-':
			if i+1 < len(sql) && sql[i+1] == '-' {
				b.WriteString("--")
				i += 2
				for i < len(sql) {
					b.WriteByte(sql[i])
					if sql[i] == '\n' {
						break
					}
					i++
				}
			} else {
				b.WriteByte(ch)
			}
		case '?':
			if argIdx >= len(args) {
				return "", fmt.Errorf("SQL has more '?' placeholders than args (%d)", len(args))
			}
			lit, err := sqlLiteral(args[argIdx])
			if err != nil {
				return "", fmt.Errorf("arg %d: %w", argIdx+1, err)
			}
			b.WriteString(lit)
			argIdx++
		default:
			b.WriteByte(ch)
		}
	}
	if argIdx != len(args) {
		return "", fmt.Errorf("SQL has %d '?' placeholders but %d args", argIdx, len(args))
	}
	return b.String(), nil
}

// sqlLiteral renders a typed SQL literal for SQLite. The result is only used
// by the oracle runner; DSDB fixtures pass typed arguments through the API.
func sqlLiteral(v Value) (string, error) {
	switch v.Kind {
	case KindNull:
		return "NULL", nil
	case KindInteger:
		if v.Int == math.MinInt64 {
			// SQLite parses -9223372036854775808 as the minimum integer. Writing
			// it as a plain literal is fine, but parenthesize to avoid unary
			// minus being applied after the overflow check.
			return "(-9223372036854775808)", nil
		}
		return strconv.FormatInt(v.Int, 10), nil
	case KindReal:
		switch {
		case math.IsInf(v.Real, 1):
			return "9e999", nil
		case math.IsInf(v.Real, -1):
			return "-9e999", nil
		case math.IsNaN(v.Real):
			return "", fmt.Errorf("NaN is not a DSDB value")
		}
		s := strconv.FormatFloat(normalizeZero(v.Real), 'g', -1, 64)
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		return s, nil
	case KindText:
		return "'" + strings.ReplaceAll(v.Text, "'", "''") + "'", nil
	case KindBlob:
		var hexs strings.Builder
		for _, byteVal := range v.Blob {
			fmt.Fprintf(&hexs, "%02x", byteVal)
		}
		return "X'" + hexs.String() + "'", nil
	default:
		return "", fmt.Errorf("unknown value kind %d", int(v.Kind))
	}
}

// splitBlocks extracts the content between each B_i/E_i marker pair.
func splitBlocks(out, nonce string, n int) ([]string, error) {
	blocks := make([]string, n)
	rest := out
	for i := 0; i < n; i++ {
		bMarker := fmt.Sprintf("%s_B_%d", nonce, i)
		eMarker := fmt.Sprintf("%s_E_%d", nonce, i)
		bi := strings.Index(rest, bMarker+"\n")
		if bi < 0 {
			return nil, fmt.Errorf("missing begin marker for case %d", i)
		}
		rest = rest[bi+len(bMarker)+1:]
		ei := strings.Index(rest, eMarker+"\n")
		if ei < 0 {
			return nil, fmt.Errorf("missing end marker for case %d", i)
		}
		blocks[i] = rest[:ei]
		rest = rest[ei+len(eMarker)+1:]
	}
	if strings.TrimSpace(rest) != "" {
		return nil, fmt.Errorf("unexpected output after last case: %q", truncate(rest, 120))
	}
	return blocks, nil
}

// parseQuoteRows parses sqlite3 quote-mode output into typed rows. Rows are
// separated by newlines outside quoted strings; values by commas outside
// quoted strings.
func parseQuoteRows(block string) ([][]Value, error) {
	var rows [][]Value
	i := 0
	for i < len(block) {
		// Skip blank lines and leading whitespace before a row.
		for i < len(block) && (block[i] == '\n' || block[i] == ' ' || block[i] == '\t' || block[i] == '\r') {
			i++
		}
		if i >= len(block) {
			break
		}
		var row []Value
		for {
			v, next, err := parseQuoteValue(block, i)
			if err != nil {
				return nil, fmt.Errorf("at offset %d: %w", i, err)
			}
			row = append(row, v)
			i = next
			if i >= len(block) {
				rows = append(rows, row)
				break
			}
			switch block[i] {
			case ',':
				i++
				continue
			case '\n':
				i++
				rows = append(rows, row)
			case ' ', '\t', '\r':
				i++
				continue
			default:
				return nil, fmt.Errorf("expected ',' or newline after value, got %q", block[i])
			}
			break
		}
	}
	return rows, nil
}

func parseQuoteValue(s string, i int) (Value, int, error) {
	if i >= len(s) {
		return Value{}, i, fmt.Errorf("unexpected end of output")
	}
	ch := s[i]
	switch {
	case ch == '\'':
		var b strings.Builder
		i++
		for {
			if i >= len(s) {
				return Value{}, i, fmt.Errorf("unterminated text value")
			}
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					b.WriteByte('\'')
					i += 2
					continue
				}
				i++
				return TextValue(b.String()), i, nil
			}
			b.WriteByte(s[i])
			i++
		}
	case (ch == 'x' || ch == 'X') && i+1 < len(s) && s[i+1] == '\'':
		i += 2
		start := i
		for i < len(s) && s[i] != '\'' {
			i++
		}
		if i >= len(s) {
			return Value{}, i, fmt.Errorf("unterminated blob value")
		}
		hexs := s[start:i]
		i++
		blob, err := parseHex(hexs)
		if err != nil {
			return Value{}, i, fmt.Errorf("bad blob value x'%s': %w", hexs, err)
		}
		return BlobValue(blob), i, nil
	case strings.HasPrefix(s[i:], "NULL") && valueBoundary(s, i+4):
		return NullValue(), i + 4, nil
	case strings.HasPrefix(s[i:], "Inf") && valueBoundary(s, i+3):
		return RealValue(math.Inf(1)), i + 3, nil
	case strings.HasPrefix(s[i:], "-Inf") && valueBoundary(s, i+4):
		return RealValue(math.Inf(-1)), i + 4, nil
	default:
		start := i
		for i < len(s) && s[i] != ',' && s[i] != '\n' && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' {
			i++
		}
		tok := s[start:i]
		if tok == "" {
			return Value{}, i, fmt.Errorf("empty value")
		}
		if !strings.ContainsAny(tok, ".eE") {
			n, err := strconv.ParseInt(tok, 10, 64)
			if err != nil {
				return Value{}, i, fmt.Errorf("bad integer %q: %w", tok, err)
			}
			return IntValue(n), i, nil
		}
		f, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return Value{}, i, fmt.Errorf("bad real %q: %w", tok, err)
		}
		return RealValue(f), i, nil
	}
}

func valueBoundary(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	return s[i] == ',' || s[i] == '\n' || s[i] == ' ' || s[i] == '\t' || s[i] == '\r'
}

func parseHex(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("odd number of hex digits")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		hi, err := hexVal(s[i])
		if err != nil {
			return nil, err
		}
		lo, err := hexVal(s[i+1])
		if err != nil {
			return nil, err
		}
		out[i/2] = hi<<4 | lo
	}
	return out, nil
}

func hexVal(c byte) (byte, error) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', nil
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, nil
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("invalid hex digit %q", c)
	}
}

func indentLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// CompareRows compares observed rows with expected rows. order may be "sorted"
// (default; compare in order) or "multiset" (compare as ordered-by-key
// multisets). It returns a human-readable difference or "" when equal.
func CompareRows(expected, observed [][]Value, order string) string {
	if order == "" {
		order = "sorted"
	}
	if order == "sorted" {
		if len(expected) != len(observed) {
			return fmt.Sprintf("row count: want %d, got %d\nwant: %s\ngot:  %s", len(expected), len(observed), formatRows(expected), formatRows(observed))
		}
		for i := range expected {
			if !RowEqual(expected[i], observed[i]) {
				return fmt.Sprintf("row %d: want %s, got %s", i+1, formatRow(expected[i]), formatRow(observed[i]))
			}
		}
		return ""
	}
	if len(expected) != len(observed) {
		return fmt.Sprintf("row count: want %d, got %d\nwant: %s\ngot:  %s", len(expected), len(observed), formatRows(expected), formatRows(observed))
	}
	exp := make([]string, len(expected))
	obs := make([]string, len(observed))
	for i := range expected {
		exp[i] = RowKey(expected[i])
		obs[i] = RowKey(observed[i])
	}
	sort.Strings(exp)
	sort.Strings(obs)
	for i := range exp {
		if exp[i] != obs[i] {
			return fmt.Sprintf("multiset differs:\nwant: %s\ngot:  %s", strings.Join(exp, "\n      "), strings.Join(obs, "\n      "))
		}
	}
	return ""
}

func formatRows(rows [][]Value) string {
	if len(rows) == 0 {
		return "(0 rows)"
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = formatRow(r)
	}
	return strings.Join(parts, "\n      ")
}

func formatRow(r []Value) string {
	parts := make([]string, len(r))
	for i, v := range r {
		parts[i] = v.String()
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// ErrNoSQLite indicates that no usable sqlite3 was found.
var ErrNoSQLite = errors.New("sqlite3 oracle unavailable")
