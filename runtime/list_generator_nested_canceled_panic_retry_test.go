package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type nestedGeneratorWaiterContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *nestedGeneratorWaiterContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *nestedGeneratorWaiterContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func TestNestedListGeneratorCanceledInnerPanicRemainsRetryable(t *testing.T) {
	ownerBase, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()

	innerEntered := make(chan struct{})
	releaseInnerPanic := make(chan struct{})
	var innerCalls atomic.Int32
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index != 0 {
			return Value{}, false, errors.New("inner generator requested unexpected index")
		}
		switch innerCalls.Add(1) {
		case 1:
			close(innerEntered)
			<-releaseInnerPanic
			panic("nested inner panic")
		case 2:
			return NumberFromInt64(1400), true, nil
		default:
			return Value{}, false, errors.New("inner generator invoked more than twice")
		}
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	var outerCalls atomic.Int32
	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls.Add(1)
		value, err := innerList.ListItem(ctx, index)
		if err != nil {
			return Value{}, false, err
		}
		return value, true, nil
	}
	outerList := Value{kind: KindList, listGenerator: outer}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := outerList.ListItem(NewEvaluationContextWithContext(ownerBase), 0)
		ownerResult <- err
	}()
	select {
	case <-innerEntered:
	case <-time.After(2 * time.Second):
		close(releaseInnerPanic)
		t.Fatal("nested inner producer did not start")
	}

	waiterBase, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	waiterContext := &nestedGeneratorWaiterContext{Context: waiterBase}
	waiterResult := make(chan error, 1)
	go func() {
		value, err := outerList.ListItem(NewEvaluationContextWithContext(waiterContext), 0)
		if err == nil && value.String() != NumberFromInt64(1400).String() {
			err = errors.New("nested retry returned incorrect value")
		}
		waiterResult <- err
	}()

	deadline := time.Now().Add(2 * time.Second)
	for waiterContext.registrations.Load() == 0 {
		if time.Now().After(deadline) {
			close(releaseInnerPanic)
			t.Fatal("live waiter did not join outer producer")
		}
		time.Sleep(time.Millisecond)
	}

	// Cancel the outer owner before the nested inner callback panics.
	cancelOwner()
	close(releaseInnerPanic)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("nested canceled owner error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nested canceled owner remained blocked")
	}
	select {
	case err := <-waiterResult:
		if err != nil {
			t.Fatalf("nested live waiter failed to retry: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nested live waiter remained blocked")
	}

	inner.mu.Lock()
	innerItems := append([]Value(nil), inner.items...)
	innerErr, innerDone, innerGenerating, innerProducerRetained := inner.err, inner.done, inner.generating, inner.next != nil
	inner.mu.Unlock()
	outer.mu.Lock()
	outerItems := append([]Value(nil), outer.items...)
	outerErr, outerDone, outerGenerating, outerProducerRetained := outer.err, outer.done, outer.generating, outer.next != nil
	outer.mu.Unlock()

	if len(innerItems) != 1 || innerItems[0].String() != NumberFromInt64(1400).String() ||
		innerErr != nil || innerDone || innerGenerating || !innerProducerRetained {
		t.Fatalf("inner state: items=%v err=%v done=%t generating=%t producer-retained=%t",
			innerItems, innerErr, innerDone, innerGenerating, innerProducerRetained)
	}
	if len(outerItems) != 1 || outerItems[0].String() != NumberFromInt64(1400).String() ||
		outerErr != nil || outerDone || outerGenerating || !outerProducerRetained {
		t.Fatalf("outer state: items=%v err=%v done=%t generating=%t producer-retained=%t",
			outerItems, outerErr, outerDone, outerGenerating, outerProducerRetained)
	}
	if got := innerCalls.Load(); got != 2 {
		t.Fatalf("inner producer calls = %d, want 2", got)
	}
	if got := outerCalls.Load(); got != 2 {
		t.Fatalf("outer producer calls = %d, want 2", got)
	}
}
