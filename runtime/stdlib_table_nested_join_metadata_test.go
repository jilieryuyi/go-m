package runtime

import "testing"

func TestMetadataScopeAcrossNestedJoinUnmatchedAndDuplicateRows(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "unmatched NestedJoin produces an empty nested table",
			source: `Table.RowCount(Table.ToRecords(Table.NestedJoin(Table.FromRows({{2}}, {"K"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("right", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", "Matches")){0}.Matches)`,
			want: `0`,
		},
		{
			name: "duplicate NestedJoin matches retain each right payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1}}, {"K"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("first", [Origin = "first"])}, {1, Value.ReplaceMetadata("second", [Origin = "second"])}}, {"K2", "B"}), "K2", "Matches")){0}.Matches){1}.B)`,
			want: `[Origin = "second"]`,
		},
		{
			name: "nested table value does not inherit source table metadata",
			source: `Value.Metadata(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1}}, {"K"}), "K", Table.FromRows({{1, "right"}}, {"K2", "B"}), "K2", "Matches")){0}.Matches)`,
			want: `[]`,
		},
		{
			name: "NestedJoin output does not inherit left table container metadata",
			source: `Value.Metadata(Table.NestedJoin(Value.ReplaceMetadata(Table.FromRows({{1}}, {"K"}), [Origin = "left-table"]), "K", Table.FromRows({{1}}, {"K2"}), "K2", "Matches"))`,
			want: `[]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
		})
	}
}
