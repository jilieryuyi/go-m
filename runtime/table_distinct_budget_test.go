package runtime

import (
	"errors"
	"testing"
)

func TestTableDistinctUsesCallerRowBudgetForOutput(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	_, err = table.Distinct(ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Distinct error = %v, want caller row-budget limit", err)
	}
}

func TestTableDistinctPreservesFirstSeenOrder(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("Distinct rows = %d, want 2", len(rows)) }
	first, _, err := rows[0].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, _, err := rows[1].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if first.String() != "2" || second.String() != "1" {
		t.Fatalf("Distinct order = [%s, %s], want [2, 1]", first, second)
	}
}


func TestTableDistinctRollsBackTemporaryWorkingSetAndCanRetry(t *testing.T) {
	keyCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(7), nil
		})},
	})
	source := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, err := source.Distinct(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Distinct error = %v; want transient key error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed Distinct = %d; want 0 temporary bytes", got)
	}

	result, err := source.Distinct(ctx)
	if err != nil { t.Fatalf("same-context Distinct retry: %v", err) }
	if result.RowCount() != 1 { t.Fatalf("Distinct rows = %d; want 1", result.RowCount()) }
	if keyCalls != 2 { t.Fatalf("lazy key evaluations = %d; want 2", keyCalls) }
}

func TestTableDistinctReleasesTemporaryInputSnapshotAfterSuccess(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.Distinct(ctx)
	if err != nil { t.Fatal(err) }
	assertOnlyOutputTableBudget(t, ctx, source, result, "Distinct")
}
