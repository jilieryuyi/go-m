package runtime

import (
	"errors"
	"fmt"
	"testing"
)

func TestThunkGeneratorThunkChainMemoizesSuccessfulValue(t *testing.T) {
	var outerCalls, generatorCalls, innerCalls int
	inner := NewThunk(func(*EvaluationContext) (Value, error) {
		innerCalls++
		return NumberFromInt64(1600), nil
	})
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		if index != 0 {
			return Value{}, false, ErrListIndexOutOfRange
		}
		value, err := inner.Force(ctx)
		return value, err == nil, err
	}
	list := Value{kind: KindList, listGenerator: generator}
	outer := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		outerCalls++
		return list.ListItem(ctx, 0)
	})

	for i := 0; i < 3; i++ {
		value, err := outer.Force(NewEvaluationContext())
		if err != nil || value.String() != NumberFromInt64(1600).String() {
			t.Fatalf("Force attempt %d = %v, %v; want 1600", i+1, value, err)
		}
	}
	if outerCalls != 1 || generatorCalls != 1 || innerCalls != 1 {
		t.Fatalf("calls outer=%d generator=%d inner=%d; want one each", outerCalls, generatorCalls, innerCalls)
	}
}

func TestThunkGeneratorThunkChainRetriesTransientFailure(t *testing.T) {
	var outerCalls, generatorCalls, innerCalls int
	inner := NewThunk(func(*EvaluationContext) (Value, error) {
		innerCalls++
		if innerCalls == 1 {
			return Value{}, fmt.Errorf("inner row accounting: %w", ErrEvaluationRowLimit)
		}
		return NumberFromInt64(1700), nil
	})
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		if index != 0 {
			return Value{}, false, errors.New("unexpected generator index")
		}
		value, err := inner.Force(ctx)
		if err != nil {
			return Value{}, false, err
		}
		return value, true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	outer := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		outerCalls++
		return list.ListItem(ctx, 0)
	})

	_, firstErr := outer.Force(NewEvaluationContext())
	if !errors.Is(firstErr, ErrEvaluationRowLimit) {
		t.Fatalf("first Force error = %v, want ErrEvaluationRowLimit", firstErr)
	}
	if outer.state != thunkPending || generator.err != nil || generator.done || generator.next == nil || inner.state != thunkPending {
		t.Fatalf("transient failure poisoned chain: outer=%v generator(err=%v done=%t next=%t) inner=%v",
			outer.state, generator.err, generator.done, generator.next != nil, inner.state)
	}

	value, retryErr := outer.Force(NewEvaluationContext())
	if retryErr != nil || value.String() != NumberFromInt64(1700).String() {
		t.Fatalf("retry Force() = %v, %v; want 1700", value, retryErr)
	}
	if outerCalls != 2 || generatorCalls != 2 || innerCalls != 2 {
		t.Fatalf("calls outer=%d generator=%d inner=%d; want two each", outerCalls, generatorCalls, innerCalls)
	}
}

func TestThunkGeneratorThunkChainMemoizesPermanentRootCause(t *testing.T) {
	rootCause := errors.New("inner thunk source is invalid")
	var outerCalls, generatorCalls, innerCalls int
	inner := NewThunk(func(*EvaluationContext) (Value, error) {
		innerCalls++
		return Value{}, rootCause
	})
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		value, err := inner.Force(ctx)
		return value, err == nil, err
	}
	list := Value{kind: KindList, listGenerator: generator}
	outer := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		outerCalls++
		return list.ListItem(ctx, 0)
	})

	for attempt := 0; attempt < 2; attempt++ {
		_, err := outer.Force(NewEvaluationContext())
		if !errors.Is(err, rootCause) {
			t.Fatalf("attempt %d error = %v, want root cause", attempt+1, err)
		}
	}
	if outerCalls != 1 || generatorCalls != 1 || innerCalls != 1 {
		t.Fatalf("calls outer=%d generator=%d inner=%d; want one each", outerCalls, generatorCalls, innerCalls)
	}
	if outer.state != thunkFailed || inner.state != thunkFailed || generator.err == nil || generator.next != nil {
		t.Fatalf("permanent failure not memoized: outer=%v inner=%v generator(err=%v next=%t)",
			outer.state, inner.state, generator.err, generator.next != nil)
	}
	if !errors.Is(outer.err, rootCause) || !errors.Is(generator.err, rootCause) || !errors.Is(inner.err, rootCause) {
		t.Fatalf("root cause lost: outer=%v generator=%v inner=%v", outer.err, generator.err, inner.err)
	}
}
