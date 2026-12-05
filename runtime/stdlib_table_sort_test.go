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
	table, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	cases := []struct {
		name string
		criteria Value
	}{
		{name: "empty", criteria: ListValue()},
		{name: "invalid order", criteria: ListValue(ListValue(TextValue("id"), NumberFromInt64(9)))},
		{name: "unknown column", criteria: ListValue(ListValue(TextValue("missing"), NumberFromInt64(0)))},
		{name: "duplicate column", criteria: ListValue(ListValue(TextValue("id"), NumberFromInt64(0)), ListValue(TextValue("id"), NumberFromInt64(1)))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tableSort([]Value{TableValue(table), tc.criteria}, NewEvaluationContext()); err == nil {
				t.Fatal("expected Table.Sort criteria error")
			}
		})
	}
}
