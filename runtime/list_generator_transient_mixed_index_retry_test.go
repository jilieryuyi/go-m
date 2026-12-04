package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorTransientRetryServesDifferentIndexWaiters(t *testing.T) {
	const waiterCount = 24
	const highestIndex = int64(5)
	var calls atomic.Int32
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	retryEntered := make(chan struct{})
	releaseRetry := make(chan struct{})

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			if index != 0 {
				return Value{}, false, errors.New("initial producer did not start at index zero")
			}
			close(firstEntered)
			<-releaseFirst
			return Value{}, false, ErrEvaluationRowLimit
		case 2:
			if index != 0 {
				return Value{}, false, errors.New("retry did not restart at index zero")
			}
			close(retryEntered)
			<-releaseRetry
			return NumberFromInt64(800), true, nil
		default:
			return NumberFromInt64(800 + index), true, nil
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), highestIndex)
		ownerResult <- err
	}()
	select {
	case <-firstEntered:
	case <-time.After(time.Second):
		t.Fatal("initial transient producer did not start")
	}

	hosts := make([]*observedAfterFuncContext, waiterCount)
	results := make(chan error, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := 0; i < waiterCount; i++ {
		host := &observedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		requested := int64(i % int(highestIndex+1))
		go func(ctx *observedAfterFuncContext, index int64) {
			started.Done()
			value, err := list.ListItem(NewEvaluationContextWithContext(ctx), index)
			if err == nil && value.String() != NumberFromInt64(800+index).String() {
				err = errors.New("waiter received an unexpected value")
			}
			results <- err
		}(host, requested)
	}
	started.Wait()
	waitForRegistrations := func(minimum int32) bool {
		required := waiterCount
		if minimum > 1 {
			// The single waiter that owns the blocked retry is executing the
			// producer callback rather than waiting on the condition variable.
			required--
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			registered := 0
			for _, host := range hosts {
				if host.registrations.Load() >= minimum {
					registered++
				}
			}
			if registered >= required {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(time.Millisecond)
		}
	}
	if !waitForRegistrations(1) {
		close(releaseFirst)
		t.Fatal("not all mixed-index waiters joined the initial producer")
	}
	close(releaseFirst)
	select {
	case <-retryEntered:
	case <-time.After(time.Second):
		close(releaseRetry)
		t.Fatal("no waiter took over after the transient failure")
	}
	if !waitForRegistrations(2) {
		close(releaseRetry)
		t.Fatal("not all mixed-index waiters rejoined the shared retry")
	}
	close(releaseRetry)

	for i := 0; i < waiterCount; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("waiter %d failed after shared retry: %v", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d remained blocked after shared retry", i)
		}
	}
	if err := <-ownerResult; !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("original owner error = %v, want its initial transient error", err)
	}
	if got := calls.Load(); got != int32(highestIndex+2) {
		t.Fatalf("producer calls = %d, want one transient failure plus one publication per index 0..%d", got, highestIndex)
	}
	if got := len(generator.items); got != int(highestIndex+1) {
		t.Fatalf("published prefix length = %d, want %d", got, highestIndex+1)
	}
	if generator.err != nil || generator.done || generator.next == nil {
		t.Fatalf("generator state after retry: err=%v done=%t next-nil=%t", generator.err, generator.done, generator.next == nil)
	}
	for index := int64(0); index <= highestIndex; index++ {
		value, err := list.ListItem(NewEvaluationContext(), index)
		if err != nil || value.String() != NumberFromInt64(800+index).String() {
			t.Fatalf("cached index %d = (%v, %v)", index, value, err)
		}
	}
	if got := calls.Load(); got != int32(highestIndex+2) {
		t.Fatalf("cached reads invoked producer: calls=%d", got)
	}
}
