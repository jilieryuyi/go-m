package runtime

import (
	"errors"
	"reflect"
	"testing"
)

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

func TestMSourceThreeStageNestedJoinPipeline(t *testing.T) {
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
			[id = 10, supplierId = 100],
			[id = 20, supplierId = 200]
		}),
		suppliers = Table.FromRecords({
			[id = 100, supplier = "Acme"],
			[id = 200, supplier = "Tools"]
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
			orderProducts, "product", {"supplierId"}, {"supplierId"}
		),
		productSuppliers = Table.NestedJoin(
			expandedProducts, {"supplierId"}, suppliers, {"id"}, "supplierInfo", JoinKind.LeftOuter
		),
		expandedSuppliers = Table.ExpandTableColumn(
			productSuppliers, "supplierInfo", {"supplier"}, {"supplier"}
		),
		positive = Table.SelectRows(expandedSuppliers, each [quantity] > 1),
		grouped = Table.Group(
			positive,
			{"region", "supplier"},
			{{"orderCount", each Table.RowCount(_) }}
		)
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", "Acme", 1}, {"South", "Acme", 1}}`; got != want {
		t.Fatalf("three-stage NestedJoin pipeline result=%s, want %s", got, want)
	}
}

func TestMSourceMixedJoinKindsComposeWithExpandFilterAndGroup(t *testing.T) {
	source := `let
		customers = Table.FromRecords({[id = 1, region = "North"], [id = 2, region = "South"]}),
		orders = Table.FromRecords({
			[customerId = 1, productId = 10, quantity = 2],
			[customerId = 1, productId = 99, quantity = 8],
			[customerId = 2, productId = 20, quantity = 3]
		}),
		products = Table.FromRecords({[id = 10, category = "Book"], [id = 20, category = "Tool"]}),
		leftJoined = Table.NestedJoin(customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.LeftOuter),
		expandedOrders = Table.ExpandTableColumn(leftJoined, "orders", {"productId", "quantity"}, {"productId", "quantity"}),
		innerJoined = Table.NestedJoin(expandedOrders, {"productId"}, products, {"id"}, "product", JoinKind.Inner),
		expandedProducts = Table.ExpandTableColumn(innerJoined, "product", {"category"}, {"category"}),
		positive = Table.SelectRows(expandedProducts, each [quantity] > 1),
		grouped = Table.Group(positive, {"region", "category"}, {{"total", each List.Sum([quantity])}})
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", "Book", 2}, {"South", "Tool", 3}}`; got != want {
		t.Fatalf("mixed Join pipeline result=%s, want %s", got, want)
	}
}

func TestMSourceJoinSortDistinctGroupPipeline(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, region = "North"],
			[id = 2, region = "South"]
		}),
		orders = Table.FromRecords({
			[customerId = 1, orderId = 10, category = "Book", amount = 5],
			[customerId = 1, orderId = 10, category = "Book", amount = 5],
			[customerId = 1, orderId = 11, category = "Tool", amount = 8],
			[customerId = 2, orderId = 12, category = "Book", amount = 3]
		}),
		nested = Table.NestedJoin(customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.Inner),
		expanded = Table.ExpandTableColumn(nested, "orders", {"orderId", "category", "amount"}, {"orderId", "category", "amount"}),
		sorted = Table.Sort(expanded, {{"region", Order.Ascending}, {"amount", Order.Descending}}),
		distinct = Table.Distinct(sorted),
		grouped = Table.Group(distinct, {"region"}, {{"total", each List.Sum([amount])}})
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", 13}, {"South", 3}}`; got != want {
		t.Fatalf("Join/Sort/Distinct/Group pipeline result=%s, want %s", got, want)
	}
}


// P10-3275 composes the complete NestedJoin -> ExpandTableColumn ->
// ExpandListColumn ownership chain. The nested-table cursor must release each
// published row before the list expansion advances, while the list cursor
// preserves every item from every matching nested row.
func TestMSourceNestedJoinExpandTableThenExpandListOwnershipPipeline(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, tags = {"a", "b"}],
			[key = 1, tags = {"c"}]
		}),
		nested = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expandedNested = Table.ExpandTableColumn(nested, "matches", {"tags"}, {"tags"}),
		expandedLists = Table.ExpandListColumn(expandedNested, "tags")
	in
		Table.ToRows(expandedLists)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{1, "a"}, {1, "b"}, {1, "c"}}`; got != want {
		t.Fatalf("NestedJoin/ExpandTableColumn/ExpandListColumn result=%s, want %s", got, want)
	}
}

// P10-3276 verifies that a byte-budget failure at the composed expansion
// boundary does not consume a NestedJoin match or skip list items. The retry
// uses a fresh evaluation context, matching the public retry contract.
func TestMSourceNestedJoinExpandTableThenExpandListBudgetRetry(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, tags = {"a", "b"}],
			[key = 1, tags = {"c"}]
		}),
		nested = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expandedNested = Table.ExpandTableColumn(nested, "matches", {"tags"}, {"tags"}),
		expandedLists = Table.ExpandListColumn(expandedNested, "tags")
	in
		expandedLists`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok || table == nil {
		t.Fatalf("expanded pipeline value=%v, want table", value)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 10, 0)
	if row, hasRow, nextErr := iterator.Next(limited); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next=(%v,%t,%v), want retryable byte-budget failure", row, hasRow, nextErr)
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	var got []string
	for {
		row, hasRow, nextErr := iterator.Next(ctx)
		if nextErr != nil {
			t.Fatalf("retry Next: %v", nextErr)
		}
		if !hasRow {
			break
		}
		got = append(got, row.String())
	}
	want := []string{`[id = 1, tags = "a"]`, `[id = 1, tags = "b"]`, `[id = 1, tags = "c"]`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("retried NestedJoin expansion rows=%v, want %v", got, want)
	}
}
