package runtime

import (
	"context"
	"errors"
	"testing"
)

type conditionCancellationPredicate struct {
	calls int
}

func (p *conditionCancellationPredicate) Call(_ []Value) Value {
	p.calls++
	return LogicalValue(true)
}

func TestConditionIteratorChecksCancellationBeforeReadingHostSource(t *testing.T) {
	source := &windowCancelAfterReadIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	}
	iterator := &conditionTableIterator{inner: source, predicate: NullValue(), takeWhile: true}
	host, cancel := context.WithCancel(context.Background())
	cancel()

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if source.index != 0 {
		t.Fatalf("source reads = %d; want 0", source.index)
	}
	if iterator.hasPendingRow || iterator.closed {
		t.Fatalf("iterator state after pre-read cancellation: pending=%t closed=%t", iterator.hasPendingRow, iterator.closed)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source close calls = %d; want 0", source.closeCalls)
	}
}

func TestConditionIteratorPreservesRowWhenHostCancelsDuringRead(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	host, cancel := context.WithCancel(context.Background())
	source := &windowCancelAfterReadIterator{rows: rows, cancel: cancel}
	predicate := &conditionCancellationPredicate{}
	iterator := &conditionTableIterator{inner: source, predicate: FunctionValue(predicate), takeWhile: true}
	cancelable := NewEvaluationContextWithContext(host)

	_, ok, err := iterator.Next(cancelable)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next during source read = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if source.index != 1 {
		t.Fatalf("source reads = %d; want 1", source.index)
	}
	if !iterator.hasPendingRow || iterator.closed {
		t.Fatalf("iterator state after mid-read cancellation: pending=%t closed=%t", iterator.hasPendingRow, iterator.closed)
	}
	pendingID, exists := iterator.pendingRow.Field("id")
	if !exists || pendingID.String() != "1" {
		t.Fatalf("pending row id = %v, exists=%t; want 1", pendingID, exists)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source close calls = %d; transient cancellation must leave it open", source.closeCalls)
	}

	// Repeated calls with the canceled context must neither reread the source
	// nor discard the pending row.
	_, ok, err = iterator.Next(cancelable)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("repeated canceled Next = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if source.index != 1 || !iterator.hasPendingRow {
		t.Fatalf("repeated cancellation changed source/pending state: reads=%d pending=%t", source.index, iterator.hasPendingRow)
	}
	if predicate.calls != 0 {
		t.Fatalf("predicate calls before a live retry = %d; want 0", predicate.calls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok:%t, err:%v); want one row", ok, err)
	}
	gotID, exists := row.Field("id")
	if !exists || gotID.String() != "1" {
		t.Fatalf("retry row id = %v, exists=%t; want 1", gotID, exists)
	}
	if source.index != 1 || predicate.calls != 1 || iterator.hasPendingRow {
		t.Fatalf("retry state: reads=%d predicate calls=%d pending=%t; want 1/1/false", source.index, predicate.calls, iterator.hasPendingRow)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls after Close = %d; want 1", source.closeCalls)
	}
}

