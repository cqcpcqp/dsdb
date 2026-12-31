// Package sqltest contains the M0 test foundation for DSDB: a typed canonical
// value encoding, the .spec fixture format, and the SQLite oracle runner.
//
// It is test-only infrastructure. Nothing here is part of the public dsdb API.
package sqltest

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is the type of a SQL value. DSDB has no BOOL, DATE or DECIMAL types.
type Kind int

const (
	KindNull Kind = iota
	KindInteger
	KindReal
	KindText
	KindBlob
)

func (k Kind) String() string {
	switch k {
	case KindNull:
		return "null"
	case KindInteger:
		return "integer"
	case KindReal:
		return "real"
	case KindText:
		return "text"
	case KindBlob:
		return "blob"
	default:
		return fmt.Sprintf("kind(%d)", int(k))
	}
}

// Value is a typed SQL value. Only the field matching Kind is meaningful.
type Value struct {
	Kind Kind
	Int  int64
	Real float64
	Text string
	Blob []byte
}

func NullValue() Value          { return Value{Kind: KindNull} }
func IntValue(v int64) Value    { return Value{Kind: KindInteger, Int: v} }
func RealValue(v float64) Value { return Value{Kind: KindReal, Real: normalizeZero(v)} }
func TextValue(v string) Value  { return Value{Kind: KindText, Text: v} }
func BlobValue(v []byte) Value  { return Value{Kind: KindBlob, Blob: append([]byte(nil), v...)} }

// normalizeZero maps -0.0 to +0.0; DSDB normalizes negative zero at every point.
func normalizeZero(f float64) float64 {
	if f == 0 {
		return 0
	}
	return f
}

// String returns the canonical, typed, human-readable encoding used in fixture
// files:
//
//	null
//	i:42
//	r:1.5            (+inf / -inf for infinities)
//	t:"quoted text"   (Go string quoting)
//	b:00ff            (lowercase hex; empty blob is b:)
func (v Value) String() string {
	switch v.Kind {
	case KindNull:
		return "null"
	case KindInteger:
		return "i:" + strconv.FormatInt(v.Int, 10)
	case KindReal:
		if math.IsInf(v.Real, 1) {
			return "r:+inf"
		}
		if math.IsInf(v.Real, -1) {
			return "r:-inf"
		}
		return "r:" + strconv.FormatFloat(normalizeZero(v.Real), 'g', -1, 64)
	case KindText:
		return "t:" + strconv.Quote(v.Text)
	case KindBlob:
		return "b:" + hex.EncodeToString(v.Blob)
	default:
		return fmt.Sprintf("?kind(%d)", int(v.Kind))
	}
}

// Equal reports whether two values are identical under DSDB semantics.
// Real values are compared bitwise after -0.0 normalization; NaN is not a
// DSDB value and never compares equal.
func Equal(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindNull:
		return true
	case KindInteger:
		return a.Int == b.Int
	case KindReal:
		if math.IsNaN(a.Real) || math.IsNaN(b.Real) {
			return false
		}
		return math.Float64bits(normalizeZero(a.Real)) == math.Float64bits(normalizeZero(b.Real))
	case KindText:
		return a.Text == b.Text
	case KindBlob:
		return bytes.Equal(a.Blob, b.Blob)
	default:
		return false
	}
}

// RowEqual reports whether two rows have the same length and values.
func RowEqual(a, b []Value) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

// RowKey returns a canonical string for multiset comparison.
func RowKey(row []Value) string {
	parts := make([]string, len(row))
	for i, v := range row {
		parts[i] = v.String()
	}
	return strings.Join(parts, "\x1f")
}

// ParseValue parses a canonical typed value such as those produced by
// Value.String. It requires the whole string to be consumed.
func ParseValue(s string) (Value, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Value{}, fmt.Errorf("empty value")
	}
	v, rest, err := parseValuePrefix(s)
	if err != nil {
		return Value{}, err
	}
	if strings.TrimSpace(rest) != "" {
		return Value{}, fmt.Errorf("unexpected trailing text %q", rest)
	}
	return v, nil
}

