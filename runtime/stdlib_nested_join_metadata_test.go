package runtime

import "testing"

func TestNestedJoinMetadataSurvivesDuplicateAndRepeatedEnumeration(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "duplicate nested rows retain their own source metadata",
			source: `let
				joined = Table.NestedJoin(
					Table.FromRows({{1}}, {"K"}),
					{"K"},
					Table.FromRows({
						{1, Value.ReplaceMetadata("first", [Origin = "first"])},
						{1, Value.ReplaceMetadata("second", [Origin = "second"])}
					}, {"K2", "Payload"}),
					{"K2"},
					"Matches",
					JoinKind.LeftOuter
				),
				matches = joined{0}[Matches],
				rows = Table.ToRecords(matches)
			in
				{Value.Metadata(rows{0}[Payload]), Value.Metadata(rows{1}[Payload])}`,
			want: `{[Origin = "first"], [Origin = "second"]}`,
		},
		{
			name: "independent nested-table traversals preserve metadata",
			source: `let
				joined = Table.NestedJoin(
					Table.FromRows({{1}}, {"K"}),
					{"K"},
					Table.FromRows({
						{1, Value.ReplaceMetadata("first", [Origin = "first"])},
						{1, Value.ReplaceMetadata("second", [Origin = "second"])}
					}, {"K2", "Payload"}),
					{"K2"},
					"Matches",
					JoinKind.LeftOuter
				),
				matches = joined{0}[Matches],
				firstRows = Table.ToRecords(matches),
				secondRows = Table.ToRecords(matches)
			in
				{Value.Metadata(firstRows{1}[Payload]), Value.Metadata(secondRows{0}[Payload])}`,
			want: `{[Origin = "second"], [Origin = "first"]}`,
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
