package runtime

import "testing"

func TestTableMembershipEmptySetDoesNotOpenLazySource(t *testing.T) {
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	any, err := tableContainsAny([]Value{TableValue(table), ListValue()}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.ContainsAny with empty records: %v", err)
	}
	if value, ok := any.Logical(); !ok || value {
		t.Fatalf("Table.ContainsAny(empty) = %v; want false", any)
	}

	all, err := tableContainsAll([]Value{TableValue(table), ListValue()}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.ContainsAll with empty records: %v", err)
	}
	if value, ok := all.Logical(); !ok || !value {
		t.Fatalf("Table.ContainsAll(empty) = %v; want true", all)
	}

	if factoryCalls != 0 {
		t.Fatalf("lazy table iterator factory called %d times; want 0", factoryCalls)
	}
}