func TestConditionIteratorDoesNotReplayPredicateInterruptedByCancellation(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	host, cancel := context.WithCancel(context.Background())
	source := &windowCancelAfterReadIterator{rows: rows}
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "CancelDuringPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return LogicalValue(true), nil
		},
	})
	iterator := &conditionTableIterator{inner: source, predicate: predicate, takeWhile: true}
	ctx := NewEvaluationContextWithContext(host)

	_, ok, err := iterator.Next(ctx)
	if ok || !errors.Is(err, ErrTablePredicateInterrupted) {
		t.Fatalf("Next = (ok:%t, err:%v); want ErrTablePredicateInterrupted", ok, err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("ambiguous predicate outcome must not be exposed as retryable cancellation: %v", err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls = %d; want 1", calls)
	}
	if source.index != 1 || source.closeCalls != 1 || !iterator.closed {
		t.Fatalf("terminal state: reads=%d closes=%d closed=%t; want 1/1/true", source.index, source.closeCalls, iterator.closed)
	}

	_, ok, again := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(again, ErrTablePredicateInterrupted) {
		t.Fatalf("Next after terminal interruption = (ok:%t, err:%v); want cached interruption", ok, again)
	}
	if calls != 1 || source.index != 1 || source.closeCalls != 1 {
		t.Fatalf("terminal retry replayed work: predicate=%d reads=%d closes=%d", calls, source.index, source.closeCalls)
	}
}

type conditionCancelAfterResultPredicate struct {
	calls  int
	cancel context.CancelFunc
}

func (p *conditionCancelAfterResultPredicate) Call(_ []Value) Value {
	p.calls++
	p.cancel()
	return LogicalValue(true)
}

func TestConditionIteratorResumesFromCompletedPredicateResult(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	host, cancel := context.WithCancel(context.Background())
	source := &windowCancelAfterReadIterator{rows: rows}
	predicate := &conditionCancelAfterResultPredicate{cancel: cancel}
	iterator := &conditionTableIterator{inner: source, predicate: FunctionValue(predicate), takeWhile: true}

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next after completed predicate cancellation = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if !iterator.hasPendingRow || !iterator.hasPendingPredicateResult || predicate.calls != 1 {
		t.Fatalf("interrupted state: pending row=%t pending result=%t predicate calls=%d; want true/true/1", iterator.hasPendingRow, iterator.hasPendingPredicateResult, predicate.calls)
	}
	if source.index != 1 || source.closeCalls != 0 {
		t.Fatalf("source state: reads=%d closes=%d; want 1/0", source.index, source.closeCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok:%t, err:%v); want retained row", ok, err)
	}
	id, exists := row.Field("id")
	if !exists || id.String() != "1" {
		t.Fatalf("retry row id = %v, exists=%t; want 1", id, exists)
	}
	if predicate.calls != 1 || source.index != 1 || iterator.hasPendingRow || iterator.hasPendingPredicateResult {
		t.Fatalf("retry replayed work or retained stale state: predicate=%d reads=%d pendingRow=%t pendingResult=%t", predicate.calls, source.index, iterator.hasPendingRow, iterator.hasPendingPredicateResult)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls = %d; want 1", source.closeCalls)
	}
}

type conditionSequencePredicate struct {
	results []bool
	calls int
}

func (p *conditionSequencePredicate) Call(_ []Value) Value {
	if p.calls >= len(p.results) {
		return LogicalValue(false)
	}
	result := p.results[p.calls]
	p.calls++
	return LogicalValue(result)
}

func TestConditionIteratorTakeSkipWhileBoundaries(t *testing.T) {
	tests := []struct {
		name string
		takeWhile bool
		predicate []bool
		rowCount int
		wantIDs []string
		wantCalls int
	}{
		{name: "take empty", takeWhile: true, rowCount: 0, wantIDs: []string{}, wantCalls: 0},
		{name: "take first false", takeWhile: true, predicate: []bool{false, true}, rowCount: 2, wantIDs: []string{}, wantCalls: 1},
		{name: "take all true", takeWhile: true, predicate: []bool{true, true}, rowCount: 2, wantIDs: []string{"1", "2"}, wantCalls: 2},
		{name: "take boundary", takeWhile: true, predicate: []bool{true, true, false, true}, rowCount: 4, wantIDs: []string{"1", "2"}, wantCalls: 3},
		{name: "skip empty", takeWhile: false, rowCount: 0, wantIDs: []string{}, wantCalls: 0},
		{name: "skip first false", takeWhile: false, predicate: []bool{false, true}, rowCount: 2, wantIDs: []string{"1", "2"}, wantCalls: 1},
		{name: "skip all true", takeWhile: false, predicate: []bool{true, true}, rowCount: 2, wantIDs: []string{}, wantCalls: 2},
		{name: "skip boundary", takeWhile: false, predicate: []bool{true, true, false, true}, rowCount: 4, wantIDs: []string{"3", "4"}, wantCalls: 3},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows := make([]Value, test.rowCount)
			for i := range rows {
				rows[i] = mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(int64(i + 1))})
			}
			predicate := &conditionSequencePredicate{results: test.predicate}
			iterator := &conditionTableIterator{
				inner: &sliceTableIterator{rows: rows},
				predicate: FunctionValue(predicate),
				takeWhile: test.takeWhile,
			}

			var gotIDs []string
			for {
				row, ok, err := iterator.Next(NewEvaluationContext())
				if err != nil {
					t.Fatalf("Next: %v", err)
				}
				if !ok {
					break
				}
				id, exists := row.Field("id")
				if !exists {
					t.Fatal("output row has no id")
				}
				gotIDs = append(gotIDs, id.String())
			}
			if len(gotIDs) != len(test.wantIDs) {
				t.Fatalf("output ids = %v; want %v", gotIDs, test.wantIDs)
			}
			for i := range gotIDs {
				if gotIDs[i] != test.wantIDs[i] {
					t.Fatalf("output ids = %v; want %v", gotIDs, test.wantIDs)
				}
			}
			if predicate.calls != test.wantCalls {
				t.Fatalf("predicate calls = %d; want %d", predicate.calls, test.wantCalls)
			}
		})
	}
}

func TestConditionAndWindowLazyPipelinePreservesBoundaryRows(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(5)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := &conditionSequencePredicate{results: []bool{true, true, false}}
	afterBoundary, err := source.SkipRowsByConditionLazy(FunctionValue(predicate))
	if err != nil {
		t.Fatal(err)
	}
	window, err := afterBoundary.SliceRowsLazy(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 0 {
		t.Fatal("constructing condition/window pipeline opened source eagerly")
	}

	result, err := window.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 1 {
		t.Fatalf("source factory calls = %d; want 1", factoryCalls)
	}
	if result.RowCount() != 2 {
		t.Fatalf("pipeline row count = %d; want 2", result.RowCount())
	}
	got := make([]string, result.RowCount())
	for i, row := range result.Rows() {
		id, exists := row.Field("id")
		if !exists {
			t.Fatalf("pipeline row %d has no id", i)
		}
		got[i] = id.String()
	}
	if got[0] != "4" || got[1] != "5" {
		t.Fatalf("pipeline ids = %v; want [4 5]", got)
	}
	if predicate.calls != 3 {
		t.Fatalf("predicate calls = %d; want 3 (through first false boundary only)", predicate.calls)
	}
}
