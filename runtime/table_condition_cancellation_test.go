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
