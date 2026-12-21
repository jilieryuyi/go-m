package runtime

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type canceledPanicWaiterContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *canceledPanicWaiterContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *canceledPanicWaiterContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func TestListGeneratorCanceledOwnerPanicDoesNotPoisonRetry(t *testing.T) {
	ownerContext, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()

	producerEntered := make(chan struct{})
	releasePanic := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			if index != 0 {
				return Value{}, false, errors.New("panic attempt did not start at index zero")
			}
			close(producerEntered)
			<-releasePanic
			panic("canceled producer panic")
		case 2:
			if index != 0 {
				return Value{}, false, errors.New("retry did not restart at index zero")
			}
			return NumberFromInt64(1300), true, nil
		default:
			return Value{}, false, errors.New("unexpected duplicate producer invocation")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(ownerContext), 0)
		ownerResult <- err
	}()
	select {
	case <-producerEntered:
	case <-time.After(2 * time.Second):
		close(releasePanic)
		t.Fatal("initial producer did not enter callback")
	}

	waiterBase, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	waiterContext := &canceledPanicWaiterContext{Context: waiterBase}
	waiterResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContextWithContext(waiterContext), 0)
		if err == nil && value.String() != NumberFromInt64(1300).String() {
			err = errors.New("retry waiter received incorrect value")
		}
		waiterResult <- err
	}()

	deadline := time.Now().Add(2 * time.Second)
	for waiterContext.registrations.Load() == 0 {
		if time.Now().After(deadline) {
			close(releasePanic)
			t.Fatal("retry waiter did not join the in-flight producer")
		}
		time.Sleep(time.Millisecond)
	}

	// Cancellation is established before the producer is allowed to panic.
	cancelOwner()
	close(releasePanic)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled panic owner error = %v, want context.Canceled", err)
		}
		if strings.Contains(err.Error(), "canceled producer panic") {
			t.Fatalf("panic escaped cancellation precedence: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled producer owner remained blocked")
	}

	select {
	case err := <-waiterResult:
		if err != nil {
			t.Fatalf("live waiter could not retry after canceled panic: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("live waiter remained blocked after canceled panic")
	}

	generator.mu.Lock()
	published := append([]Value(nil), generator.items...)
	generatorErr := generator.err
	done := generator.done
	generating := generator.generating
	producerRetained := generator.next != nil
	generator.mu.Unlock()

	if len(published) != 1 || published[0].String() != NumberFromInt64(1300).String() {
		t.Fatalf("published prefix = %v, want exactly [1300]", published)
	}
	if generatorErr != nil || done || generating || !producerRetained {
		t.Fatalf("post-retry state: err=%v done=%t generating=%t producer-retained=%t",
			generatorErr, done, generating, producerRetained)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want one canceled panic plus one successful retry", got)
	}
}
