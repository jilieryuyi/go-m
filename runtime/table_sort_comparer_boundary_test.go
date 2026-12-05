package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableSortComparerCancellationStopsSorting(t *testing.T) {
	table := newSortTestTable(t)
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "cancelingTableComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return NumberFromInt64(-1), nil
		},
	})
	_, err := table.SortBy(NewEvaluationContextWithContext(host), []SortCriterion{{Column: "key"}}, comparer)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Table.SortBy error = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("comparer calls = %d, want exactly 1 after cancellation", calls)
	}
}

func TestTableSortComparerReturningZeroPreservesInputOrder(t *testing.T) {
	first, err := RecordValue(
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "id", Value: TextValue("first")},
	)
	if err != nil { t.Fatal(err) }
	second, err := RecordValue(
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "id", Value: TextValue("second")},
	)
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name: "key"}, {Name: "id"}}, []Value{first, second})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name: "equalComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return NumberFromInt64(0), nil
		},
	})
	sorted, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer)
	if err != nil { t.Fatalf("Table.SortBy: %v", err) }
	rows := sorted.Rows()
	if len(rows) != 2 { t.Fatalf("row count = %d, want 2", len(rows)) }
	firstID, firstOK := rows[0].Field("id")
	if !firstOK { t.Fatal("first row missing id") }
	secondID, secondOK := rows[1].Field("id")
	if !secondOK { t.Fatal("second row missing id") }
	if firstID.String() != "first" || secondID.String() != "second" {
		t.Fatalf("zero comparer changed input order: %s, %s", firstID.String(), secondID.String())
	}
}
