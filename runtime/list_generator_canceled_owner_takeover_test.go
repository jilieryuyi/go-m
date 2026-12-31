package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorRepeatedCanceledOwnersAllowWaiterTakeover(t *testing.T) {
	const waiters = 20
	var calls atomic.Int32
	firstEntered := make(chan struct{})
	secondEntered := make(chan struct{})
	thirdEntered := make(chan struct{})
	releaseThird := make(chan struct{})

	generator := &listGeneratorData{}
	generator.next = func(eval *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			close(firstEntered)
			<-eval.HostContext().Done()
			return Value{}, false, eval.HostContext().Err()
		case 2:
			close(secondEntered)
			<-eval.HostContext().Done()
			return Value{}, false, eval.HostContext().Err()
		case 3:
			close(thirdEntered)
			<-releaseThird
			return NumberFromInt64(index + 89), true, nil
		default:
			return Value{}, false, errors.New("unexpected duplicate generator takeover")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(firstCtx), 0)
		firstResult <- err
	}()
	select {
	case <-firstEntered:
	case <-time.After(time.Second):
		cancelFirst()
		t.Fatal("first generator owner did not start")
	}
	cancelFirst()
	if err := <-firstResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("first owner error = %v, want context.Canceled", err)
	}

	secondCtx, cancelSecond := context.WithCancel(context.Background())
	secondResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(secondCtx), 0)
		secondResult <- err
	}()
	select {
	case <-secondEntered:
	case <-time.After(time.Second):
		cancelSecond()
		t.Fatal("second generator owner did not take over")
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
			if err == nil && value.String() != "89" {
				err = errors.New("waiter received an unexpected takeover value")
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
			if registered >= expected {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(time.Millisecond)
		}
	}

	if !waitForRegistrations(1, waiters) {
		cancelSecond()
		close(releaseThird)
		t.Fatal("waiters did not join the second in-flight producer")
	}
	cancelSecond()
	if err := <-secondResult; !errors.Is(err, context.Canceled) {
		close(releaseThird)
		t.Fatalf("second owner error = %v, want context.Canceled", err)
	}

	select {
	case <-thirdEntered:
	case <-time.After(time.Second):
		close(releaseThird)
		t.Fatal("no live waiter took over after the second owner was canceled")
	}
	if !waitForRegistrations(2, waiters-1) {
		close(releaseThird)
		t.Fatal("all non-owner waiters did not rejoin the third in-flight producer")
	}
	close(releaseThird)

	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("live waiter %d failed after third-owner takeover: %v", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("live waiter %d remained blocked after successful takeover", i)
		}
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want 3 (two canceled owners and one successful takeover)", got)
	}
	if len(generator.items) != 1 || generator.items[0].String() != "89" {
		t.Fatalf("published generator prefix = %v, want one item 89", generator.items)
	}
	if generator.err != nil || generator.done {
		t.Fatalf("generator terminal state: err=%v done=%v, want active successful generator", generator.err, generator.done)
	}
}
