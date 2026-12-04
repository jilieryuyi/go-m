package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorPublicationRacingWaiterCancellation(t *testing.T) {
	const rounds = 64

	for round := 0; round < rounds; round++ {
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
			return NumberFromInt64(index + int64(round)), true, nil
		}
		list := Value{kind: KindList, listGenerator: generator}

		ownerResult := make(chan error, 1)
		go func() {
			value, err := list.ListItem(NewEvaluationContext(), 0)
			if err == nil && value.String() != NumberFromInt64(int64(round)).String() {
				err = errors.New("owner received an unexpected value")
			}
			ownerResult <- err
		}()
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatalf("round %d: producer did not start", round)
		}

		host := &observedAfterFuncContext{Context: context.Background()}
		waiterCtx, cancelWaiter := context.WithCancel(host)
		waiterResult := make(chan error, 1)
		go func() {
			value, err := list.ListItem(NewEvaluationContextWithContext(waiterCtx), 0)
			if err == nil && value.String() != NumberFromInt64(int64(round)).String() {
				err = errors.New("waiter received an unexpected value")
			}
			waiterResult <- err
		}()

		deadline := time.Now().Add(time.Second)
		for host.registrations.Load() == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if host.registrations.Load() == 0 {
			cancelWaiter()
			close(release)
			t.Fatalf("round %d: waiter did not register", round)
		}

		// Deliberately make publication and cancellation contend. The waiter
		// may observe cancellation or the already-published cache entry; both
		// outcomes are valid, but neither may affect the independent owner.
		start := make(chan struct{})
		go func() {
			<-start
			cancelWaiter()
		}()
		go func() {
			<-start
			close(release)
		}()
		close(start)

		select {
		case err := <-waiterResult:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Fatalf("round %d: waiter error = %v, want nil or context.Canceled", round, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("round %d: waiter remained blocked", round)
		}
		if err := <-ownerResult; err != nil {
			t.Fatalf("round %d: independent owner failed: %v", round, err)
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("round %d: producer calls = %d, want 1", round, got)
		}
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err != nil {
			t.Fatalf("round %d: cached read failed: %v", round, err)
		}
		if want := NumberFromInt64(int64(round)).String(); value.String() != want {
			t.Fatalf("round %d: cached value = %s, want %s", round, value.String(), want)
		}
	}
}
