package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-888: a host cancellation that arrives after a working-set reservation
// fails must still win over the ordinary byte-budget error.
func TestTransformColumnsCancellationPrecedesWorkingSetBudgetFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(888)})
	source := &p10888OneRowIterator{row: row}
	iterator := &transformColumnsTableIterator{inner: source}
	host := &p10888ThresholdCancelContext{Context: context.Background(), cancelAt: 4}
	limited := NewEvaluationContextWithLimits(host, 100, 32)

	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("limited Next = (ok=%t, err=%v), want context.Canceled to take precedence", ok, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after cancellation: source Next=%d Close=%d, want 1/0", source.nextCalls, source.closeCalls)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("failed working-set reservation retained %d bytes, want 0", got)
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1024))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "888" {
		t.Fatalf("retry row id=%v found=%t, want 888", id, found)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after retry: source Next=%d Close=%d, want 1/0", source.nextCalls, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

type p10888ThresholdCancelContext struct {
	context.Context
	calls int
	cancelAt int
}

func (c *p10888ThresholdCancelContext) Err() error {
	c.calls++
	if c.calls >= c.cancelAt { return context.Canceled }
	return nil
}

type p10888OneRowIterator struct {
	row Value
	nextCalls int
	closeCalls int
	done bool
}

func (it *p10888OneRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.done { return Value{}, false, nil }
	it.done = true
	return it.row, true, nil
}

func (it *p10888OneRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10888OneRowIterator) tableIteratorCleanupPending() bool { return false }
