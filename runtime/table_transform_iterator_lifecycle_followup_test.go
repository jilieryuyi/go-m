package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type transformLifecycleSource struct {
	row        Value
	readErr    error
	closeErr   error
	closeCalls int
	delivered  bool
}

func (it *transformLifecycleSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.readErr != nil {
		return Value{}, false, it.readErr
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *transformLifecycleSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *transformLifecycleSource) tableIteratorCleanupPending() bool { return false }

func TestTransformTableIteratorAggregatesCallbackAndCloseFailures(t *testing.T) {
	row := retryTestRow(1)
	callbackErr := errors.New("transform callback failed")
	closeErr := errors.New("transform source close failed")
	source := &transformLifecycleSource{row: row, closeErr: closeErr}
	iterator := &transformTableIterator{
		inner:     source,
		label:     "Table.ExpandRecordColumn",
		transform: func(Value, *EvaluationContext) (Value, error) { return Value{}, callbackErr },
	}
	for i := 0; i < 2; i++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, callbackErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want callback and close failures", i+1, ok, err)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls=%d, want 1", source.closeCalls)
	}
	if !iterator.closed || iterator.inner != nil || iterator.transform != nil || iterator.hasPendingRow || iterator.pendingRow.IsValid() {
		t.Fatal("terminal transform iterator retained owned state")
	}
}

func TestTransformTableIteratorReplaysEOFCloseFailure(t *testing.T) {
	closeErr := errors.New("transform EOF close failed")
	source := &transformLifecycleSource{closeErr: closeErr, delivered: true}
	iterator := &transformTableIterator{
		inner:     source,
		label:     "Table.ExpandRecordColumn",
		transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
	}
	for i := 0; i < 2; i++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeErr) {
			t.Fatalf("EOF Next #%d = (ok=%v, err=%v), want close error", i+1, ok, err)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls=%d, want 1", source.closeCalls)
	}
}

func TestTransformTableIteratorKeepsTransientCallbackRetryable(t *testing.T) {
	row := retryTestRow(9)
	transient := context.Canceled
	calls := 0
	source := &transformLifecycleSource{row: row}
	iterator := &transformTableIterator{
		inner: source,
		label: "Table.ExpandRecordColumn",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, transient
			}
			return value, nil
		},
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, transient) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient", ok, err)
	}
	if source.closeCalls != 0 {
		t.Fatal("transient failure closed source")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v)", ok, err)
	}
	if calls != 2 || source.closeCalls != 0 {
		t.Fatalf("callback calls=%d source closes=%d, want 2/0", calls, source.closeCalls)
	}
}

func TestTransformTableIteratorPublishesPendingResultBeforeAllocatingNextWorkingSet(t *testing.T) {
	first := retryTestRow(11)
	second := retryTestRow(22)
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	calls := 0
	source := &sliceTableIterator{rows: []Value{first, second}}
	iterator := &transformTableIterator{
		inner: source,
		label: "test transform refund retry",
		transform: func(value Value, callContext *EvaluationContext) (Value, error) {
			calls++
			// The iterator owns a 64-byte working set while this callback runs.
			// Make its deferred refund fail after the result has been computed.
			if calls == 1 && !callContext.releaseBytes(64) {
				return Value{}, ErrEvaluationByteLimit
			}
			return value, nil
		},
	}

	if value, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "working set cleanup") {
		t.Fatalf("first Next=(%v,%t,%v), want refund failure without publishing", value, ok, err)
	}
	if iterator.workingSet == nil || !iterator.hasPendingResult || calls != 1 {
		t.Fatalf("after refund failure: owner=%p pendingResult=%t callbackCalls=%d", iterator.workingSet, iterator.hasPendingResult, calls)
	}

	// Restore the aggregate ledger. The retained reservation token is still
	// owned by the iterator and must refund itself before the first row appears.
	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	got, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next=(%v,%t,%v), want retained first row", got, ok, err)
	}
	gotValue, gotFound, gotErr := got.FieldWithContext("id", ctx)
	if gotErr != nil || !gotFound || gotValue.String() != "11" {
		t.Fatalf("recovered first row value=%v found=%t err=%v, want 11", gotValue, gotFound, gotErr)
	}
	if calls != 1 {
		t.Fatalf("callback calls after publishing retained result=%d, want 1", calls)
	}
	if iterator.workingSet != nil || iterator.hasPendingResult {
		t.Fatal("working set or pending result remains after refund recovery")
	}

	got, ok, err = iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next=(%v,%t,%v), want second source row", got, ok, err)
	}
	if calls != 2 {
		t.Fatalf("callback calls after second row=%d, want 2", calls)
	}
	if consumed := ctx.BytesConsumed(); consumed != 0 {
		t.Fatalf("bytes after two rows=%d, want 0", consumed)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after rows: %v", err)
	}
}
