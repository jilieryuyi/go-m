package runtime

import "testing"

func TestMSourceTableJoinSupportsEveryJoinKind(t *testing.T) {
	tests := []struct {
		name string
		kind string
		wantRows int
		wantColumns []string
		wantLeft []string
		wantRight []string
	}{
		{name: "inner", kind: "JoinKind.Inner", wantRows: 1, wantColumns: []string{"leftKey", "rightKey"}, wantLeft: []string{"2"}, wantRight: []string{"2"}},
		{name: "left outer", kind: "JoinKind.LeftOuter", wantRows: 2, wantColumns: []string{"leftKey", "rightKey"}, wantLeft: []string{"1", "2"}, wantRight: []string{"<null>", "2"}},
		{name: "right outer", kind: "JoinKind.RightOuter", wantRows: 2, wantColumns: []string{"leftKey", "rightKey"}, wantLeft: []string{"2", "<null>"}, wantRight: []string{"2", "3"}},
		{name: "full outer", kind: "JoinKind.FullOuter", wantRows: 3, wantColumns: []string{"leftKey", "rightKey"}, wantLeft: []string{"1", "2", "<null>"}, wantRight: []string{"<null>", "2", "3"}},
		{name: "left anti", kind: "JoinKind.LeftAnti", wantRows: 1, wantColumns: []string{"leftKey"}, wantLeft: []string{"1"}},
		{name: "right anti", kind: "JoinKind.RightAnti", wantRows: 1, wantColumns: []string{"rightKey"}, wantRight: []string{"3"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `Table.Join(
				Table.FromRows({{1}, {2}}, {"leftKey"}),
				"leftKey",
				Table.FromRows({{2}, {3}}, {"rightKey"}),
				"rightKey",
				` + test.kind + `
			)`
			value := evalWithStandardLibrary(t, source)
			result, ok := value.Table()
			if !ok {
				t.Fatalf("Table.Join returned %v, want table", value.Kind())
			}
			if got := result.RowCount(); got != test.wantRows {
				t.Fatalf("row count=%d, want %d", got, test.wantRows)
			}
			gotColumns := result.ColumnNames()
			if len(gotColumns) != len(test.wantColumns) {
				t.Fatalf("columns=%v, want %v", gotColumns, test.wantColumns)
			}
			for i := range gotColumns {
				if gotColumns[i] != test.wantColumns[i] {
					t.Fatalf("columns=%v, want %v", gotColumns, test.wantColumns)
				}
			}

			readSide := func(row Value, name string) string {
				field, found, err := row.FieldWithContext(name, NewEvaluationContext())
				if err != nil {
					t.Fatalf("read %s: %v", name, err)
				}
				if !found {
					return "<missing>"
				}
				if field.Kind() == KindNull {
					return "<null>"
				}
				return field.String()
			}
			var gotLeft, gotRight []string
			for _, row := range result.rows {
				if len(test.wantColumns) == 2 || test.wantColumns[0] == "leftKey" {
					gotLeft = append(gotLeft, readSide(row, "leftKey"))
				}
				if len(test.wantColumns) == 2 || test.wantColumns[0] == "rightKey" {
					gotRight = append(gotRight, readSide(row, "rightKey"))
				}
			}
			if len(gotLeft) != len(test.wantLeft) {
				t.Fatalf("left values=%v, want %v", gotLeft, test.wantLeft)
			}
			for i := range gotLeft {
				if gotLeft[i] != test.wantLeft[i] {
					t.Fatalf("left values=%v, want %v", gotLeft, test.wantLeft)
				}
			}
			if len(gotRight) != len(test.wantRight) {
				t.Fatalf("right values=%v, want %v", gotRight, test.wantRight)
			}
			for i := range gotRight {
				if gotRight[i] != test.wantRight[i] {
					t.Fatalf("right values=%v, want %v", gotRight, test.wantRight)
				}
			}
		})
	}
}

