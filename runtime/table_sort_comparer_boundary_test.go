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
	firstText, firstTextOK := firstID.Text()
	secondText, secondTextOK := secondID.Text()
	if !firstTextOK || !secondTextOK || firstText != "first" || secondText != "second" {
		t.Fatalf("zero comparer changed input order: %q, %q (text values valid: %t, %t)", firstText, secondText, firstTextOK, secondTextOK)
	}
}

func TestTableSortLazyKeyCancellationStopsRemainingKeysOnSameRow(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	secondKeyCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondKeyCalls++
			return NumberFromInt64(2), nil
		})},
	})
	table := &Table{
		columns: []TableColumn{{Name: "first"}, {Name: "second"}},
		rows: []Value{
			row,
			mustRecord(t,
				RecordField{Name: "first", Value: NumberFromInt64(2)},
				RecordField{Name: "second", Value: NumberFromInt64(1)},
			),
		},
	}
	ctx := NewEvaluationContextWithContext(host)
	_, err := table.SortBy(ctx, []SortCriterion{
		{Column: "first"},
		{Column: "second"},
	}, Value{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SortBy error = %v, want context.Canceled", err)
	}
	if secondKeyCalls != 0 {
		t.Fatalf("second key thunk calls = %d, want 0 after first key canceled", secondKeyCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary sort working set retained %d bytes after cancellation, want 0", got)
	}
}

func TestTableSortMaterializesUnselectedLazyRowFields(t *testing.T) {
	keyCalls := 0
	payloadCalls := 0
	lazyRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("kept"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{
			lazyRow,
			mustRecord(t,
				RecordField{Name: "key", Value: NumberFromInt64(2)},
				RecordField{Name: "payload", Value: TextValue("other")},
			),
		},
	}

	result, err := source.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, Value{})
	if err != nil {
		t.Fatalf("SortBy with an unselected lazy field: %v", err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("sorted row count = %d, want 2", result.RowCount())
	}
	rows := result.Rows()
	payload, found := rows[0].Field("payload")
	if !found || payload.String() != "\"kept\"" {
		t.Fatalf("first sorted row payload = %v, found=%t; want kept", payload, found)
	}
	if keyCalls != 1 || payloadCalls != 1 {
		t.Fatalf("lazy field calls: key=%d payload=%d; want exactly once each", keyCalls, payloadCalls)
	}
}

func TestTableSortCancellationWhileMaterializingUnselectedLazyFieldReleasesWorkingSet(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	lazyRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return TextValue("not-published"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{
			lazyRow,
			mustRecord(t,
				RecordField{Name: "key", Value: NumberFromInt64(2)},
				RecordField{Name: "payload", Value: TextValue("other")},
			),
		},
	}
	ctx := NewEvaluationContextWithContext(host)
	_, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SortBy error = %v, want context.Canceled", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary sort working set retained %d bytes after cancellation, want 0", got)
	}
}

func TestTableSortCancellationBetweenOutputRowsStopsLaterLazyFields(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	laterPayloadCalls := 0
	firstRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return TextValue("first"), nil
		})},
	})
	secondRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			laterPayloadCalls++
			return TextValue("must-not-run"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{firstRow, secondRow},
	}
	ctx := NewEvaluationContextWithContext(host)
	_, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SortBy error = %v, want context.Canceled", err)
	}
	if laterPayloadCalls != 0 {
		t.Fatalf("later row payload thunk calls = %d, want 0 after cancellation", laterPayloadCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary sort working set retained %d bytes after cancellation, want 0", got)
	}
}
