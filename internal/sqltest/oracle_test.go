package sqltest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixturesRoot = "../../testdata/spec"

// oracleForTest returns a pinned oracle or skips/fails according to the CI
// contract: DSDB_REQUIRE_SQLITE=1 means a missing or mismatched sqlite3 is a
// hard failure; otherwise the test is skipped with the reason.
func oracleForTest(t *testing.T) *Oracle {
	t.Helper()
	o, err := NewOracle(filepath.Join("..", ".."))
	if err != nil {
		if os.Getenv("DSDB_REQUIRE_SQLITE") == "1" {
			t.Fatalf("DSDB_REQUIRE_SQLITE=1 but sqlite3 oracle is unavailable: %v", err)
		}
		t.Skipf("sqlite3 oracle unavailable (set DSDB_SQLITE3 or run scripts/install-sqlite.sh): %v", err)
	}
	return o
}

func TestOraclePinnedVersion(t *testing.T) {
	o := oracleForTest(t)
	got, err := o.Version()
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if got != PinnedSQLiteVersion {
		t.Fatalf("sqlite3 version = %q, want %s", got, PinnedSQLiteVersion)
	}
}

// TestOracleFixtures runs every fixture under testdata/spec/oracle against
// SQLite and compares observed rows with the expected rows. This is the
// executable form of docs/sql.md section 12's shared-subset contract.
func TestOracleFixtures(t *testing.T) {
	o := oracleForTest(t)
	dir := filepath.Join(fixturesRoot, "oracle")
	fixtures, err := LoadFixtures(dir)
	if err != nil {
		t.Fatalf("LoadFixtures(%s): %v", dir, err)
	}
	if len(fixtures) == 0 {
		t.Fatalf("no oracle fixtures found under %s", dir)
	}
	for _, f := range fixtures {
		f := f
		t.Run(f.Name, func(t *testing.T) {
			results, err := o.RunFixture(f)
			if err != nil {
				t.Fatalf("RunFixture: %v", err)
			}
			for i, c := range f.Cases {
				if c.Kind != "query" || c.AnyRows {
					continue
				}
				if diff := CompareRows(c.Rows, results[i].Rows, c.Order); diff != "" {
					t.Errorf("case %q (%s): %s", c.Name, c.SQL, diff)
				}
			}
		})
	}
}

// TestAllFixturesParse sanity-checks both fixture directories (oracle and
// dsdb) so syntax errors or missing expectations fail in M0 even before the
// DSDB engine exists to run the dsdb fixtures.
func TestAllFixturesParse(t *testing.T) {
	for _, backend := range []string{"oracle", "dsdb"} {
		dir := filepath.Join(fixturesRoot, backend)
		fixtures, err := LoadFixtures(dir)
		if err != nil {
			t.Fatalf("LoadFixtures(%s): %v", dir, err)
		}
		if len(fixtures) == 0 {
			t.Errorf("no fixtures under %s", dir)
		}
		for _, f := range fixtures {
			if f.Backend != backend {
				t.Errorf("%s: fixture %q has backend %q, want %q", f.Path, f.Name, f.Backend, backend)
			}
		}
	}
}

func TestExpandParams(t *testing.T) {
	cases := []struct {
		sql  string
		args []Value
		want string
	}{
		{"SELECT ?", []Value{IntValue(1)}, "SELECT 1"},
		{"SELECT ?", []Value{RealValue(1.5)}, "SELECT 1.5"},
		{"SELECT ?", []Value{RealValue(2)}, "SELECT 2.0"},
		{"SELECT ?", []Value{TextValue("it's")}, "SELECT 'it''s'"},
		{"SELECT ?", []Value{BlobValue([]byte{0, 255})}, "SELECT X'00ff'"},
		{"SELECT ?", []Value{NullValue()}, "SELECT NULL"},
		{"SELECT ? FROM t WHERE a = ? AND b = ?", []Value{IntValue(1), TextValue("x"), BlobValue(nil)}, "SELECT 1 FROM t WHERE a = 'x' AND b = X''"},
		{"SELECT '?' -- ?\n, ?", []Value{IntValue(7)}, "SELECT '?' -- ?\n, 7"},
		{"SELECT \"?\" FROM t", nil, "SELECT \"?\" FROM t"},
	}
	for _, tc := range cases {
		got, err := expandParams(tc.sql, tc.args)
		if err != nil {
			t.Errorf("expandParams(%q): %v", tc.sql, err)
			continue
		}
		if got != tc.want {
			t.Errorf("expandParams(%q) = %q, want %q", tc.sql, got, tc.want)
		}
	}

	if _, err := expandParams("SELECT ?, ?", []Value{IntValue(1)}); err == nil {
		t.Error("expected error for too few args")
	}
	if _, err := expandParams("SELECT ?", []Value{IntValue(1), IntValue(2)}); err == nil {
		t.Error("expected error for too many args")
	}
}

func TestMarkerNonceAvoidsCollision(t *testing.T) {
	f := &Fixture{Name: "f", Cases: []Case{{SQL: "SELECT 1"}, {SQL: "SELECT 2"}}}
	nonce := markerNonce(f)
	if strings.Contains(strings.Join(allSQL(f), "\n"), nonce) {
		t.Fatalf("nonce %q accidentally appears in SQL", nonce)
	}
	// Deterministic.
	if nonce != markerNonce(f) {
		t.Fatalf("marker nonce is not deterministic")
	}
	// Different content gives a different nonce.
	g := &Fixture{Name: "f", Cases: []Case{{SQL: "SELECT 3"}, {SQL: "SELECT 2"}}}
	if nonce == markerNonce(g) {
		t.Fatalf("different fixtures produced the same nonce %q", nonce)
	}
}

func TestCompareRows(t *testing.T) {
	a := [][]Value{{IntValue(1), TextValue("x")}, {IntValue(2), TextValue("y")}}
	b := [][]Value{{IntValue(2), TextValue("y")}, {IntValue(1), TextValue("x")}}
	if diff := CompareRows(a, a, "sorted"); diff != "" {
		t.Errorf("sorted equal rows reported diff: %s", diff)
	}
	if diff := CompareRows(a, b, "sorted"); diff == "" {
		t.Error("sorted comparison accepted different order")
	}
	if diff := CompareRows(a, b, "multiset"); diff != "" {
		t.Errorf("multiset comparison rejected equal multisets: %s", diff)
	}
	if diff := CompareRows(a, [][]Value{{IntValue(1), TextValue("x")}}, "multiset"); diff == "" {
		t.Error("multiset comparison accepted different row count")
	}
	if diff := CompareRows([][]Value{{RealValue(-0.0)}}, [][]Value{{RealValue(0.0)}}, "sorted"); diff != "" {
		t.Errorf("-0.0 and 0.0 should compare equal: %s", diff)
	}
}
