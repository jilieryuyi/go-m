package runtime

import "testing"

func TestStandardLibraryTableSortMultipleColumns(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 2, region = "South", label = "b"],
			[id = 1, region = "North", label = "z"],
			[id = 3, region = "North", label = "a"],
			[id = 4, region = "South", label = "a"]
		}),
		{{"region", Order.Ascending}, {"id", Order.Descending}}
	))`
	want := `{[id = 3, region = "North", label = "a"], [id = 1, region = "North", label = "z"], [id = 4, region = "South", label = "a"], [id = 2, region = "South", label = "b"]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("Table.Sort = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableSortDescendingAndStableTies(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 1, rank = 2, label = "first"],
			[id = 2, rank = 1, label = "middle"],
			[id = 3, rank = 2, label = "second"]
		}),
		{{"rank", Order.Descending}}
	))`
	want := `{[id = 1, rank = 2, label = "first"], [id = 3, rank = 2, label = "second"], [id = 2, rank = 1, label = "middle"]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("Table.Sort stable descending = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableSortRejectsInvalidCriteria(t *testing.T) {
	for _, source := range []string{
		`Table.Sort(Table.FromRecords({[id = 1]}), {})`,
		`Table.Sort(Table.FromRecords({[id = 1]}), {{"id", 9}})`,
		`Table.Sort(Table.FromRecords({[id = 1]}), {{"missing", Order.Ascending}})`,
		`Table.Sort(Table.FromRecords({[id = 1]}), {{"id", Order.Ascending}, {"id", Order.Descending}})`,
	} {
		if _, err := evalWithStandardLibraryResult(source); err == nil {
			t.Errorf("expected Table.Sort error for %s", source)
		}
	}
}
