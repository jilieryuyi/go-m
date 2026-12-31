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
	proxy afterFuncDoneProxy
}

func (c *trackedAfterFuncContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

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
	// Every canceled waiter must observe its own cancellation at least once. A
	// waiter can be woken by a sibling's broadcast before its own cancel is
	// delivered; it then re-enters the wait loop and registers again, so the
	// registration count is a race rather than a fixed 1.
	// Every canceled waiter must resolve each registration it made, but a
	// waiter can be woken by a sibling's broadcast, observe its own canceled
	// context through the post-wait Err() check, and return without its own
	// callback ever running: that registration is resolved by stop() instead.
	// So the invariant is "at least one resolution and no over-resolution", and
	// the callback path is asserted in aggregate below.
	callbackDeadline := time.Now().Add(2 * time.Second)
	for {
		waiting := 0
		for i := 0; i < canceledCount; i++ {
			host := waiters[i].host
			registrations := host.registrations.Load()
			resolved := host.stopped.Load() + host.callbacksFinished.Load()
			if registrations >= 1 && resolved >= 1 && resolved <= registrations {
				waiting++
			}
		}
		if waiting == canceledCount {
			break
		}
		if time.Now().After(callbackDeadline) {
			close(releaseProducer)
			for i := 0; i < canceledCount; i++ {
				host := waiters[i].host
				t.Logf("waiter %d registrations = %d callbacks = %d stopped = %d",
					i, host.registrations.Load(), host.callbacksFinished.Load(), host.stopped.Load())
			}
			t.Fatalf("only %d/%d canceled waiters resolved their registrations", waiting, canceledCount)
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
		registrations, finished, stopped := host.registrations.Load(), host.callbacksFinished.Load(), host.stopped.Load()
		if registrations < 1 {
			t.Fatalf("waiter %d never registered a cancellation callback", i)
		}
		// context.AfterFunc resolves a registration exactly once: either the stop
		// function wins or the callback runs. A canceled waiter whose sibling
		// broadcast reached it first re-registers before its own cancel is
		// delivered, so the number of iterations is a race; that every iteration
		// was resolved is not.
		if resolved := finished + stopped; resolved > registrations {
			t.Fatalf("waiter %d resolved %d registrations (callbacks=%d stopped=%d) out of %d",
				i, resolved, finished, stopped, registrations)
		}
		if i < canceledCount {
			// A canceled waiter resolves through either path, but the harness
			// depends on the callback path being exercised at all, which the
			// aggregate check after this loop asserts.
			if finished+stopped < 1 {
				t.Fatalf("canceled waiter %d resolved 0 of %d registrations", i, registrations)
			}
			continue
		}
		if host.callbacksStarted.Load() != 0 {
			t.Fatalf("live waiter %d cancellation callbacks ran %d times, want 0", i, host.callbacksStarted.Load())
		}
		if finished != 0 {
			t.Fatalf("live waiter %d callback finishes = %d, want 0", i, finished)
		}
	}
	// A live waiter's context is never canceled, so all of its registrations are
	// resolved by the stop function. Its last registration is the only one that
	// survives the final wake-up, so exactly one stop call per registration is
	// expected from the moment the producer publishes.
	for i := canceledCount; i < waiterCount; i++ {
		host := waiters[i].host
		if got, want := host.stopped.Load(), host.registrations.Load(); got != want {
			t.Fatalf("live waiter %d stopped callbacks = %d, want one per registration (%d)", i, got, want)
		}
	}
	// The loop above tolerates a canceled waiter whose registration was resolved
	// by stop() rather than by its callback, so assert that the cancellation
	// callback path really ran for at least one canceled waiter.
	var cancellationCallbacks int32
	for i := 0; i < canceledCount; i++ {
		cancellationCallbacks += waiters[i].host.callbacksFinished.Load()
	}
	if cancellationCallbacks < 1 {
		t.Fatalf("no canceled waiter completed a cancellation callback; the wait loop was not exercised")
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
