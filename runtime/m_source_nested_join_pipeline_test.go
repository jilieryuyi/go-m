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

func TestMSourceChainedNestedJoinsExpandFilterAndGroup(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, region = "North"],
			[id = 2, region = "South"]
		}),
		orders = Table.FromRecords({
			[customerId = 1, productId = 10, quantity = 2],
			[customerId = 1, productId = 20, quantity = 1],
			[customerId = 2, productId = 10, quantity = 3]
		}),
		products = Table.FromRecords({
			[id = 10, category = "Book"],
			[id = 20, category = "Tool"]
		}),
		customerOrders = Table.NestedJoin(
			customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.LeftOuter
		),
		expandedOrders = Table.ExpandTableColumn(
			customerOrders, "orders", {"productId", "quantity"}, {"productId", "quantity"}
		),
		orderProducts = Table.NestedJoin(
			expandedOrders, {"productId"}, products, {"id"}, "product", JoinKind.LeftOuter
		),
		expandedProducts = Table.ExpandTableColumn(
			orderProducts, "product", {"category"}, {"category"}
		),
		positive = Table.SelectRows(expandedProducts, each [quantity] > 1),
		grouped = Table.Group(
			positive,
			{"region", "category"},
			{{"totalQuantity", each List.Sum([quantity])}}
		)
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", "Book", 2}, {"South", "Book", 3}}`; got != want {
		t.Fatalf("chained NestedJoin pipeline result=%s, want %s", got, want)
	}
}
