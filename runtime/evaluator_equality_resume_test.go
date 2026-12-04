package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestValueEqualityStateResumesAfterNestedListCancellation(t *testing.T) {
	firstCalls := 0
	secondCalls := 0
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		}),
	})
	second := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				cancel()
			}
			return NumberFromInt64(2), nil
		}),
	})
	left := ListValue(first, second)
	right := ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	)
	state := newValueEqualityState(left, right)

	if equal, err := state.Next(NewEvaluationContextWithContext(cancelContext)); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("calls after cancellation: first=%d second=%d, want 1 and 1", firstCalls, secondCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("calls after retry: first=%d second=%d, want completed first child retained", firstCalls, secondCalls)
	}

	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("completed Next = (%t, %v), want memoized equality", equal, err)
	}
}

func TestDistinctFallbackResumesNestedEqualityAfterCancellation(t *testing.T) {
	firstCalls := 0
	secondCalls := 0
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		}),
	})
	second := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				cancel()
			}
			return NumberFromInt64(2), nil
		}),
	})
	existing := mustRecord(t, RecordField{Name: "key", Value: ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	)})
	incoming := mustRecord(t, RecordField{Name: "key", Value: ListValue(first, second)})
	iterator := &distinctTableIterator{
		keyNames: []string{"key"},
		seen:     make(map[string]struct{}),
		fallback: []Value{existing},
	}

	if keep, err := iterator.accept(incoming, NewEvaluationContextWithContext(cancelContext)); !errors.Is(err, context.Canceled) || keep {
		t.Fatalf("first accept = (%t, %v), want cancellation", keep, err)
	}
	if iterator.fallbackCursor != 0 || iterator.pendingEquality == nil {
		t.Fatalf("comparison checkpoint lost: cursor=%d pending=%t", iterator.fallbackCursor, iterator.pendingEquality != nil)
	}

	keep, err := iterator.accept(incoming, NewEvaluationContext())
	if err != nil || keep {
		t.Fatalf("retry accept = (%t, %v), want duplicate rejection", keep, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("nested thunk calls after retry: first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if iterator.index != 1 || iterator.fallbackCursor != 0 || iterator.pendingEquality != nil {
		t.Fatalf("committed duplicate state: index=%d cursor=%d pending=%t", iterator.index, iterator.fallbackCursor, iterator.pendingEquality != nil)
	}
}


func TestValueEqualityStateEnforcesDepthLimitWithoutGoRecursion(t *testing.T) {
	left := NumberFromInt64(1)
	right := NumberFromInt64(1)
	for i := 0; i < maxValueEqualityDepth+2; i++ {
		left = ListValue(left)
		right = ListValue(right)
	}
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("deep equality = (%t, %v), want depth-limit error", equal, err)
	}
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("repeated deep equality = (%t, %v), want stable depth-limit error", equal, err)
	}
}

func TestValueEqualityStateStopsCyclicLazyList(t *testing.T) {
	var cyclic Value
	cyclic = lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return cyclic, nil }),
	})
	state := newValueEqualityState(cyclic, cyclic)
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("cyclic equality = (%t, %v), want depth-limit error", equal, err)
	}
}
