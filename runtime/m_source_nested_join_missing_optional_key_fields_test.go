package runtime

import "testing"

func TestMSourceNestedJoinMissingAndExplicitNullKeysWithUseNull(t *testing.T) {
	source := `let
		left = Table.FromRecords(
			{[id = 1], [id = 2, key = null], [id = 3, key = 5]},
			{"id", "key"},
			MissingField.UseNull
		),
		right = Table.FromRecords({
			[key = null, label = "null-key"],
			[key = 5, label = "five"]
		}),
		joined = Table.NestedJoin(left, {"key"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		counted = Table.AddColumn(joined, "matchCount", each Table.RowCount([matches])),
		expanded = Table.ExpandTableColumn(counted, "matches", {"label"}, {"label"})
	in
		Table.ToRows(Table.SelectColumns(expanded, {"id", "matchCount", "label"}))`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, 1, "null-key"}, {2, 1, "null-key"}, {3, 1, "five"}}`
	if got := value.String(); got != want {
		t.Fatalf("missing/explicit-null NestedJoin result=%s, want %s", got, want)
	}
}

