package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// P10-1052: a successfully memoized thunk is shared across evaluation
// contexts, while each caller's cancellation remains independently honored.
func TestThunkMemoizedValueIsSharedAcrossEvaluationContexts(t *testing.T) {
	var calls int32
	thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		if err := ctx.consumeBytes(24); err != nil {
			return Value{}, err
		}
		return TextValue("shared"), nil
	})

	owner := NewEvaluationContextWithLimits(nil, 10, 24)
	got, err := thunk.Force(owner)
	if err != nil || got.String() != "\"shared\"" {
		t.Fatalf("owner Force() = %v, %v; want shared", got, err)
	}
	if owner.BytesConsumed() != 24 {
		t.Fatalf("owner bytes consumed = %d, want 24", owner.BytesConsumed())
	}

	// The second context has insufficient budget to run the evaluator, but
	// must be able to read the already-computed value without re-execution.
	reader := NewEvaluationContextWithLimits(nil, 10, 1)
	got, err = thunk.Force(reader)
	if err != nil || got.String() != "\"shared\"" {
		t.Fatalf("cached reader Force() = %v, %v; want shared", got, err)
	}
	if reader.BytesConsumed() != 0 {
		t.Fatalf("cached reader consumed %d bytes, want 0", reader.BytesConsumed())
	}
	if calls := atomic.LoadInt32(&calls); calls != 1 {
		t.Fatalf("evaluator calls after cached read = %d, want 1", calls)
	}

	// Cache hits must not bypass the current caller's cancellation contract.
	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithContext(host)
	if _, err := thunk.Force(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cached Force() error = %v, want context.Canceled", err)
	}
	if calls := atomic.LoadInt32(&calls); calls != 1 {
		t.Fatalf("evaluator calls after canceled cache read = %d, want 1", calls)
	}

	// A canceled cache reader must not poison the completed thunk.
	got, err = thunk.Force(NewEvaluationContext())
	if err != nil || got.String() != "\"shared\"" {
		t.Fatalf("post-cancellation cached Force() = %v, %v; want shared", got, err)
	}
	if calls := atomic.LoadInt32(&calls); calls != 1 {
		t.Fatalf("final evaluator calls = %d, want 1", calls)
	}
}
