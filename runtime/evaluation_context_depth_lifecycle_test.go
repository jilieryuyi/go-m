package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestEvaluationContextDepthReleaseIsIdempotent(t *testing.T) {
	evaluation := NewEvaluationContextWithExecutionLimits(nil, 10, 10, 2)

	leaveOuter, err := evaluation.enterEvaluationDepth()
	if err != nil {
		t.Fatalf("enter outer depth: %v", err)
	}
	leaveInner, err := evaluation.enterEvaluationDepth()
	if err != nil {
		t.Fatalf("enter inner depth: %v", err)
	}
	if got := evaluation.DepthConsumed(); got != 2 {
		t.Fatalf("depth after two entries = %d, want 2", got)
	}
	if _, err := evaluation.enterEvaluationDepth(); !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("third depth entry error = %v, want depth limit", err)
	}

	leaveInner()
	leaveInner()
	if got := evaluation.DepthConsumed(); got != 1 {
		t.Fatalf("depth after repeated inner release = %d, want 1", got)
	}
	leaveAgain, err := evaluation.enterEvaluationDepth()
	if err != nil {
		t.Fatalf("depth should be reusable after release: %v", err)
	}
	leaveAgain()
	leaveOuter()
	leaveOuter()
	if got := evaluation.DepthConsumed(); got != 0 {
		t.Fatalf("depth after repeated outer release = %d, want 0", got)
	}
}

func TestEvaluationContextDepthEntryHonorsCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithExecutionLimits(host, 10, 10, 2)

	if _, err := evaluation.enterEvaluationDepth(); !errors.Is(err, context.Canceled) {
		t.Fatalf("enter depth error = %v, want context canceled", err)
	}
	if got := evaluation.DepthConsumed(); got != 0 {
		t.Fatalf("depth after canceled entry = %d, want 0", got)
	}
}

func TestEvaluationContextDepthEntryNilReceiver(t *testing.T) {
	var evaluation *EvaluationContext
	leave, err := evaluation.enterEvaluationDepth()
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("nil context entry error = %v, want depth limit", err)
	}
	leave()
}
