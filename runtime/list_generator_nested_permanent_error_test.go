package runtime

import (
	"errors"
	"testing"
)

func TestNestedListGeneratorPermanentErrorMemoizedAtBothBoundaries(t *testing.T) {
	rootCause := errors.New("inner source is permanently invalid")
	var innerCalls, outerCalls int

	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		if index != 0 {
			return Value{}, false, errors.New("inner generator received unexpected index")
		}
		return Value{}, false, rootCause
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls++
		value, err := innerList.ListItem(ctx, index)
		if err != nil {
			return Value{}, false, err
		}
		return value, true, nil
	}
	outerList := Value{kind: KindList, listGenerator: outer}

	for attempt := 0; attempt < 2; attempt++ {
		_, err := outerList.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(err, rootCause) {
			t.Fatalf("attempt %d error = %v, want root cause identity", attempt+1, err)
		}
	}

	if innerCalls != 1 {
		t.Fatalf("inner producer calls = %d, want permanent failure memoized after one call", innerCalls)
	}
	if outerCalls != 1 {
		t.Fatalf("outer producer calls = %d, want permanent failure memoized after one call", outerCalls)
	}

	inner.mu.Lock()
	innerErr, innerDone, innerProducerRetained := inner.err, inner.done, inner.next != nil
	inner.mu.Unlock()
	outer.mu.Lock()
	outerErr, outerDone, outerProducerRetained := outer.err, outer.done, outer.next != nil
	outer.mu.Unlock()

	if !errors.Is(innerErr, rootCause) || innerDone || innerProducerRetained {
		t.Fatalf("inner terminal state: err=%v done=%t producer-retained=%t",
			innerErr, innerDone, innerProducerRetained)
	}
	if !errors.Is(outerErr, rootCause) || outerDone || outerProducerRetained {
		t.Fatalf("outer terminal state: err=%v done=%t producer-retained=%t",
			outerErr, outerDone, outerProducerRetained)
	}
}
