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


func TestMetadataScopeAcrossNestedJoinCompositeKeys(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "composite key match preserves nested payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", Value.ReplaceMetadata("matched", [Origin = "composite-right"])}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches){0}.B)`,
			want: `[Origin = "composite-right"]`,
		},
		{
			name: "partial composite key does not produce a false match",
			source: `Table.RowCount(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "west", "different"}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches)`,
			want: `0`,
		},
		{
			name: "duplicate composite matches preserve each payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", Value.ReplaceMetadata("first", [Origin = "first"])}, {1, "east", Value.ReplaceMetadata("second", [Origin = "second"])}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches){1}.B)`,
			want: `[Origin = "second"]`,
		},
		{
			name: "left input cell metadata remains on the outer row",
			source: `Value.Metadata(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, Value.ReplaceMetadata("east", [Origin = "left-key"])}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", "matched"}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Region)`,
			want: `[Origin = "left-key"]`,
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
