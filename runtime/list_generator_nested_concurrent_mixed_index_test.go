package runtime

import "context"

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// P10-892 verifies that an outer memoized generator and direct readers of its
// inner generator can race across different indexes without duplicate work.
func TestNestedListGeneratorsConcurrentMixedIndexReadersShareMemoizedPrefix(t *testing.T) {
	const count = int64(24)
	var innerCalls [count]atomic.Int32
	var outerCalls [count]atomic.Int32
	innerEntered := make(chan struct{})
	releaseInner := make(chan struct{})

	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index < 0 || index >= count {
			return Value{}, false, errors.New("inner generator received out-of-range index")
		}
		if innerCalls[index].Add(1) != 1 {
			return Value{}, false, errors.New("inner generator produced an index more than once")
		}
		if index == 0 {
			close(innerEntered)
			<-releaseInner
		}
		return NumberFromInt64(2000 + index), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		if index < 0 || index >= count {
			return Value{}, false, errors.New("outer generator received out-of-range index")
		}
		outerCalls[index].Add(1)
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	outerList := Value{kind: KindList, listGenerator: outer}

	const readers = 48
	results := make(chan error, readers)
	var started sync.WaitGroup
	started.Add(readers)
	for i := 0; i < readers; i++ {
		index := int64((i * 7) % int(count))
		readOuter := i%2 == 0
		go func() {
			started.Done()
			var value Value
			var err error
			ctx := NewEvaluationContext()
			if readOuter {
				value, err = outerList.ListItem(ctx, index)
			} else {
				value, err = innerList.ListItem(ctx, index)
			}
			if err == nil && value.String() != NumberFromInt64(2000+index).String() {
				err = errors.New("nested concurrent reader received an incorrect value")
			}
			results <- err
		}()
	}
	started.Wait()

	select {
	case <-innerEntered:
	case <-time.After(2 * time.Second):
		close(releaseInner)
		t.Fatal("inner generator did not enter its first production")
	}

	// The blocked first inner producer must not prevent any cached-prefix
	// reader from progressing once the prefix exists; releasing it allows
	// outer and direct readers to contend for subsequent indexes.
	close(releaseInner)

	for i := 0; i < readers; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("concurrent nested reader failed: %v", err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("concurrent nested readers remained blocked")
		}
	}

	for index := int64(0); index < count; index++ {
		if got := innerCalls[index].Load(); got != 1 {
			t.Fatalf("inner index %d producer calls=%d, want exactly one", index, got)
		}
		wantOuterCalls := int32(0)
		if index < count-1 {
			// A request for any outer index materializes its complete prefix.
			wantOuterCalls = 1
		}
		if got := outerCalls[index].Load(); got != wantOuterCalls {
			t.Fatalf("outer index %d producer calls=%d, want %d", index, got, wantOuterCalls)
		}
	}

	inner.mu.Lock()
	innerLength, innerDone, innerErr, innerGenerating := len(inner.items), inner.done, inner.err, inner.generating
	inner.mu.Unlock()
	outer.mu.Lock()
	outerLength, outerDone, outerErr, outerGenerating := len(outer.items), outer.done, outer.err, outer.generating
	outer.mu.Unlock()
	if innerLength != int(count) || innerDone || innerErr != nil || innerGenerating {
		t.Fatalf("inner state: items=%d done=%t err=%v generating=%t", innerLength, innerDone, innerErr, innerGenerating)
	}
	if outerLength != int(count-1) || outerDone || outerErr != nil || outerGenerating {
		t.Fatalf("outer state: items=%d want=%d done=%t err=%v generating=%t", outerLength, count-1, outerDone, outerErr, outerGenerating)
	}
}


// P10-894 verifies that cancellation of a waiting nested-list consumer does
// not cancel the producer or another consumer sharing the same memoized prefix.
func TestNestedListGeneratorCanceledWaiterDoesNotPoisonActiveProducer(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index != 0 {
			return Value{}, false, errors.New("inner generator received unexpected index")
		}
		if calls.Add(1) != 1 {
			return Value{}, false, errors.New("inner index produced more than once")
		}
		close(entered)
		<-release
		return NumberFromInt64(894), true, nil
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		if index != 0 {
			return Value{}, false, errors.New("outer generator received unexpected index")
		}
		value, err := innerList.ListItem(ctx, index)
		return value, err == nil, err
	}
	outerList := Value{kind: KindList, listGenerator: outer}

	type result struct {
		value Value
		err   error
	}
	producerResult := make(chan result, 1)
	go func() {
		value, err := outerList.ListItem(NewEvaluationContext(), 0)
		producerResult <- result{value: value, err: err}
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("nested producer did not enter")
	}

	host, cancel := context.WithCancel(context.Background())
	waiterStarted := make(chan struct{})
	waiterResult := make(chan error, 1)
	go func() {
		close(waiterStarted)
		_, err := outerList.ListItem(NewEvaluationContextWithContext(host), 0)
		waiterResult <- err
	}()
	<-waiterStarted
	// Give the waiter an opportunity to enter ListItem and block on the
	// producer before canceling its independent EvaluationContext.
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) {
			close(release)
			t.Fatalf("canceled waiter error=%v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("canceled waiter remained blocked behind active producer")
	}

	// The canceled waiter must not own or terminate the shared producer.
	close(release)
	select {
	case got := <-producerResult:
		if got.err != nil || got.value.String() != NumberFromInt64(894).String() {
			t.Fatalf("active producer result=(%v,%v), want 894,nil", got.value, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("active producer did not finish after release")
	}

	// A fresh caller must observe the committed memoized value without
	// invoking the inner producer again.
	value, err := outerList.ListItem(NewEvaluationContext(), 0)
	if err != nil || value.String() != NumberFromInt64(894).String() {
		t.Fatalf("fresh-context retry=(%v,%v), want 894,nil", value, err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("inner producer calls=%d, want exactly one", got)
	}
}
