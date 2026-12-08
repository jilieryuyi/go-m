package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestNestedListGeneratorPendingBudgetHandoffReusesInnerCache(t *testing.T) {
	innerCalls := 0
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		return NumberFromInt64(8900 + index), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	outerCalls := 0
	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls++
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	outerList := Value{kind: KindList, listGenerator: outer}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	// The inner generator can allocate its first cache slot, but the outer
	// generator cannot allocate its own slot in the same evaluation.
	firstContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	if _, err := outerList.ListItem(firstContext, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("outer first read error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("first context consumed %d bytes, want inner cache allocation %d", got, valueBytes)
	}
	if innerCalls != 1 || outerCalls != 1 {
		t.Fatalf("producer calls after outer admission failure: inner=%d outer=%d, want 1 each", innerCalls, outerCalls)
	}

	inner.mu.Lock()
	innerItems := len(inner.items)
	innerPending := inner.hasPendingValue
	inner.mu.Unlock()
	outer.mu.Lock()
	outerItems := len(outer.items)
	outerPending := outer.hasPendingValue
	outerPendingValue := outer.pendingValue
	outerState := outer.lifecycleStateLocked()
	outer.mu.Unlock()
	if innerItems != 1 || innerPending {
		t.Fatalf("inner state: items=%d pending=%t, want one published item", innerItems, innerPending)
	}
	if outerItems != 0 || !outerPending || !outerPendingValue.IsValid() || outerState != listGeneratorIdle {
		t.Fatalf("outer state: items=%d pending=%t value=%v lifecycle=%s, want one valid pending value in idle state",
			outerItems, outerPending, outerPendingValue, outerState)
	}

	// A new context admits only the outer cache. The outer callback must not
	// run again, and the already-published inner value must not be charged
	// against this context a second time.
	retryContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	value, err := outerList.ListItem(retryContext, 0)
	if err != nil || value.String() != NumberFromInt64(8900).String() {
		t.Fatalf("outer retry = %v, %v; want 8900", value, err)
	}
	if got := retryContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("retry context consumed %d bytes, want only outer cache allocation %d", got, valueBytes)
	}
	if innerCalls != 1 || outerCalls != 1 {
		t.Fatalf("producer calls after handoff: inner=%d outer=%d, want 1 each", innerCalls, outerCalls)
	}

	inner.mu.Lock()
	innerItems = len(inner.items)
	innerPending = inner.hasPendingValue
	inner.mu.Unlock()
	outer.mu.Lock()
	outerItems = len(outer.items)
	outerPending = outer.hasPendingValue
	outerState = outer.lifecycleStateLocked()
	outer.mu.Unlock()
	if innerItems != 1 || innerPending || outerItems != 1 || outerPending || outerState != listGeneratorIdle {
		t.Fatalf("final nested state: inner items=%d pending=%t; outer items=%d pending=%t lifecycle=%s",
			innerItems, innerPending, outerItems, outerPending, outerState)
	}
}
