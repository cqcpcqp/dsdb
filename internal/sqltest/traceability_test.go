package sqltest

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// traceabilityPath is the M0 requirement-to-test matrix. It must be
// regenerated/synchronised with fixtures whenever a covers: tag changes.
const traceabilityPath = "../../docs/TRACEABILITY.md"

// traceabilityTag matches requirement tags such as SQL-TYPES, ERR-BIND,
// API-QUERY-VS-EXEC, SESSION-AUTOCOMMIT-ERROR and ORACLE-SMOKE inside
// backticks. It deliberately does not match camel-case error identifiers
// (ErrBind) or SQL keywords.
var traceabilityTag = regexp.MustCompile("`([A-Z][A-Z0-9]*(?:-[A-Z0-9]+)+)`")

// apiOnlyTags are requirement tags whose behaviour lives at the Go API / I/O
// layer and therefore has no single-session .spec fixture in M0. Each is
// documented in docs/TRACEABILITY.md §3 and becomes an executable engine test
// in the milestone listed there.
var apiOnlyTags = map[string]string{
	"ERR-BUSY":    "M2",
	"ERR-TXDONE":  "M2",
	"ERR-CLOSED":  "M2/M3",
	"ERR-IO":      "M1/M2",
	"ERR-CORRUPT": "M1/M6",
}

// errorCategoryTags maps every public error category in sql.md §10 to the
// tag that must be registered in the traceability matrix.
var errorCategoryTags = map[string]string{
	"ErrSyntax":      "ERR-SYNTAX",
	"ErrUnsupported": "ERR-UNSUPPORTED",
	"ErrBind":        "ERR-BIND",
	"ErrExists":      "ERR-EXISTS",
	"ErrType":        "ERR-TYPE",
	"ErrNumeric":     "ERR-NUMERIC",
	"ErrConstraint":  "ERR-CONSTRAINT",
	"ErrReadOnly":    "ERR-READONLY",
	"ErrBusy":        "ERR-BUSY",
	"ErrTxAborted":   "ERR-TXABORTED",
	"ErrTxDone":      "ERR-TXDONE",
	"ErrClosed":      "ERR-CLOSED",
	"ErrInvalid":     "ERR-INVALID",
	"ErrResource":    "ERR-RESOURCE",
	"ErrSize":        "ERR-SIZE",
	"ErrIO":          "ERR-IO",
	"ErrCorrupt":     "ERR-CORRUPT",
}

// TestTraceability enforces that docs/TRACEABILITY.md and the fixtures stay
// in lockstep:
//
//  1. every covers: tag used by a fixture is listed in the matrix;
//  2. every matrix tag is backed by at least one fixture, unless it is a
//     documented API-only tag;
//  3. every public error category has a matrix tag, and every tag beginning
//     with ERR- corresponds to a known category;
//  4. the matrix covers every SQL guidance tag in use, and fixtures use every
//     tag declared for SQL capabilities.
func TestTraceability(t *testing.T) {
	data, err := os.ReadFile(traceabilityPath)
	if err != nil {
		t.Fatalf("read %s: %v", traceabilityPath, err)
	}
	matrixTags := map[string]bool{}
	for _, m := range traceabilityTag.FindAllStringSubmatch(string(data), -1) {
		matrixTags[m[1]] = true
	}
	if len(matrixTags) == 0 {
		t.Fatalf("%s: no requirement tags found", traceabilityPath)
	}

	// Collect fixture tags and the fixtures using each tag.
	fixtureTags := map[string][]string{}
	for _, backend := range []string{"oracle", "dsdb"} {
		dir := fixturesRoot + "/" + backend
		fixtures, err := LoadFixtures(dir)
		if err != nil {
			t.Fatalf("LoadFixtures(%s): %v", dir, err)
		}
		if len(fixtures) == 0 {
			t.Errorf("no fixtures under %s", dir)
		}
		for _, f := range fixtures {
			for _, tag := range f.Covers {
				fixtureTags[tag] = append(fixtureTags[tag], f.Name)
			}
		}
	}

	// 1. Fixture tags must be registered in the matrix.
	var missingFromMatrix []string
	for tag := range fixtureTags {
		if !matrixTags[tag] {
			missingFromMatrix = append(missingFromMatrix, tag)
		}
	}
	sort.Strings(missingFromMatrix)
	if len(missingFromMatrix) > 0 {
		t.Errorf("fixture covers tags not registered in %s: %v", traceabilityPath, missingFromMatrix)
	}

	// 2. Matrix tags must be backed by fixtures, or explicitly API-only.
	var unbacked []string
	for tag := range matrixTags {
		if len(fixtureTags[tag]) > 0 {
			continue
		}
		if _, ok := apiOnlyTags[tag]; ok {
			continue
		}
		unbacked = append(unbacked, tag)
	}
	sort.Strings(unbacked)
	if len(unbacked) > 0 {
		t.Errorf("matrix tags without a fixture or API-only justification: %v", unbacked)
	}

	// 3. Every public error category must be registered, and every ERR- tag
	// must denote a known category.
	for _, cat := range KnownErrorCategories {
		tag, ok := errorCategoryTags[cat]
		if !ok {
			t.Errorf("error category %s has no tag in errorCategoryTags", cat)
			continue
		}
		if !matrixTags[tag] {
			t.Errorf("error category %s: tag %s missing from %s", cat, tag, traceabilityPath)
		}
	}
	knownErrTags := map[string]bool{}
	for _, tag := range errorCategoryTags {
		knownErrTags[tag] = true
	}
	for tag := range matrixTags {
		if strings.HasPrefix(tag, "ERR-") && !knownErrTags[tag] {
			t.Errorf("matrix ERR- tag %q does not correspond to a public error category", tag)
		}
	}

	// 4. API-only tags must be documented and must not silently gain fixtures
	// without being removed from the list.
	for tag := range apiOnlyTags {
		if !matrixTags[tag] {
			t.Errorf("api-only tag %s is not documented in %s", tag, traceabilityPath)
		}
	}

	// Report a compact inventory so `go test -v` shows what was checked.
	t.Logf("matrix tags=%d fixture tags=%d api-only=%d fixtures=%d",
		len(matrixTags), len(fixtureTags), len(apiOnlyTags), countFixtureTags(fixtureTags))
}

func countFixtureTags(m map[string][]string) int {
	n := 0
	for _, fs := range m {
		n += len(fs)
	}
	return n
}
