package runtime

import (
	"errors"
	"testing"
)

func TestThunkChainEnforcesSharedEvaluationDepthAndRetries(t *testing.T) {
	const chainLength = 16
	thunks := make([]*Thunk, chainLength)
	for index := chainLength - 1; index >= 0; index-- {
		if index == chainLength-1 {
			thunks[index] = NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(1800), nil
			})
			continue
		}
		next := thunks[index+1]
		thunks[index] = NewThunk(func(ctx *EvaluationContext) (Value, error) {
			return next.Force(ctx)
		})
	}

	limited := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 8)
	_, err := thunks[0].Force(limited)
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("deep thunk chain error = %v, want ErrEvaluationDepthLimit", err)
	}
	if got := limited.DepthConsumed(); got != 0 {
		t.Fatalf("depth frames leaked after rejected chain: %d", got)
	}
	for index, thunk := range thunks {
		if thunk.state != thunkPending || thunk.err != nil || thunk.evaluator == nil {
			t.Fatalf("thunk %d not retryable after depth limit: state=%v err=%v evaluator=%t",
				index, thunk.state, thunk.err, thunk.evaluator != nil)
		}
	}

	retryContext := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 32)
	value, retryErr := thunks[0].Force(retryContext)
	if retryErr != nil || value.String() != NumberFromInt64(1800).String() {
		t.Fatalf("retry Force() = %v, %v; want 1800", value, retryErr)
	}
	if got := retryContext.DepthConsumed(); got != 0 {
		t.Fatalf("depth frames leaked after successful chain: %d", got)
	}
	for index, thunk := range thunks {
		if thunk.state != thunkEvaluated {
			t.Fatalf("thunk %d state = %v, want evaluated", index, thunk.state)
		}
	}
}

func TestNestedThunkCycleReleasesEvaluationDepth(t *testing.T) {
	var first, second *Thunk
	first = NewThunk(func(ctx *EvaluationContext) (Value, error) {
		return second.Force(ctx)
	})
	second = NewThunk(func(ctx *EvaluationContext) (Value, error) {
		return first.Force(ctx)
	})

	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 16)
	_, err := first.Force(ctx)
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cyclic thunk chain error = %v, want ErrCyclicThunk", err)
	}
	if got := ctx.DepthConsumed(); got != 0 {
		t.Fatalf("depth frames leaked after cyclic failure: %d", got)
	}
	if first.state != thunkFailed || second.state != thunkFailed {
		t.Fatalf("cycle failures not memoized: first=%v second=%v", first.state, second.state)
	}
}
