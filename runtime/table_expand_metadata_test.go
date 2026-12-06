package runtime

import "testing"

func TestExpandColumnsPreserveCellMetadata(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "ExpandTableColumn preserves nested payload metadata",
			source: `let
				joined = Table.NestedJoin(
					Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "outer-key"])}}, {"K"}),
					"K",
					Table.FromRows({
						{1, Value.ReplaceMetadata("first", [Origin = "first"])},
						{1, Value.ReplaceMetadata("second", [Origin = "second"])}
					}, {"K2", "Payload"}),
					"K2",
					"Matches"
				),
				expanded = Table.ExpandTableColumn(joined, "Matches", {"Payload"}),
				rows = Table.ToRecords(expanded)
			in
				{
					Value.Metadata(rows{0}[K]),
					Value.Metadata(rows{0}[Payload]),
					Value.Metadata(rows{1}[Payload])
				}`,
			want: `{[Origin = "outer-key"], [Origin = "first"], [Origin = "second"]}`,
		},
		{
			name: "ExpandRecordColumn preserves selected field and sibling metadata",
			source: `let
				source = Table.FromRows({
					{
						Value.ReplaceMetadata("sibling", [Origin = "sibling"]),
						Value.ReplaceMetadata(
							[A = Value.ReplaceMetadata("expanded", [Origin = "record-field"])],
							[Origin = "record-container"]
						)
					}
				}, {"Sibling", "Details"}),
				expanded = Table.ExpandRecordColumn(source, "Details", {"A"}),
				row = Table.ToRecords(expanded){0}
			in
				{Value.Metadata(row[Sibling]), Value.Metadata(row[A])}`,
			want: `{[Origin = "sibling"], [Origin = "record-field"]}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source).String()
			if got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
		})
	}
}