func TestMSourceTableJoinTreatsNullKeysAsEqual(t *testing.T) {
	source := `let
		left = Table.FromRows({{null}, {1}}, {"key"}),
		right = Table.FromRows({{null, "null-match"}, {2, "other"}}, {"otherKey", "value"}),
		flat = Table.Join(left, "key", right, "otherKey", JoinKind.Inner),
		nested = Table.NestedJoin(left, "key", right, "otherKey", "matches", JoinKind.Inner),
		expanded = Table.ExpandTableColumn(nested, "matches", {"value"})
	in
		{Table.ToRows(flat), Table.ToRows(expanded)}`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{{null, "null-match"}}, {{null, "null-match"}}}`
	if got != want {
		t.Fatalf("null-key join result=%s, want %s", got, want)
	}
}

func TestMSourceTableJoinCompositeKeysMatchNullComponents(t *testing.T) {
	source := `let
		left = Table.FromRows({{null, "east"}, {null, "west"}}, {"key", "region"}),
		right = Table.FromRows({{null, "east", "matched"}, {null, "north", "other"}}, {"otherKey", "zone", "value"}),
		flat = Table.Join(left, {"key", "region"}, right, {"otherKey", "zone"}, JoinKind.Inner),
		nested = Table.NestedJoin(left, {"key", "region"}, right, {"otherKey", "zone"}, "matches", JoinKind.Inner),
		expanded = Table.ExpandTableColumn(nested, "matches", {"value"})
	in
		{Table.ToRows(flat), Table.ToRows(expanded)}`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{{null, "east", null, "east", "matched"}}, {{null, "east", "matched"}}}`
	if got != want {
		t.Fatalf("composite NULL-key join result=%s, want %s", got, want)
	}
}

// P7-916: duplicate join keys must produce the complete stable Cartesian
// match set. Left-side input order and right-side match order are observable.
func TestMSourceTableJoinPreservesDuplicateKeyMultiplicityAndOrder(t *testing.T) {
	tests := []struct {
		name string
		kind string
		want [][]string
	}{
		{
			name: "inner",
			kind: "JoinKind.Inner",
			want: [][]string{
				{"1", "L1", "1", "R1"},
				{"1", "L1", "1", "R2"},
				{"1", "L2", "1", "R1"},
				{"1", "L2", "1", "R2"},
			},
		},
		{
			name: "left outer",
			kind: "JoinKind.LeftOuter",
			want: [][]string{
				{"1", "L1", "1", "R1"},
				{"1", "L1", "1", "R2"},
				{"1", "L2", "1", "R1"},
				{"1", "L2", "1", "R2"},
				{"2", "L3", "<null>", "<null>"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `let
				left = Table.FromRows({{1, "L1"}, {1, "L2"}, {2, "L3"}}, {"key", "leftValue"}),
				right = Table.FromRows({{1, "R1"}, {1, "R2"}, {3, "R3"}}, {"otherKey", "rightValue"})
			in
				Table.Join(left, "key", right, "otherKey", ` + test.kind + `)`
			value := evalWithStandardLibrary(t, source)
			result, ok := value.Table()
			if !ok {
				t.Fatalf("Table.Join returned %v, want table", value.Kind())
			}
			if len(result.rows) != len(test.want) {
				t.Fatalf("row count=%d, want %d", len(result.rows), len(test.want))
			}
			columns := []string{"key", "leftValue", "otherKey", "rightValue"}
			for rowIndex, row := range result.rows {
				for columnIndex, column := range columns {
					got, found, err := row.FieldWithContext(column, NewEvaluationContext())
					if err != nil {
						t.Fatalf("row %d field %q: %v", rowIndex, column, err)
					}
					if !found {
						t.Fatalf("row %d missing field %q", rowIndex, column)
					}
					gotText := got.String()
					if got.Kind() == KindNull {
						gotText = "<null>"
					}
					if gotText != test.want[rowIndex][columnIndex] {
						t.Fatalf("row %d field %q=%q, want %q", rowIndex, column, gotText, test.want[rowIndex][columnIndex])
					}
				}
			}
		})
	}
}

// P7-917: NestedJoin must retain duplicate matches in stable order, and
// expansion must preserve unmatched left rows for a left-outer join.
func TestMSourceTableNestedJoinPreservesDuplicateMatchesAndOrder(t *testing.T) {
	source := `let
		left = Table.FromRows({{1, "L1"}, {1, "L2"}, {2, "L3"}}, {"key", "leftValue"}),
		right = Table.FromRows({{1, "R1"}, {1, "R2"}, {3, "R3"}}, {"otherKey", "rightValue"}),
		nested = Table.NestedJoin(left, "key", right, "otherKey", "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(nested, "matches", {"rightValue"})
	in
		Table.ToRows(expanded)`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "L1", "R1"}, {1, "L1", "R2"}, {1, "L2", "R1"}, {1, "L2", "R2"}, {2, "L3", null}}`
	if got != want {
		t.Fatalf("NestedJoin + ExpandTableColumn result=%s, want %s", got, want)
	}
}

// P7-918: duplicate-key cardinality must be correct for every JoinKind,
// including both anti joins and the unmatched side of outer joins.
func TestMSourceTableJoinDuplicateKeysAcrossAllJoinKinds(t *testing.T) {
	source := `let
		left = Table.FromRows({{1, "L1"}, {1, "L2"}, {2, "L3"}}, {"key", "leftValue"}),
		right = Table.FromRows({{1, "R1"}, {1, "R2"}, {3, "R3"}}, {"otherKey", "rightValue"})
	in
		{
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.Inner)),
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.LeftOuter)),
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.RightOuter)),
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.FullOuter)),
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.LeftAnti)),
			Table.ToRows(Table.Join(left, "key", right, "otherKey", JoinKind.RightAnti))
		}`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{{1, "L1", 1, "R1"}, {1, "L1", 1, "R2"}, {1, "L2", 1, "R1"}, {1, "L2", 1, "R2"}}, {{1, "L1", 1, "R1"}, {1, "L1", 1, "R2"}, {1, "L2", 1, "R1"}, {1, "L2", 1, "R2"}, {2, "L3", null, null}}, {{1, "L1", 1, "R1"}, {1, "L1", 1, "R2"}, {1, "L2", 1, "R1"}, {1, "L2", 1, "R2"}, {null, null, 3, "R3"}}, {{1, "L1", 1, "R1"}, {1, "L1", 1, "R2"}, {1, "L2", 1, "R1"}, {1, "L2", 1, "R2"}, {2, "L3", null, null}, {null, null, 3, "R3"}}, {{2, "L3"}}, {{3, "R3"}}}`
	if got != want {
		t.Fatalf("duplicate-key JoinKind results=%s, want %s", got, want)
	}
}

