package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorTransientFailureAfterAllWaitersCancelRemainsRetryable(t *testing.T) {
	const waiterCount = 16

	var calls atomic.Int32
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			close(firstEntered)
			<-releaseFirst
			return Value{}, false, ErrEvaluationRowLimit
		case 2:
			return NumberFromInt64(index + 888), true, nil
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
		t.Fatal("initial transient producer did not start")
	}

	type waiter struct {
		host *observedAfterFuncContext
		cancel context.CancelFunc
		result chan error
	}
	waiters := make([]waiter, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range waiters {
		host := &observedAfterFuncContext{Context: context.Background()}
		ctx, cancel := context.WithCancel(host)
		result := make(chan error, 1)
		waiters[i] = waiter{host: host, cancel: cancel, result: result}
		go func() {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 0)
			result <- err
		}()
	}
	started.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for {
		registered := 0
		for i := range waiters {
			if waiters[i].host.registrations.Load() > 0 {
				registered++
			}
		}
		if registered == waiterCount {
			break
		}
		if time.Now().After(deadline) {
			for i := range waiters {
				waiters[i].cancel()
			}
			close(releaseFirst)
			t.Fatalf("only %d/%d waiters joined the in-flight producer", registered, waiterCount)
		}
		time.Sleep(time.Millisecond)
	}

	for i := range waiters {
		waiters[i].cancel()
	}
	for i := range waiters {
		select {
		case err := <-waiters[i].result:
			if !errors.Is(err, context.Canceled) {
				close(releaseFirst)
				t.Fatalf("waiter %d error = %v, want context.Canceled", i, err)
			}
		case <-time.After(time.Second):
			close(releaseFirst)
			t.Fatalf("canceled waiter %d remained blocked", i)
		}
	}

	if got := calls.Load(); got != 1 {
		close(releaseFirst)
		t.Fatalf("producer calls before transient result = %d, want 1", got)
	}
	close(releaseFirst)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, ErrEvaluationRowLimit) {
			t.Fatalf("owner error = %v, want ErrEvaluationRowLimit", err)
		}
	case <-time.After(time.Second):
		t.Fatal("initial owner did not return its transient error")
	}

	generator.mu.Lock()
	if generator.err != nil || generator.done || generator.next == nil || generator.generating {
		state := "invalid"
		generator.mu.Unlock()
		t.Fatalf("generator was not retryable after transient failure with no waiters: %s", state)
	}
	generator.mu.Unlock()

	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("fresh consumer could not take over after all waiters canceled: %v", err)
	}
	if got := value.String(); got != "888" {
		t.Fatalf("fresh consumer value = %s, want 888", got)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want 2 (transient attempt plus one successful retry)", got)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 1 || generator.items[0].String() != "888" {
		t.Fatalf("published prefix = %v, want one item 888", generator.items)
	}
	if generator.err != nil || generator.done || generator.next == nil {
		t.Fatalf("generator terminal state: err=%v done=%t producer-retained=%t", generator.err, generator.done, generator.next != nil)
	}
}
