package runtime

import (
	"errors"
	"fmt"
	"testing"
)

func TestNestedListGeneratorTransientErrorRetriesBothBoundaries(t *testing.T) {
	var innerCalls, outerCalls int
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		if index != 0 {
			return Value{}, false, errors.New("inner generator received unexpected index")
		}
		if innerCalls == 1 {
			return Value{}, false, fmt.Errorf("inner evaluation budget: %w", ErrEvaluationRowLimit)
		}
		return NumberFromInt64(1500), true, nil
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

	_, firstErr := outerList.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(firstErr, ErrEvaluationRowLimit) {
		t.Fatalf("first evaluation error = %v, want ErrEvaluationRowLimit", firstErr)
	}

	inner.mu.Lock()
	innerPending := inner.err == nil && !inner.done && inner.next != nil && !inner.generating
	inner.mu.Unlock()
	outer.mu.Lock()
	outerPending := outer.err == nil && !outer.done && outer.next != nil && !outer.generating
	outer.mu.Unlock()
	if !innerPending || !outerPending {
		t.Fatalf("transient error poisoned nested state: inner-pending=%t outer-pending=%t", innerPending, outerPending)
	}

	value, retryErr := outerList.ListItem(NewEvaluationContext(), 0)
	if retryErr != nil {
		t.Fatalf("retry failed: %v", retryErr)
	}
	if value.String() != NumberFromInt64(1500).String() {
		t.Fatalf("retry value = %s, want 1500", value.String())
	}
	if innerCalls != 2 || outerCalls != 2 {
		t.Fatalf("producer calls: inner=%d outer=%d, want 2 each", innerCalls, outerCalls)
	}
}
