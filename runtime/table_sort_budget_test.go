package runtime

import (
	"errors"
	"testing"
)

func newSortTestTable(t *testing.T) *Table {
	t.Helper()
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	return table
}

func TestTableSortChargesCallerByteBudget(t *testing.T) {
	table := newSortTestTable(t)

	ctx := NewEvaluationContextWithLimits(nil, 100, 1)
	_, err := table.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("SortBy error = %v, want byte budget limit", err)
	}
	if ctx.BytesConsumed() == 0 {
		t.Fatal("SortBy did not charge its allocation budget")
	}
}

func TestTableSortUsesCallerRowBudgetForOutput(t *testing.T) {
	table := newSortTestTable(t)

	ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	_, err = table.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("SortBy error = %v, want row budget limit", err)
	}
}
