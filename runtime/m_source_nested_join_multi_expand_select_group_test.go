package runtime

import "testing"

func TestMSourceNestedJoinMultiExpandSelectFilterGroupPipeline(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, region = "North", ignored = "customer-a"],
			[id = 2, region = "South", ignored = "customer-b"]
		}),
		orders = Table.FromRecords({
			[customerId = 1, amount = 10, orderLabel = "small"],
			[customerId = 1, amount = 20, orderLabel = "large"],
			[customerId = 2, amount = 5, orderLabel = "small"]
		}),
		tags = Table.FromRecords({
			[customerId = 1, tag = "A"],
			[customerId = 1, tag = "B"],
			[customerId = 2, tag = "C"]
		}),
		withOrders = Table.NestedJoin(customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.LeftOuter),
		withTags = Table.NestedJoin(withOrders, {"id"}, tags, {"customerId"}, "tags", JoinKind.LeftOuter),
		ordersExpanded = Table.ExpandTableColumn(withTags, "orders", {"amount", "orderLabel"}, {"amount", "orderLabel"}),
		tagsExpanded = Table.ExpandTableColumn(ordersExpanded, "tags", {"tag"}, {"tag"}),
		projected = Table.SelectColumns(tagsExpanded, {"region", "amount", "orderLabel", "tag"}),
		filtered = Table.SelectRows(projected, each [amount] > 10),
		grouped = Table.Group(filtered, {"region"}, {
			{"rowCount", each Table.RowCount(_)}
		})
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", 2}}`; got != want {
		t.Fatalf("multi NestedJoin/Expand/Select/Filter/Group result=%s, want %s", got, want)
	}
}

func TestMSourceNestedJoinMultiExpandPreservesCrossProductAndStableOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1]}),
		leftMatches = Table.FromRecords({[key = 1, value = "L1"], [key = 1, value = "L2"]}),
		rightMatches = Table.FromRecords({[key = 1, value = "R1"], [key = 1, value = "R2"]}),
		firstJoin = Table.NestedJoin(base, {"id"}, leftMatches, {"key"}, "leftRows", JoinKind.LeftOuter),
		secondJoin = Table.NestedJoin(firstJoin, {"id"}, rightMatches, {"key"}, "rightRows", JoinKind.LeftOuter),
		firstExpand = Table.ExpandTableColumn(secondJoin, "leftRows", {"value"}, {"leftValue"}),
		secondExpand = Table.ExpandTableColumn(firstExpand, "rightRows", {"value"}, {"rightValue"})
	in
		Table.ToRows(secondExpand)`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, "L1", "R1"}, {1, "L1", "R2"}, {1, "L2", "R1"}, {1, "L2", "R2"}}`
	if got := value.String(); got != want {
		t.Fatalf("multi NestedJoin expansion result=%s, want %s", got, want)
	}
}
