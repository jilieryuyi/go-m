package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorCanceledWaiterDoesNotCancelOwner(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if calls.Add(1) != 1 {
			return Value{}, false, errors.New("generator producer invoked more than once")
		}
		close(entered)
		<-release
		return NumberFromInt64(index + 144), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "144" {
			err = errors.New("owner received an unexpected value")
		}
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("generator owner did not start")
	}

	waiterHost := &observedAfterFuncContext{Context: context.Background()}
	waiterCtx, cancelWaiter := context.WithCancel(waiterHost)
	waiterResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(waiterCtx), 0)
		waiterResult <- err
	}()

	deadline := time.Now().Add(time.Second)
	for waiterHost.registrations.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if waiterHost.registrations.Load() == 0 {
		cancelWaiter()
		close(release)
		t.Fatal("waiter did not register on the in-flight producer")
	}
	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) {
			close(release)
			t.Fatalf("waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("canceled waiter remained blocked")
	}

	if got := calls.Load(); got != 1 {
		close(release)
		t.Fatalf("producer calls after waiter cancellation = %d, want 1", got)
	}
	close(release)
	if err := <-ownerResult; err != nil {
		t.Fatalf("active owner failed after waiter cancellation: %v", err)
	}

	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("cached read failed: %v", err)
	}
	if got := value.String(); got != "144" {
		t.Fatalf("cached value = %s, want 144", got)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls after cached read = %d, want 1", got)
	}
	if len(generator.items) != 1 || generator.items[0].String() != "144" {
		t.Fatalf("published prefix = %v, want [144]", generator.items)
	}
}