// P7-921: composite join keys compare components positionally and preserve
// the complete stable Cartesian match set for duplicate composite keys.
func TestMSourceTableJoinCompositeKeysPreserveMultiplicityAndOrder(t *testing.T) {
	source := `let
		left = Table.FromRows({{1, "east", "L1"}, {1, "east", "L2"}, {1, "west", "L3"}, {2, "east", "L4"}}, {"id", "region", "leftValue"}),
		right = Table.FromRows({{"east", 1, "R1"}, {"east", 1, "R2"}, {"west", 1, "R3"}, {"north", 1, "R4"}}, {"zone", "otherId", "rightValue"}),
		joined = Table.Join(left, {"id", "region"}, right, {"otherId", "zone"}, JoinKind.Inner)
	in
		Table.ToRows(joined)`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "east", "L1", "east", 1, "R1"}, {1, "east", "L1", "east", 1, "R2"}, {1, "east", "L2", "east", 1, "R1"}, {1, "east", "L2", "east", 1, "R2"}, {1, "west", "L3", "west", 1, "R3"}}`
	if got != want {
		t.Fatalf("composite-key duplicate join=%s, want %s", got, want)
	}
}

// P7-921: a composite key is an ordered tuple; swapping the key-column
// sequence must not silently turn a positional mismatch into a match.
func TestMSourceTableJoinCompositeKeyComponentOrderMatters(t *testing.T) {
	source := `let
		left = Table.FromRows({{1, "east"}}, {"id", "region"}),
		right = Table.FromRows({{"east", 1}}, {"zone", "otherId"}),
		ordered = Table.Join(left, {"id", "region"}, right, {"otherId", "zone"}, JoinKind.Inner),
		reversed = Table.Join(left, {"region", "id"}, right, {"otherId", "zone"}, JoinKind.Inner)
	in
		{Table.ToRows(ordered), Table.ToRows(reversed)}`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{{1, "east", "east", 1}}, {}}`
	if got != want {
		t.Fatalf("composite key component order result=%s, want %s", got, want)
	}
}
