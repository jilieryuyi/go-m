package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorCanceledOwnerOverridesIgnoredTransientErrorAndWaiterTakesOver(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	retryEntered := make(chan struct{})
	releaseRetry := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			close(entered)
			<-release
			// Deliberately ignore the canceled owner context.
			return Value{}, false, ErrEvaluationRowLimit
		case 2:
			close(retryEntered)
			<-releaseRetry
			return NumberFromInt64(index + 712), true, nil
		default:
			return Value{}, false, errors.New("unexpected duplicate producer attempt")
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
		value, err := list.ListItem(NewEvaluationContextWithContext(waiterHost), 0)
		if err == nil && value.String() != "712" {
			err = errors.New("waiter received an unexpected retry value")
		}
		waiterResult <- err
	}()

	registrationDeadline := time.Now().Add(time.Second)
	for waiterHost.registrations.Load() == 0 && time.Now().Before(registrationDeadline) {
		time.Sleep(time.Millisecond)
	}
	if waiterHost.registrations.Load() == 0 {
		cancelOwner()
		close(release)
		t.Fatal("waiter did not join the initial producer")
	}

	cancelOwner()
	close(release)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			close(releaseRetry)
			t.Fatalf("canceled owner error = %v, want context.Canceled (not transient row-limit)", err)
		}
	case <-time.After(time.Second):
		close(releaseRetry)
		t.Fatal("canceled owner remained blocked after callback returned")
	}

	select {
	case <-retryEntered:
	case <-time.After(time.Second):
		close(releaseRetry)
		t.Fatal("live waiter did not take over after canceled owner returned a transient error")
	}
	if got := calls.Load(); got != 2 {
		close(releaseRetry)
		t.Fatalf("producer calls before retry release = %d, want exactly 2", got)
	}
	close(releaseRetry)

	select {
	case err := <-waiterResult:
		if err != nil {
			t.Fatalf("live waiter failed after takeover: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("live waiter remained blocked after successful retry")
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 1 || generator.items[0].String() != "712" {
		t.Fatalf("published items = %v, want [712]", generator.items)
	}
	if generator.err != nil || generator.done || generator.next == nil {
		t.Fatalf("generator state after retry: err=%v done=%t producer-retained=%t", generator.err, generator.done, generator.next != nil)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want 2", got)
	}
}
