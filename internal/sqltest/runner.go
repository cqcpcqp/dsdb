package sqltest

import (
	"fmt"
	"reflect"
)

// CaseObservation is what a DSDB test runner reports for one case. The oracle
// runner only fills Rows; the future DSDB runner fills the other fields too
// (error category, constraint kind, result columns, RowsAffected, session
// state).
type CaseObservation struct {
	Rows [][]Value

	// Columns is the result metadata in column order. Nil means "not
	// observed"; it is only required when the fixture has columns:.
	Columns []ColumnSpec

	// RowsAffected is only meaningful when the table reports one (DML/DDL).
	Affected    int64
	HasAffected bool

	// ErrCategory is "" when the statement succeeded, otherwise one of
	// KnownErrorCategories.
	ErrCategory    string
	ConstraintKind string // only when ErrCategory == "ErrConstraint"

	// State is "idle", "in-tx" or "aborted" for Session executions; "" means
	// not observed.
	State string
}

// Runner executes fixtures for one backend. Once the DSDB engine exists, its
// test adapter implements Runner so the same fixture files (including the
// error/state/column expectations) run against DSDB.
type Runner interface {
	RunFixture(f *Fixture) ([]CaseObservation, error)
}

// CompareCase compares a fixture case with an observation and returns a
// human-readable difference, or "" when the observation satisfies the
// expectations. It is exported so the M3+ DSDB test adapter uses exactly the
// same comparison rules as the oracle runner and the harness self-tests.
func CompareCase(c Case, obs CaseObservation) string {
	if c.Expected != nil {
		if obs.ErrCategory != c.Expected.Category {
			return fmt.Sprintf("error category: want %s, got %q", c.Expected.Category, obs.ErrCategory)
		}
		if c.Expected.ConstraintKind != "" && obs.ConstraintKind != c.Expected.ConstraintKind {
			return fmt.Sprintf("constraint kind: want %s, got %q", c.Expected.ConstraintKind, obs.ConstraintKind)
		}
		if c.State != "" && obs.State != "" && obs.State != c.State {
			return fmt.Sprintf("session state: want %s, got %s", c.State, obs.State)
		}
		return ""
	}

	if obs.ErrCategory != "" {
		return fmt.Sprintf("unexpected error: got %s (constraint %q)", obs.ErrCategory, obs.ConstraintKind)
	}
	if c.State != "" && obs.State != "" && obs.State != c.State {
		return fmt.Sprintf("session state: want %s, got %s", c.State, obs.State)
	}

	if c.Kind == "query" {
		if len(c.Columns) > 0 {
			if obs.Columns == nil {
				return "result columns were not observed (fixture has columns:)"
			}
			if !reflect.DeepEqual(c.Columns, obs.Columns) {
				return fmt.Sprintf("columns: want %v, got %v", c.Columns, obs.Columns)
			}
		}
		if c.AnyRows {
			if len(obs.Rows) == 0 {
				return "expected at least one row, got zero"
			}
			return ""
		}
		return CompareRows(c.Rows, obs.Rows, c.Order)
	}

	if c.Affected != nil {
		if !obs.HasAffected {
			return "RowsAffected was not observed (fixture has affected:)"
		}
		if obs.Affected != *c.Affected {
			return fmt.Sprintf("RowsAffected: want %d, got %d", *c.Affected, obs.Affected)
		}
	}
	return ""
}
