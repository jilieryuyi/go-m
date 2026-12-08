package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
	"unsafe"
)

func TestThreeLevelListGeneratorCanceledOuterOwnerPreservesCommittedMiddleCache(t *testing.T) {
	var innerCalls, middleCalls, outerCalls int
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		return NumberFromInt64(9100 + index), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	middle := &listGeneratorData{}
	middle.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		middleCalls++
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	middleList := Value{kind: KindList, listGenerator: middle}

	outerEntered := make(chan struct{})
	releaseOuter := make(chan struct{})
	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls++
		value, err := middleList.ListItem(ctx, index)
		if err != nil {
			return Value{}, false, err
		}
		if outerCalls == 2 {
			close(outerEntered)
			<-releaseOuter
		}
		return value, true, nil
	}
	outerList := Value{kind: KindList, listGenerator: outer}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	// First evaluation commits the inner cache. The middle callback completes
	// but cannot admit its own cache, so its result remains pending.
	firstContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	if _, err := outerList.ListItem(firstContext, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first traversal error = %v, want byte-limit error", err)
	}
	if firstContext.BytesConsumed() != valueBytes {
		t.Fatalf("first traversal charged %d bytes, want %d", firstContext.BytesConsumed(), valueBytes)
	}
	inner.mu.Lock()
	innerLen := len(inner.items)
	inner.mu.Unlock()
	middle.mu.Lock()
	middleLen, middlePending := len(middle.items), middle.hasPendingValue
	middle.mu.Unlock()
	if innerLen != 1 || middleLen != 0 || !middlePending {
		t.Fatalf("after first traversal: inner=%d middle=%d pending=%t; want 1, 0, true",
			innerLen, middleLen, middlePending)
	}
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 1 {
		t.Fatalf("first traversal calls: inner=%d middle=%d outer=%d; want 1, 1, 1",
			innerCalls, middleCalls, outerCalls)
	}

	// The second context publishes the middle pending value. The outer callback
	// receives that committed value and pauses before returning to its owner.
	host, cancel := context.WithCancel(context.Background())
	secondContext := NewEvaluationContextWithContextAndLimits(host, 10, valueBytes)
	secondResult := make(chan error, 1)
	go func() {
		_, err := outerList.ListItem(secondContext, 0)
		secondResult <- err
	}()
	select {
	case <-outerEntered:
	case <-time.After(2 * time.Second):
		cancel()
		close(releaseOuter)
		t.Fatal("outer callback did not reach the post-middle-read barrier")
	}
	if secondContext.BytesConsumed() != valueBytes {
		cancel()
		close(releaseOuter)
		t.Fatalf("second context charged %d bytes, want only middle cache allocation %d",
			secondContext.BytesConsumed(), valueBytes)
	}
	cancel()
	close(releaseOuter)
	select {
	case err := <-secondResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled outer owner error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled outer owner did not return")
	}

	// Cancellation must not roll back the already-published inner and middle
	// caches. The outer result was not committed and must be recomputed.
	inner.mu.Lock()
	innerLen = len(inner.items)
	innerPending := inner.hasPendingValue
	inner.mu.Unlock()
	middle.mu.Lock()
	middleLen = len(middle.items)
	middlePending = middle.hasPendingValue
	middle.mu.Unlock()
	outer.mu.Lock()
	outerLen := len(outer.items)
	outerPending := outer.hasPendingValue
	outerState := outer.lifecycleStateLocked()
	outer.mu.Unlock()
	if innerLen != 1 || innerPending || middleLen != 1 || middlePending ||
		outerLen != 0 || outerPending || outerState != listGeneratorIdle {
		t.Fatalf("after cancellation: inner=(%d,%t) middle=(%d,%t) outer=(%d,%t,%s)",
			innerLen, innerPending, middleLen, middlePending, outerLen, outerPending, outerState)
	}
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 2 {
		t.Fatalf("calls after cancellation: inner=%d middle=%d outer=%d; want 1, 1, 2",
			innerCalls, middleCalls, outerCalls)
	}

	// A fresh context reads the committed middle cache without another charge,
	// then admits the outer cache. Only the outer callback is retried.
	retryContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	value, err := outerList.ListItem(retryContext, 0)
	if err != nil || value.String() != NumberFromInt64(9100).String() {
		t.Fatalf("fresh-context retry = %v, %v; want 9100", value, err)
	}
	if retryContext.BytesConsumed() != valueBytes {
		t.Fatalf("retry context charged %d bytes, want outer cache allocation %d",
			retryContext.BytesConsumed(), valueBytes)
	}
	if innerCalls != 1 || middleCalls != 1 || outerCalls != 3 {
		t.Fatalf("final calls: inner=%d middle=%d outer=%d; want 1, 1, 3",
			innerCalls, middleCalls, outerCalls)
	}
	inner.mu.Lock()
	innerLen = len(inner.items)
	inner.mu.Unlock()
	middle.mu.Lock()
	middleLen = len(middle.items)
	middle.mu.Unlock()
	outer.mu.Lock()
	outerLen = len(outer.items)
	outerPending = outer.hasPendingValue
	outerState = outer.lifecycleStateLocked()
	outer.mu.Unlock()
	if innerLen != 1 || middleLen != 1 || outerLen != 1 || outerPending || outerState != listGeneratorIdle {
		t.Fatalf("final state: inner=%d middle=%d outer=(%d,%t,%s)",
			innerLen, middleLen, outerLen, outerPending, outerState)
	}
}
