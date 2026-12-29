package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestThunkCanceledWaiterDoesNotCancelOtherEvaluationContext(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return NumberFromInt64(91), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContext())
		if err == nil && value.String() != "91" { err = ErrTypeMismatch }
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	waiterContext, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(waiterContext))
		waiterResult <- err
	}()
	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiter error=%v, want context.Canceled", err) }
	case <-time.After(time.Second):
		t.Fatal("canceled waiter did not wake")
	}

	close(release)
	if err := <-ownerResult; err != nil { t.Fatalf("owner result: %v", err) }
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "91" { t.Fatalf("live-context cache read=%v err=%v", value, err) }
	if got := calls.Load(); got != 1 { t.Fatalf("evaluator calls=%d, want 1", got) }
}

func TestThunkCanceledOwnerCanRetryWithDifferentEvaluationContext(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return NumberFromInt64(17), nil
	})

	ownerContext, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(ownerContext))
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("canceled owner evaluator did not start")
	}
	cancelOwner()
	close(release)
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("owner error=%v, want context.Canceled", err)
	}

	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "17" { t.Fatalf("retry result=%v err=%v", value, err) }
	if got := calls.Load(); got != 2 { t.Fatalf("evaluator calls=%d, want 2", got) }
}

func TestListGeneratorCanceledWaiterKeepsProducerAndPublishedPrefix(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		close(entered)
		<-release
		return NumberFromInt64(index + 5), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "5" { err = ErrTypeMismatch }
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("list producer did not start")
	}

	waiterContext, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(waiterContext), 0)
		waiterResult <- err
	}()
	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiter error=%v, want context.Canceled", err) }
	case <-time.After(time.Second):
		t.Fatal("canceled list waiter did not wake")
	}

	close(release)
	if err := <-ownerResult; err != nil { t.Fatalf("producer result: %v", err) }
	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || value.String() != "5" { t.Fatalf("cached item=%v err=%v", value, err) }
	if got := calls.Load(); got != 1 { t.Fatalf("generator calls=%d, want 1", got) }
}


func TestThunkPermanentFailureFansOutAfterMixedWaiterCancellation(t *testing.T) {
	const canceledWaiters = 6
	const liveWaiters = 18
	ownerEntered := make(chan struct{})
	releaseOwner := make(chan struct{})
	permanentErr := errors.New("source evaluation failed")
	var calls atomic.Int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		close(ownerEntered)
		<-releaseOwner
		return Value{}, permanentErr
	})

	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	select {
	case <-ownerEntered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	total := canceledWaiters + liveWaiters
	contexts := make([]*observedAfterFuncContext, total)
	cancels := make([]context.CancelFunc, total)
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()
	results := make(chan error, total)
	for i := 0; i < total; i++ {
		base, cancel := context.WithCancel(context.Background())
		contexts[i] = &observedAfterFuncContext{Context: base}
		cancels[i] = cancel
		go func(ctx context.Context) {
			_, err := thunk.Force(NewEvaluationContextWithContext(ctx))
			results <- err
		}(contexts[i])
	}

	registrationDeadline := time.Now().Add(2 * time.Second)
	for {
		registered := 0
		for _, ctx := range contexts {
			if ctx.registrations.Load() >= 1 {
				registered++
			}
		}
		if registered == total {
			break
		}
		if time.Now().After(registrationDeadline) {
			close(releaseOwner)
			for _, cancel := range cancels[:canceledWaiters] {
				cancel()
			}
			t.Fatalf("only %d/%d cancelable waiters registered", registered, canceledWaiters)
		}
		time.Sleep(time.Millisecond)
	}

	for _, cancel := range cancels[:canceledWaiters] {
		cancel()
	}
	for i := 0; i < canceledWaiters; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, context.Canceled) {
				close(releaseOwner)
				t.Fatalf("canceled waiter error = %v, want context.Canceled", err)
			}
		case <-time.After(time.Second):
			close(releaseOwner)
			t.Fatal("canceled waiter did not return")
		}
	}

	close(releaseOwner)
	if err := <-ownerResult; !errors.Is(err, permanentErr) {
		t.Fatalf("owner error = %v, want permanent source error", err)
	}
	for i := 0; i < liveWaiters; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, permanentErr) {
				t.Fatalf("live waiter error = %v, want shared permanent source error", err)
			}
		case <-time.After(time.Second):
			t.Fatal("live waiter did not receive terminal failure")
		}
	}

	_, retryErr := thunk.Force(NewEvaluationContext())
	if !errors.Is(retryErr, permanentErr) {
		t.Fatalf("subsequent Force error = %v, want memoized permanent error", retryErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1 (permanent failure must be memoized)", got)
	}
	for i, ctx := range contexts {
		// Every wait-loop iteration registers exactly one AfterFunc and always
		// stops it afterwards, so a live waiter accumulates one stopped
		// registration per wake-up: another waiter's cancellation callback
		// broadcasts the shared condition variable and re-enters the loop. A live
		// waiter's own context never cancels, so none of its callbacks may run.
		registrations, stops := ctx.registrations.Load(), ctx.stopCalls.Load()
		if i >= canceledWaiters {
			if registrations < 1 || stops != registrations {
				t.Fatalf("live waiter %d registrations = %d stop calls = %d, want one stop per registration", i, registrations, stops)
			}
			if callbacks := ctx.callbacks.Load(); callbacks != 0 {
				t.Fatalf("live waiter %d ran %d cancellation callbacks, want 0", i, callbacks)
			}
			continue
		}
		// A canceled waiter is woken either by its own callback or by a sibling's
		// broadcast, so its callback count is a race, not an invariant. What must
		// hold is that every registration was resolved and that the waiter
		// actually observed the cancellation.
		if registrations < 1 {
			t.Fatalf("canceled waiter %d never registered a cancellation callback", i)
		}
		if unresolved := registrations - stops - ctx.callbacks.Load(); unresolved > 0 {
			t.Fatalf("canceled waiter %d leaked %d of %d cancellation registrations", i, unresolved, registrations)
		}
	}
}
