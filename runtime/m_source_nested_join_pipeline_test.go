package runtime

import "testing"

func TestMSourceNestedJoinExpandFilterGroupPipeline(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, region = "North"],
			[id = 2, region = "North"],
			[id = 3, region = "South"]
		}),
		orders = Table.FromRecords({
			[customerId = 1, amount = 10],
			[customerId = 1, amount = 11],
			[customerId = 2, amount = 0],
			[customerId = 3, amount = 5]
		}),
		nested = Table.NestedJoin(customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(nested, "orders", {"amount"}, {"amount"}),
		positive = Table.SelectRows(expanded, each [amount] > 0),
		grouped = Table.Group(positive, {"region"}, {{"orderCount", each Table.RowCount(_)}})
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", 2}, {"South", 1}}`; got != want {
		t.Fatalf("NestedJoin/Expand/Filter/Group result=%s, want %s", got, want)
	}
}
