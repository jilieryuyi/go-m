package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorPermanentErrorMixedIndexWaitersPreservePrefix(t *testing.T) {
	const waiterCount = 25
	errorEntered := make(chan struct{})
	releaseError := make(chan struct{})
	var calls atomic.Int32
	permanentErr := errors.New("permanent generator boundary failure")

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(960), true, nil
		case 1:
			return NumberFromInt64(961), true, nil
		case 2:
			close(errorEntered)
			<-releaseError
			return Value{}, false, permanentErr
		default:
			return Value{}, false, errors.New("producer invoked beyond permanent error")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 100)
		ownerResult <- err
	}()
	select {
	case <-errorEntered:
	case <-time.After(time.Second):
		t.Fatal("permanent error callback did not start at index 2")
	}

	hosts := make([]*terminalObservedAfterFuncContext, waiterCount)
	type result struct {
		index int64
		value Value
		err error
	}
	results := make(chan result, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range hosts {
		host := &terminalObservedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		requested := int64(i % 5) // 0, 1 are cached; 2, 3, 4 wait beyond the prefix.
		go func(ctx *terminalObservedAfterFuncContext, index int64) {
			started.Done()
			value, err := list.ListItem(NewEvaluationContextWithContext(ctx), index)
			results <- result{index: index, value: value, err: err}
		}(host, requested)
	}
	started.Wait()

	// Only requests at/after the terminal boundary should register as waiters.
	deadline := time.Now().Add(3 * time.Second)
	for {
		registered := 0
		for i, host := range hosts {
			if int64(i%5) >= 2 && host.registrations.Load() > 0 {
				registered++
			}
		}
		if registered == waiterCount*3/5 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseError)
			t.Fatalf("only %d/%d future-index waiters joined the failing producer", registered, waiterCount*3/5)
		}
		time.Sleep(time.Millisecond)
	}

	close(releaseError)
	if err := <-ownerResult; err != permanentErr {
		t.Fatalf("owner error = %v, want identical permanent error %v", err, permanentErr)
	}
	for i := 0; i < waiterCount; i++ {
		select {
		case got := <-results:
			if got.index < 2 {
				want := "960"
				if got.index == 1 {
					want = "961"
				}
				if got.err != nil || got.value.String() != want {
					t.Fatalf("cached-prefix request %d = (%v, %v), want %s", got.index, got.value, got.err, want)
				}
			} else if got.err != permanentErr {
				t.Fatalf("future-index request %d error = %v, want identical permanent error %v", got.index, got.err, permanentErr)
			}
		case <-time.After(time.Second):
			t.Fatalf("mixed-index waiter %d remained blocked after permanent error publication", i)
		}
	}

	for _, index := range []int64{0, 1} {
		value, err := list.ListItem(NewEvaluationContext(), index)
		want := "960"
		if index == 1 {
			want = "961"
		}
		if err != nil || value.String() != want {
			t.Fatalf("post-error cached prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}
	for _, index := range []int64{2, 3, 1000} {
		if _, err := list.ListItem(NewEvaluationContext(), index); err != permanentErr {
			t.Fatalf("post-error index %d error = %v, want identical permanent error %v", index, err, permanentErr)
		}
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want two prefix items and one permanent failure", got)
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 2 || generator.items[0].String() != "960" || generator.items[1].String() != "961" {
		t.Fatalf("published prefix = %v, want [960 961]", generator.items)
	}
	if generator.err != permanentErr || generator.done || generator.generating || generator.next != nil || generator.pipeline != nil {
		t.Fatalf("terminal state: err=%v done=%t generating=%t next-nil=%t pipeline-nil=%t",
			generator.err, generator.done, generator.generating, generator.next == nil, generator.pipeline == nil)
	}
}
