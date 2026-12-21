package runtime

import (
	"context"
	"errors"
	goruntime "runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

func TestNestedListGeneratorPendingHandoffWithMixedCanceledWaiters(t *testing.T) {
	var innerCalls, middleCalls, outerCalls atomic.Int32
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls.Add(1)
		return NumberFromInt64(9200 + index), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	middle := &listGeneratorData{}
	middle.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		middleCalls.Add(1)
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	middleList := Value{kind: KindList, listGenerator: middle}

	outerEntered := make(chan struct{})
	releaseOuter := make(chan struct{})
	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls.Add(1)
		value, err := middleList.ListItem(ctx, index)
		if err != nil {
			return Value{}, false, err
		}
		close(outerEntered)
		<-releaseOuter
		return value, true, nil
	}
	outerList := Value{kind: KindList, listGenerator: outer}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	// Commit the inner value and leave the middle value pending.
	first := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	if _, err := outerList.ListItem(first, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("initial traversal error = %v, want byte-limit error", err)
	}
	if first.BytesConsumed() != valueBytes {
		t.Fatalf("initial traversal charged %d bytes, want %d", first.BytesConsumed(), valueBytes)
	}
	middle.mu.Lock()
	middleItems, middlePending := len(middle.items), middle.hasPendingValue
	middle.mu.Unlock()
	if middleItems != 0 || !middlePending {
		t.Fatalf("middle state after initial traversal: items=%d pending=%t, want 0,true", middleItems, middlePending)
	}

	// The owner admits the middle pending value, then pauses in the outer
	// callback. Its one-slot budget is now exhausted for the outer cache.
	owner := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	ownerResult := make(chan error, 1)
	go func() {
		_, err := outerList.ListItem(owner, 0)
		ownerResult <- err
	}()
	select {
	case <-outerEntered:
	case <-time.After(2 * time.Second):
		close(releaseOuter)
		t.Fatal("outer callback did not reach the synchronization barrier")
	}
	if owner.BytesConsumed() != valueBytes {
		close(releaseOuter)
		t.Fatalf("owner charged %d bytes before outer publication, want %d", owner.BytesConsumed(), valueBytes)
	}

	const canceledCount = 3
	const liveCount = 5
	total := canceledCount + liveCount
	type waiterResult struct {
		id  int
		err error
		val Value
	}
	results := make(chan waiterResult, total)
	cancels := make([]context.CancelFunc, canceledCount)
	for i := 0; i < total; i++ {
		host, cancel := context.WithCancel(context.Background())
		if i < canceledCount {
			cancels[i] = cancel
		} else {
			defer cancel()
		}
		go func(id int, host context.Context) {
			ctx := NewEvaluationContextWithLimits(host, 10, valueBytes)
			value, err := outerList.ListItem(ctx, 0)
			results <- waiterResult{id: id, err: err, val: value}
		}(i, host)
	}

	// Wait until every consumer is registered on the in-flight outer item.
	deadline := time.Now().Add(2 * time.Second)
	for {
		outer.mu.Lock()
		waiters := outer.waiters
		outer.mu.Unlock()
		if waiters == total {
			break
		}
		if time.Now().After(deadline) {
			close(releaseOuter)
			for _, cancel := range cancels {
				cancel()
			}
			t.Fatalf("registered outer waiters=%d, want %d", waiters, total)
		}
		goruntime.Gosched()
	}

	for _, cancel := range cancels {
		cancel()
	}
	for i := 0; i < canceledCount; i++ {
		select {
		case result := <-results:
			if !errors.Is(result.err, context.Canceled) {
				close(releaseOuter)
				t.Fatalf("canceled waiter %d error=%v, want context.Canceled", result.id, result.err)
			}
		case <-time.After(2 * time.Second):
			close(releaseOuter)
			t.Fatal("canceled waiter did not leave the in-flight producer")
		}
	}

	close(releaseOuter)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("owner result error=%v, want outer cache byte-limit error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish after outer callback release")
	}

	for i := 0; i < liveCount; i++ {
		select {
		case result := <-results:
			if result.err != nil || result.val.String() != NumberFromInt64(9200).String() {
				t.Fatalf("live waiter %d result=(%v,%v), want 9200,nil", result.id, result.val, result.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("live waiter did not receive the handed-off outer value")
		}
	}

	if got := innerCalls.Load(); got != 1 {
		t.Fatalf("inner producer calls=%d, want 1", got)
	}
	if got := middleCalls.Load(); got != 1 {
		t.Fatalf("middle producer calls=%d, want 1", got)
	}
	if got := outerCalls.Load(); got != 2 {
		t.Fatalf("outer producer calls=%d, want 2 (one budget-limited attempt and one successful handoff)", got)
	}
	if got := owner.BytesConsumed(); got != valueBytes {
		t.Fatalf("owner charged %d bytes, want only middle cache allocation %d", got, valueBytes)
	}

	for name, generator := range map[string]*listGeneratorData{"inner": inner, "middle": middle, "outer": outer} {
		generator.mu.Lock()
		items := len(generator.items)
		pending := generator.hasPendingValue
		pendingValid := generator.pendingValue.IsValid()
		state := generator.lifecycleStateLocked()
		generator.mu.Unlock()
		if items != 1 || pending || pendingValid || state != listGeneratorIdle {
			t.Errorf("%s final state: items=%d pending=%t pendingValid=%t lifecycle=%s; want 1,false,false,idle",
				name, items, pending, pendingValid, state)
		}
	}
}
