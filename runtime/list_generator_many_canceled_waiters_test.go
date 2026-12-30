package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorManyCanceledWaitersDoNotCancelOwner(t *testing.T) {
	const waiterCount = 32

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
		return NumberFromInt64(index + 233), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "233" {
			err = errors.New("owner received an unexpected value")
		}
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("generator owner did not start")
	}

	type waiter struct {
		host   *observedAfterFuncContext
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
			close(release)
			t.Fatalf("only %d/%d waiters registered on the in-flight producer", registered, waiterCount)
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
				close(release)
				t.Fatalf("waiter %d error = %v, want context.Canceled", i, err)
			}
		case <-time.After(time.Second):
			close(release)
			t.Fatalf("canceled waiter %d remained blocked", i)
		}
	}

	if got := calls.Load(); got != 1 {
		close(release)
		t.Fatalf("producer calls while all waiters are canceled = %d, want 1", got)
	}
	close(release)
	if err := <-ownerResult; err != nil {
		t.Fatalf("independent owner failed after all waiters canceled: %v", err)
	}

	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("cached read failed: %v", err)
	}
	if got := value.String(); got != "233" {
		t.Fatalf("cached value = %s, want 233", got)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls after cached read = %d, want 1", got)
	}
}
