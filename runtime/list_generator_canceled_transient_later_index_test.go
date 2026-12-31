package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorCanceledTransientOwnerLaterIndexWaiterTakesOverPrefix(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			if index != 0 {
				return Value{}, false, errors.New("initial owner did not start at index zero")
			}
			close(entered)
			<-release
			// Ignore cancellation and return a transient failure.
			return Value{}, false, ErrEvaluationRowLimit
		default:
			return NumberFromInt64(900 + index), true, nil
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerHost, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(ownerHost), 0)
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("initial producer did not start")
	}

	waiterHost := &observedAfterFuncContext{Context: context.Background()}
	waiterResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContextWithContext(waiterHost), 3)
		if err == nil && value.String() != "903" {
			err = errors.New("later-index waiter received an unexpected value")
		}
		waiterResult <- err
	}()

	deadline := time.Now().Add(time.Second)
	for waiterHost.registrations.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if waiterHost.registrations.Load() == 0 {
		cancelOwner()
		close(release)
		t.Fatal("later-index waiter did not join the in-flight producer")
	}

	cancelOwner()
	close(release)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled owner error = %v, want context.Canceled to override transient error", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner remained blocked after callback returned")
	}

	select {
	case err := <-waiterResult:
		if err != nil {
			t.Fatalf("later-index waiter failed after takeover: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("later-index waiter remained blocked after transient/cancellation handoff")
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 4 {
		t.Fatalf("published prefix length = %d, want 4", len(generator.items))
	}
	for index, want := range []string{"900", "901", "902", "903"} {
		if got := generator.items[index].String(); got != want {
			t.Fatalf("published item %d = %s, want %s", index, got, want)
		}
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("producer calls = %d, want 5 (discarded transient owner plus four successful prefix items)", got)
	}
	if generator.err != nil || generator.done || generator.generating || generator.next == nil {
		t.Fatalf("generator state: err=%v done=%t generating=%t producer-retained=%t", generator.err, generator.done, generator.generating, generator.next != nil)
	}
}
