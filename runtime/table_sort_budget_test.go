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


func TestTableSortRollsBackTemporaryWorkingSetAndCanRetry(t *testing.T) {
	keyCalls := 0
	lazyRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(1), nil
		})},
	})
	source := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		lazyRow,
	}}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{}); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first SortBy error = %v; want transient key error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed SortBy = %d; want 0 temporary bytes", got)
	}

	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil { t.Fatalf("same-context SortBy retry: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("sorted rows = %d; want 2", result.RowCount()) }
	if keyCalls != 2 { t.Fatalf("lazy key evaluations = %d; want 2", keyCalls) }
}

func TestTableSortReleasesTemporaryInputSnapshotAfterSuccess(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil { t.Fatal(err) }
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild SortBy output budget: %v", err)
	}
	// SortBy retains a separate output row slice in addition to the table's
	// schema and row-slot accounting.
	if err := expected.consumeBytes(int64(result.RowCount()) * 24); err != nil {
		t.Fatalf("account expected SortBy output slice: %v", err)
	}
	want := expected.BytesConsumed() + blockingOperatorValidationBytes(t, source)
	if got := ctx.BytesConsumed(); got != want {
		t.Fatalf("SortBy retained bytes = %d; want output-only budget %d", got, want)
	}
}
