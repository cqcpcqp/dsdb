package sqltest

import "testing"

func TestCompareCase(t *testing.T) {
	affected := int64(2)
	cases := []struct {
		name string
		c    Case
		obs  CaseObservation
		want bool // true means no difference expected
	}{
		{
			name: "query rows sorted",
			c:    Case{Kind: "query", HasRows: true, Order: "sorted", Rows: [][]Value{{IntValue(1)}, {IntValue(2)}}},
			obs:  CaseObservation{Rows: [][]Value{{IntValue(1)}, {IntValue(2)}}},
			want: true,
		},
		{
			name: "query rows wrong order",
			c:    Case{Kind: "query", HasRows: true, Order: "sorted", Rows: [][]Value{{IntValue(1)}, {IntValue(2)}}},
			obs:  CaseObservation{Rows: [][]Value{{IntValue(2)}, {IntValue(1)}}},
			want: false,
		},
		{
			name: "query multiset ignores order",
			c:    Case{Kind: "query", HasRows: true, Order: "multiset", Rows: [][]Value{{IntValue(1)}, {IntValue(2)}}},
			obs:  CaseObservation{Rows: [][]Value{{IntValue(2)}, {IntValue(1)}}},
			want: true,
		},
		{
			name: "query error expected but succeeded",
			c:    Case{Kind: "query", Expected: &ExpectedError{Category: "ErrSyntax"}},
			obs:  CaseObservation{Rows: nil},
			want: false,
		},
		{
			name: "query error category mismatch",
			c:    Case{Kind: "query", Expected: &ExpectedError{Category: "ErrSyntax"}},
			obs:  CaseObservation{ErrCategory: "ErrType"},
			want: false,
		},
		{
			name: "query expected error",
			c:    Case{Kind: "query", Expected: &ExpectedError{Category: "ErrType"}},
			obs:  CaseObservation{ErrCategory: "ErrType"},
			want: true,
		},
		{
			name: "constraint kind checked",
			c:    Case{Kind: "exec", Expected: &ExpectedError{Category: "ErrConstraint", ConstraintKind: "ConstraintUnique"}},
			obs:  CaseObservation{ErrCategory: "ErrConstraint", ConstraintKind: "ConstraintNotNull"},
			want: false,
		},
		{
			name: "constraint kind matches",
			c:    Case{Kind: "exec", Expected: &ExpectedError{Category: "ErrConstraint", ConstraintKind: "ConstraintUnique"}},
			obs:  CaseObservation{ErrCategory: "ErrConstraint", ConstraintKind: "ConstraintUnique"},
			want: true,
		},
		{
			name: "columns mismatch",
			c:    Case{Kind: "query", HasRows: true, Columns: []ColumnSpec{{"a", "INTEGER"}}, Rows: [][]Value{}},
			obs:  CaseObservation{Columns: []ColumnSpec{{"a", "TEXT"}}},
			want: false,
		},
		{
			name: "columns missing observation",
			c:    Case{Kind: "query", HasRows: true, Columns: []ColumnSpec{{"a", "INTEGER"}}, Rows: [][]Value{}},
			obs:  CaseObservation{},
			want: false,
		},
		{
			name: "rows any needs at least one row",
			c:    Case{Kind: "query", HasRows: true, AnyRows: true},
			obs:  CaseObservation{Rows: nil},
			want: false,
		},
		{
			name: "rows any with rows",
			c:    Case{Kind: "query", HasRows: true, AnyRows: true},
			obs:  CaseObservation{Rows: [][]Value{{TextValue("plan line")}}},
			want: true,
		},
		{
			name: "affected mismatch",
			c:    Case{Kind: "exec", Affected: &affected},
			obs:  CaseObservation{Affected: 1, HasAffected: true},
			want: false,
		},
		{
			name: "affected matches",
			c:    Case{Kind: "exec", Affected: &affected},
			obs:  CaseObservation{Affected: 2, HasAffected: true},
			want: true,
		},
		{
			name: "affected not observed",
			c:    Case{Kind: "exec", Affected: &affected},
			obs:  CaseObservation{},
			want: false,
		},
		{
			name: "state mismatch",
			c:    Case{Kind: "exec", Affected: &affected, State: "aborted"},
			obs:  CaseObservation{Affected: 2, HasAffected: true, State: "idle"},
			want: false,
		},
		{
			name: "unexpected error",
			c:    Case{Kind: "exec", Affected: &affected},
			obs:  CaseObservation{ErrCategory: "ErrIO"},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diff := CompareCase(tc.c, tc.obs)
			if tc.want && diff != "" {
				t.Errorf("expected match, got difference: %s", diff)
			}
			if !tc.want && diff == "" {
				t.Errorf("expected a difference, got none")
			}
		})
	}
}
