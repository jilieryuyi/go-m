package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// trackedAfterFuncContext exposes whether each cancellation callback actually
// ran or was successfully stopped after an unrelated condition-variable wake.
type trackedAfterFuncContext struct {
	context.Context
	registrations atomic.Int32
	callbacksStarted atomic.Int32
	callbacksFinished atomic.Int32
	stopped atomic.Int32
}

func (c *trackedAfterFuncContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	stop := context.AfterFunc(c.Context, func() {
		c.callbacksStarted.Add(1)
		callback()
		c.callbacksFinished.Add(1)
	})
	return func() bool {
		if stop() {
			c.stopped.Add(1)
			return true
		}
		return false
	}
}

func TestListGeneratorWaiterCancellationAfterFuncLifecycle(t *testing.T) {
	const canceledCount = 24
	const liveCount = 24
	const waiterCount = canceledCount + liveCount

	producerEntered := make(chan struct{})
	releaseProducer := make(chan struct{})
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if calls.Add(1) == 1 {
			close(producerEntered)
			<-releaseProducer
			return NumberFromInt64(980 + index), true, nil
		}
		return Value{}, false, errors.New("unexpected duplicate producer invocation")
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "980" {
			err = errors.New("owner received unexpected value")
		}
		ownerResult <- err
	}()
	select {
	case <-producerEntered:
	case <-time.After(time.Second):
		t.Fatal("producer did not start")
	}

	type waiter struct {
		host *trackedAfterFuncContext
		cancel context.CancelFunc
		result chan error
	}
	waiters := make([]waiter, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range waiters {
		base, cancel := context.WithCancel(context.Background())
		host := &trackedAfterFuncContext{Context: base}
		waiters[i] = waiter{host: host, cancel: cancel, result: make(chan error, 1)}
		go func(w waiter) {
			started.Done()
			value, err := list.ListItem(NewEvaluationContextWithContext(w.host), 0)
			if err == nil && value.String() != "980" {
				err = errors.New("waiter received unexpected value")
			}
			w.result <- err
		}(waiters[i])
	}
	started.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for {
		registered := 0
		for i := range waiters {
			if waiters[i].host.registrations.Load() == 1 {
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
			close(releaseProducer)
			t.Fatalf("only %d/%d waiters registered AfterFunc callbacks", registered, waiterCount)
		}
		time.Sleep(time.Millisecond)
	}

	// Cancel a subset while the producer remains blocked. Their AfterFunc
	// callbacks must wake them and complete before the producer is released.
	for i := 0; i < canceledCount; i++ {
		waiters[i].cancel()
	}
	for i := 0; i < canceledCount; i++ {
		select {
		case err := <-waiters[i].result:
			if !errors.Is(err, context.Canceled) {
				close(releaseProducer)
				t.Fatalf("canceled waiter %d error = %v, want context.Canceled", i, err)
			}
		case <-time.After(time.Second):
			close(releaseProducer)
			t.Fatalf("canceled waiter %d remained blocked", i)
		}
	}
	callbackDeadline := time.Now().Add(time.Second)
	for {
		finished := 0
		for i := 0; i < canceledCount; i++ {
			if waiters[i].host.callbacksFinished.Load() == 1 {
				finished++
			}
		}
		if finished == canceledCount {
			break
		}
		if time.Now().After(callbackDeadline) {
			close(releaseProducer)
			t.Fatalf("only %d/%d cancellation callbacks completed", finished, canceledCount)
		}
		time.Sleep(time.Millisecond)
	}

	close(releaseProducer)
	if err := <-ownerResult; err != nil {
		t.Fatalf("independent owner failed: %v", err)
	}
	for i := canceledCount; i < waiterCount; i++ {
		select {
		case err := <-waiters[i].result:
			if err != nil {
				t.Fatalf("live waiter %d error = %v, want nil", i, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("live waiter %d remained blocked after publication", i)
		}
	}

	for i := range waiters {
		host := waiters[i].host
		if got := host.registrations.Load(); got != 1 {
			t.Fatalf("waiter %d registrations = %d, want 1", i, got)
		}
		if i < canceledCount {
			if got := host.callbacksStarted.Load(); got != 1 {
				t.Fatalf("canceled waiter %d callback starts = %d, want 1", i, got)
			}
			if got := host.callbacksFinished.Load(); got != 1 {
				t.Fatalf("canceled waiter %d callback finishes = %d, want 1", i, got)
			}
			if got := host.stopped.Load(); got != 0 {
				t.Fatalf("canceled waiter %d stopped callbacks = %d, want 0", i, got)
			}
		} else {
			if got := host.callbacksStarted.Load(); got != 0 {
				t.Fatalf("live waiter %d cancellation callbacks ran %d times, want 0", i, got)
			}
			if got := host.callbacksFinished.Load(); got != 0 {
				t.Fatalf("live waiter %d callback finishes = %d, want 0", i, got)
			}
			if got := host.stopped.Load(); got != 1 {
				t.Fatalf("live waiter %d stopped callbacks = %d, want 1", i, got)
			}
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want 1", got)
	}
	generator.mu.Lock()
	published := len(generator.items)
	var publishedValue string
	if published > 0 {
		publishedValue = generator.items[0].String()
	}
	generating := generator.generating
	generator.mu.Unlock()
	if published != 1 || publishedValue != "980" || generating {
		t.Fatalf("generator state: items=%d first=%q generating=%t", published, publishedValue, generating)
	}
}
