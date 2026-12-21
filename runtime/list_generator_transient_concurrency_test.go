package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorTransientFailureFansOutAndWaitersShareRetry(t *testing.T) {
	const waiters = 24
	var producerCalls atomic.Int32
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	retryEntered := make(chan struct{})
	releaseRetry := make(chan struct{})
	transient := ErrEvaluationRowLimit

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch producerCalls.Add(1) {
		case 1:
			close(firstEntered)
			<-releaseFirst
			return Value{}, false, transient
		case 2:
			close(retryEntered)
			<-releaseRetry
			return NumberFromInt64(index + 55), true, nil
		default:
			return Value{}, false, errors.New("unexpected duplicate producer attempt")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 0)
		ownerResult <- err
	}()
	select {
	case <-firstEntered:
	case <-time.After(time.Second):
		t.Fatal("initial generator attempt did not start")
	}

	contexts := make([]*observedAfterFuncContext, waiters)
	results := make(chan error, waiters)
	var started sync.WaitGroup
	started.Add(waiters)
	for i := 0; i < waiters; i++ {
		host := &observedAfterFuncContext{Context: context.Background()}
		contexts[i] = host
		go func() {
			started.Done()
			value, err := list.ListItem(NewEvaluationContextWithContext(host), 0)
			if err == nil && value.String() != "55" {
				err = errors.New("waiter received an unexpected value")
			}
			results <- err
		}()
	}
	started.Wait()

	waitForRegistrations := func(minimum int32, expected int) bool {
		deadline := time.Now().Add(2 * time.Second)
		for {
			registered := 0
			for _, host := range contexts {
				if host.registrations.Load() >= minimum {
					registered++
				}
			}
			if registered == expected {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(time.Millisecond)
		}
	}

	if !waitForRegistrations(1, waiters) {
		close(releaseFirst)
		t.Fatal("not all waiters joined the first in-flight producer")
	}
	close(releaseFirst)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, transient) {
			close(releaseRetry)
			t.Fatalf("initial owner error = %v, want transient row-limit error", err)
		}
	case <-time.After(time.Second):
		close(releaseRetry)
		t.Fatal("initial owner did not return its transient error")
	}

	select {
	case <-retryEntered:
	case <-time.After(time.Second):
		close(releaseRetry)
		t.Fatal("no waiter took over production after the transient failure")
	}
	// Every waiter must have rejoined the wait path for the replacement
	// producer before it is released, proving that one retry serves them all.
	// Exactly one waiter wins the takeover and runs the producer itself, so it
	// never registers a second time.
	if !waitForRegistrations(2, waiters-1) {
		close(releaseRetry)
		t.Fatal("not all waiters joined the shared retry attempt")
	}
	close(releaseRetry)

	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("waiter %d failed after shared retry: %v", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d did not receive the retried item", i)
		}
	}
	if got := producerCalls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want 2 (one transient failure and one shared retry)", got)
	}
	if got := len(generator.items); got != 1 {
		t.Fatalf("published items = %d, want exactly one successful retry result", got)
	}
	if generator.err != nil || generator.done {
		t.Fatalf("generator terminal state: err=%v done=%v, want retryable active generator", generator.err, generator.done)
	}
}
