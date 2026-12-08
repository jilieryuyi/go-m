package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestThreeLevelListGeneratorBudgetHandoffAdvancesOneLayerPerContext(t *testing.T) {
	innerCalls := 0
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		return NumberFromInt64(9000 + index), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	middleCalls := 0
	middle := &listGeneratorData{}
	middle.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		middleCalls++
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	middleList := Value{kind: KindList, listGenerator: middle}

	outerCalls := 0
	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls++
		value, err := middleList.ListItem(ctx, index)
		return value, err == nil, err
	}
	outerList := Value{kind: KindList, listGenerator: outer}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	// Each evaluation can admit exactly one cache allocation. The first
	// attempt commits the innermost cache, then leaves the middle value pending.
	firstContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	if _, err := outerList.ListItem(firstContext, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first traversal error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("first context consumed %d bytes, want one cache allocation %d", got, valueBytes)
	}
	assertGeneratorHandoffState(t, "after first traversal", inner, 1, false, middle, 0, true, outer, 0, false)
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 1 {
		t.Fatalf("producer calls after first traversal: inner=%d middle=%d outer=%d, want 1 each",
			innerCalls, middleCalls, outerCalls)
	}

	// The second context admits the middle pending value. The outer callback
	// then completes, but the outer cache cannot also be allocated.
	secondContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	if _, err := outerList.ListItem(secondContext, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second traversal error = %v, want byte-limit error", err)
	}
	if got := secondContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("second context consumed %d bytes, want one cache allocation %d", got, valueBytes)
	}
	assertGeneratorHandoffState(t, "after second traversal", inner, 1, false, middle, 1, false, outer, 0, true)
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 2 {
		t.Fatalf("producer calls after second traversal: inner=%d middle=%d outer=%d, want 1, 1, 2",
			innerCalls, middleCalls, outerCalls)
	}

	// The third context publishes only the outer pending value. No callback
	// should be re-entered, and this context pays only for the outer cache.
	thirdContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	value, err := outerList.ListItem(thirdContext, 0)
	if err != nil || value.String() != NumberFromInt64(9000).String() {
		t.Fatalf("third traversal = %v, %v; want 9000", value, err)
	}
	if got := thirdContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("third context consumed %d bytes, want one cache allocation %d", got, valueBytes)
	}
	assertGeneratorHandoffState(t, "after third traversal", inner, 1, false, middle, 1, false, outer, 1, false)
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 2 {
		t.Fatalf("producer calls after third traversal: inner=%d middle=%d outer=%d, want 1, 1, 2",
			innerCalls, middleCalls, outerCalls)
	}
}

func assertGeneratorHandoffState(t *testing.T, phase string,
	inner *listGeneratorData, wantInnerItems int, wantInnerPending bool,
	middle *listGeneratorData, wantMiddleItems int, wantMiddlePending bool,
	outer *listGeneratorData, wantOuterItems int, wantOuterPending bool,
) {
	t.Helper()
	check := func(name string, generator *listGeneratorData, wantItems int, wantPending bool) {
		t.Helper()
		generator.mu.Lock()
		items := len(generator.items)
		pending := generator.hasPendingValue
		pendingValid := generator.pendingValue.IsValid()
		state := generator.lifecycleStateLocked()
		generator.mu.Unlock()
		if items != wantItems || pending != wantPending || pending != pendingValid || state != listGeneratorIdle {
			t.Errorf("%s %s state: items=%d pending=%t pendingValid=%t lifecycle=%s; want items=%d pending=%t idle",
				phase, name, items, pending, pendingValid, state, wantItems, wantPending)
		}
	}
	check("inner", inner, wantInnerItems, wantInnerPending)
	check("middle", middle, wantMiddleItems, wantMiddlePending)
	check("outer", outer, wantOuterItems, wantOuterPending)
}
