package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorEOFWakesMixedFutureIndexWaitersAndPreservesPrefix(t *testing.T) {
	const waiterCount = 20
	eofEntered := make(chan struct{})
	releaseEOF := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(950), true, nil
		case 1:
			return NumberFromInt64(951), true, nil
		case 2:
			close(eofEntered)
			<-releaseEOF
			return Value{}, false, nil
		default:
			return Value{}, false, errors.New("producer invoked after EOF")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 8)
		ownerResult <- err
	}()
	select {
	case <-eofEntered:
	case <-time.After(time.Second):
		t.Fatal("EOF callback did not start at index 2")
	}

	// Cached prefix reads must remain available while a later index is being
	// resolved by the in-flight EOF callback.
	for index, want := range []string{"950", "951"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			close(releaseEOF)
			t.Fatalf("cached prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}

	hosts := make([]*terminalObservedAfterFuncContext, waiterCount)
	results := make(chan error, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range hosts {
		host := &terminalObservedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		requested := int64(2 + (i % 5) * 3)
		go func(ctx *terminalObservedAfterFuncContext, index int64) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), index)
			results <- err
		}(host, requested)
	}
	started.Wait()
	if !waitForGeneratorWaiters(t, hosts) {
		close(releaseEOF)
		t.Fatal("not all mixed-index waiters joined the in-flight EOF callback")
	}
	close(releaseEOF)

	if err := <-ownerResult; !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("owner result = %v, want ErrListIndexOutOfRange", err)
	}
	for i := 0; i < waiterCount; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("waiter %d result = %v, want ErrListIndexOutOfRange", i, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("mixed-index waiter %d remained blocked after EOF", i)
		}
	}

	for index, want := range []string{"950", "951"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			t.Fatalf("post-EOF prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want two values and one EOF probe", got)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 2 || generator.items[0].String() != "950" || generator.items[1].String() != "951" {
		t.Fatalf("published prefix = %v, want [950 951]", generator.items)
	}
	if !generator.done || generator.err != nil || generator.next != nil || generator.pipeline != nil || generator.generating {
		t.Fatalf("terminal state: done=%t err=%v next-nil=%t pipeline-nil=%t generating=%t",
			generator.done, generator.err, generator.next == nil, generator.pipeline == nil, generator.generating)
	}
}
