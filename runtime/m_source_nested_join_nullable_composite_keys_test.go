package runtime

import "testing"

func TestMSourceNestedJoinNullableCompositeKeysAcrossTwoLevels(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, keyA = null, keyB = 10],
			[id = 2, keyA = 2, keyB = null],
			[id = 3, keyA = null, keyB = null],
			[id = 4, keyA = 9, keyB = 9]
		}),
		orders = Table.FromRecords({
			[orderId = 101, customerA = null, customerB = 10, amount = 5],
			[orderId = 102, customerA = 2, customerB = null, amount = 7],
			[orderId = 103, customerA = null, customerB = null, amount = 11],
			[orderId = 104, customerA = 2, customerB = 10, amount = 13]
		}),
		flags = Table.FromRecords({
			[customerId = 1, flag = "review"],
			[customerId = 2, flag = "approved"],
			[customerId = 3, flag = "hold"]
		}),
		withOrders = Table.NestedJoin(
			customers, {"keyA", "keyB"},
			orders, {"customerA", "customerB"},
			"orders", JoinKind.LeftOuter
		),
		withFlags = Table.NestedJoin(
			withOrders, {"id"},
			flags, {"customerId"},
			"flags", JoinKind.LeftOuter
		),
		orderCounts = Table.AddColumn(withFlags, "orderCount", each Table.RowCount([orders])),
		orderExpanded = Table.ExpandTableColumn(orderCounts, "orders", {"orderId", "amount"}, {"orderId", "amount"}),
		flagExpanded = Table.ExpandTableColumn(orderExpanded, "flags", {"flag"}, {"flag"})
	in
		Table.ToRows(Table.SelectColumns(flagExpanded, {"id", "orderId", "amount", "flag"}))`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, 101, 5, "review"}, {2, 102, 7, "approved"}, {3, 103, 11, "hold"}, {4, null, null, null}}`
	if got := value.String(); got != want {
		t.Fatalf("nullable composite NestedJoin pipeline=%s, want %s", got, want)
	}
}

func TestMSourceNestedJoinCompositeKeysKeepNullComponentsDistinctByPosition(t *testing.T) {
	source := `let
		left = Table.FromRecords({
			[id = 1, a = null, b = 1],
			[id = 2, a = 1, b = null],
			[id = 3, a = null, b = 1]
		}),
		right = Table.FromRecords({
			[x = null, y = 1, label = "null-first"],
			[x = 1, y = null, label = "null-second"]
		}),
		joined = Table.NestedJoin(left, {"a", "b"}, right, {"x", "y"}, "matches", JoinKind.LeftOuter),
		counted = Table.AddColumn(joined, "matchCount", each Table.RowCount([matches]))
	in
		Table.ToRows(Table.SelectColumns(counted, {"id", "matchCount"}))`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, 1}, {2, 1}, {3, 1}}`
	if got := value.String(); got != want {
		t.Fatalf("nullable composite key position result=%s, want %s", got, want)
	}
}
