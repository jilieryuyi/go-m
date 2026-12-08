package runtime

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
		index := int64((i * 11) % int(count))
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
		if got := outerCalls[index].Load(); index < 12 && got != 1 {
			// Exactly the even-numbered reader set asks the outer list. Every
			// requested outer index must be memoized once; unrequested indexes
			// are allowed to remain untouched.
			t.Fatalf("outer index %d producer calls=%d, want exactly one", index, got)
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
	if outerLength == 0 || outerDone || outerErr != nil || outerGenerating {
		t.Fatalf("outer state: items=%d done=%t err=%v generating=%t", outerLength, outerDone, outerErr, outerGenerating)
	}
}