// ParseRow parses a row encoded as values separated by '|':
//
//	i:1 | t:"a" | null
//
// Text values use Go string quoting, so they may contain '|' or spaces.
func ParseRow(line string) ([]Value, error) {
	rest := strings.TrimSpace(line)
	if rest == "" {
		return nil, fmt.Errorf("empty row")
	}
	var row []Value
	for {
		v, r, err := parseValuePrefix(rest)
		if err != nil {
			return nil, err
		}
		row = append(row, v)
		r = strings.TrimLeft(r, " \t")
		if r == "" {
			return row, nil
		}
		if r[0] != '|' {
			return nil, fmt.Errorf("expected '|' after value, got %q", r)
		}
		rest = strings.TrimLeft(r[1:], " \t")
		if rest == "" {
			return nil, fmt.Errorf("dangling '|' at end of row")
		}
	}
}

func isValueDelimiter(c byte) bool {
	return c == ' ' || c == '\t' || c == '|' || c == ',' || c == '\n' || c == '\r'
}

// parseValuePrefix parses one canonical value from the start of s and returns
// the remainder.
func parseValuePrefix(s string) (Value, string, error) {
	switch {
	case strings.HasPrefix(s, "null") && (len(s) == 4 || isValueDelimiter(s[4])):
		return NullValue(), s[4:], nil

	case strings.HasPrefix(s, "i:"):
		rest := s[2:]
		end := 0
		for end < len(rest) && !isValueDelimiter(rest[end]) {
			end++
		}
		tok := rest[:end]
		if tok == "" {
			return Value{}, "", fmt.Errorf("missing integer after i:")
		}
		n, err := strconv.ParseInt(tok, 10, 64)
		if err != nil {
			return Value{}, "", fmt.Errorf("bad integer %q: %w", tok, err)
		}
		return IntValue(n), rest[end:], nil

	case strings.HasPrefix(s, "r:"):
		rest := s[2:]
		end := 0
		for end < len(rest) && !isValueDelimiter(rest[end]) {
			end++
		}
		tok := rest[:end]
		if tok == "" {
			return Value{}, "", fmt.Errorf("missing real after r:")
		}
		switch tok {
		case "+inf", "inf":
			return RealValue(math.Inf(1)), rest[end:], nil
		case "-inf":
			return RealValue(math.Inf(-1)), rest[end:], nil
		}
		f, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return Value{}, "", fmt.Errorf("bad real %q: %w", tok, err)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return Value{}, "", fmt.Errorf("bad real %q: NaN/Inf must be written r:+inf or r:-inf", tok)
		}
		return RealValue(f), rest[end:], nil

	case strings.HasPrefix(s, "t:"):
		quoted, err := strconv.QuotedPrefix(s[2:])
		if err != nil {
			return Value{}, "", fmt.Errorf("bad text value: %w", err)
		}
		text, err := strconv.Unquote(quoted)
		if err != nil {
			return Value{}, "", fmt.Errorf("bad text value: %w", err)
		}
		if !utf8.ValidString(text) {
			return Value{}, "", fmt.Errorf("text value is not valid UTF-8")
		}
		return TextValue(text), s[2+len(quoted):], nil

	case strings.HasPrefix(s, "b:"):
		rest := s[2:]
		end := 0
		for end < len(rest) && !isValueDelimiter(rest[end]) {
			end++
		}
		hexs := rest[:end]
		b, err := hex.DecodeString(hexs)
		if err != nil {
			return Value{}, "", fmt.Errorf("bad blob hex %q: %w", hexs, err)
		}
		return BlobValue(b), rest[end:], nil

	default:
		return Value{}, "", fmt.Errorf("unrecognized canonical value prefix in %q", s)
	}
}
