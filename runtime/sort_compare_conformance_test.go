package runtime

import "testing"

func TestListAndTableSortShareDefaultScalarOrdering(t *testing.T) {
	tests := []struct {
		name       string
		listSource string
		listWant   string
		tableSource string
		tableWant  string
	}{
		{
			name: "number with null",
			listSource: `List.Sort({3, null, -1, 2})`,
			listWant: `{null, -1, 2, 3}`,
			tableSource: `Table.ToRecords(Table.Sort(Table.FromRecords({[key = 3], [key = null], [key = -1], [key = 2]}), {{"key", Order.Ascending}}))`,
			tableWant: `{[key = null], [key = -1], [key = 2], [key = 3]}`,
		},
		{
			name: "logical",
			listSource: `List.Sort({true, false, true})`,
			listWant: `{false, true, true}`,
			tableSource: `Table.ToRecords(Table.Sort(Table.FromRecords({[key = true], [key = false], [key = true]}), {{"key", Order.Ascending}}))`,
			tableWant: `{[key = false], [key = true], [key = true]}`,
		},
		{
			name: "text",
			listSource: `List.Sort({"z", "A", "a"})`,
			listWant: `{"A", "a", "z"}`,
			tableSource: `Table.ToRecords(Table.Sort(Table.FromRecords({[key = "z"], [key = "A"], [key = "a"]}), {{"key", Order.Ascending}}))`,
			tableWant: `{[key = "A"], [key = "a"], [key = "z"]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.listSource).String(); got != test.listWant {
				t.Fatalf("List.Sort = %s, want %s", got, test.listWant)
			}
			if got := evalWithStandardLibrary(t, test.tableSource).String(); got != test.tableWant {
				t.Fatalf("Table.Sort = %s, want %s", got, test.tableWant)
			}
		})
	}
}
