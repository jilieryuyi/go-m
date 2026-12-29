package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorPermanentErrorPreservesPublishedPrefix(t *testing.T) {
	const waiters = 16
	errorEntered := make(chan struct{})
	releaseError := make(chan struct{})
	var calls atomic.Int32
	permanentErr := ErrTypeMismatch

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(700), true, nil
		case 1:
			return NumberFromInt64(701), true, nil
		case 2:
			close(errorEntered)
			<-releaseError
			return Value{}, false, permanentErr
		default:
			return Value{}, false, errors.New("producer called beyond terminal index")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 2)
		ownerResult <- err
	}()
	select {
	case <-errorEntered:
	case <-time.After(time.Second):
		t.Fatal("permanent-error producer did not reach index 2")
	}

	// A terminal failure at index 2 must not make the already-published
	// prefix unavailable, even while the failing callback is still running.
	for index, want := range []string{"700", "701"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			close(releaseError)
			t.Fatalf("cached prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}

	hosts := make([]*terminalObservedAfterFuncContext, waiters)
	results := make(chan error, waiters)
	var started sync.WaitGroup
	started.Add(waiters)
	for i := range hosts {
		host := &terminalObservedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		go func(ctx *terminalObservedAfterFuncContext) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 2)
			results <- err
		}(host)
	}
	started.Wait()
	if !waitForGeneratorWaiters(t, hosts) {
		close(releaseError)
		t.Fatal("not all consumers joined the in-flight permanent-error publication")
	}
	close(releaseError)

	if err := <-ownerResult; !errors.Is(err, permanentErr) {
		t.Fatalf("producer owner error = %v, want %v", err, permanentErr)
	}
	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, permanentErr) {
				t.Fatalf("waiter %d error = %v, want %v", i, err, permanentErr)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d remained blocked after permanent-error publication", i)
		}
	}

	for index, want := range []string{"700", "701"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			t.Fatalf("retained prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}
	for _, index := range []int64{2, 3, 100} {
		if _, err := list.ListItem(NewEvaluationContext(), index); !errors.Is(err, permanentErr) {
			t.Fatalf("post-failure index %d error = %v, want %v", index, err, permanentErr)
		}
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want 3 (two prefix items and one terminal failure)", got)
	}
	if len(generator.items) != 2 || generator.items[0].String() != "700" || generator.items[1].String() != "701" {
		t.Fatalf("published prefix = %v, want [700 701]", generator.items)
	}
	if generator.err != permanentErr || generator.next != nil || generator.done {
		t.Fatalf("terminal state: err=%v next-nil=%t done=%t", generator.err, generator.next == nil, generator.done)
	}
}
