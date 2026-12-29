package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestListGeneratorCanceledSuccessfulOwnerDoesNotShiftLaterIndexTakeover(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls int

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if calls == 1 {
			close(entered)
			<-release
			// Ignore owner cancellation and return a plausible but unpublished value.
			return NumberFromInt64(999), true, nil
		}
		return NumberFromInt64(index + 100), true, nil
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
		value, err := list.ListItem(NewEvaluationContextWithContext(waiterHost), 2)
		if err == nil && value.String() != "102" {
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
			t.Fatalf("canceled owner error = %v, want context.Canceled", err)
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
		t.Fatal("later-index waiter remained blocked after takeover")
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 3 {
		t.Fatalf("published prefix length = %d, want 3", len(generator.items))
	}
	for index, want := range []string{"100", "101", "102"} {
		if got := generator.items[index].String(); got != want {
			t.Fatalf("published item %d = %s, want %s", index, got, want)
		}
	}
	if got := calls; got != 4 {
		t.Fatalf("producer calls = %d, want 4 (discarded owner result plus three prefix items)", got)
	}
	if generator.err != nil || generator.done || generator.next == nil {
		t.Fatalf("generator state: err=%v done=%t producer-retained=%t", generator.err, generator.done, generator.next != nil)
	}
}
