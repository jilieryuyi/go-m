package runtime

import "testing"

func TestMSourceNestedJoinAndExpandPreservesUnmatchedAndEmptySemantics(t *testing.T) {
	tests := []struct {
		name string
		rightExpr string
		want string
		wantNestedRows string
	}{
		{
			name: "one match and one unmatched left row",
			rightExpr: `Table.FromRecords({[key = 1, value = "hit"]})`,
			want: `{{1, "hit"}}`,
			wantNestedRows: `{1, 0}`,
		},
		{
			name: "empty right input",
			rightExpr: `Table.FromRows({}, {"key", "value"})`,
			want: `{}`,
			wantNestedRows: `{0, 0}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `let
				left = Table.FromRecords({[id = 1], [id = 2]}),
				right = ` + test.rightExpr + `,
				joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
				expanded = Table.ExpandTableColumn(joined, "matches", {"value"}, {"rightValue"}),
				unmatchedCount = Table.RowCount(joined{1}[matches])
			in
				{Table.ToRows(expanded), {Table.RowCount(joined{0}[matches]), unmatchedCount}}`
			value := evalWithStandardLibrary(t, source)
			want := "{" + test.want + ", " + test.wantNestedRows + "}"
			if got := value.String(); got != want {
				t.Fatalf("M NestedJoin/Expand result=%s, want %s", got, want)
			}
		})
	}
}

func TestMSourceNestedJoinRepeatedNestedTableEnumeration(t *testing.T) {
	source := `let
		joined = Table.NestedJoin(
			Table.FromRecords({[key = 1]}),
			{"key"},
			Table.FromRecords({[other = 1, seq = "first"], [other = 1, seq = "second"]}),
			{"other"},
			"matches",
			JoinKind.LeftOuter
		),
		matches = joined{0}[matches],
		first = Table.ToRecords(matches),
		second = Table.ToRecords(matches)
	in
		{
			{first{0}[seq], first{1}[seq]},
			{second{0}[seq], second{1}[seq]}
		}`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"first", "second"}, {"first", "second"}}`; got != want {
		t.Fatalf("repeated nested enumeration=%s, want %s", got, want)
	}
}
