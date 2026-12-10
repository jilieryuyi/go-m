package runtime

import (
	"errors"
	"testing"
)

func TestEvaluationContextRejectsOversizedByteRefundWithoutErasingUsage(t *testing.T) {
	evaluation := NewEvaluationContextWithLimits(nil, 10, 100)
	if err := evaluation.consumeBytes(48); err != nil {
		t.Fatalf("consumeBytes() error = %v", err)
	}

	// Simulate a stale or duplicated owner refund. It must not reset the
	// aggregate counter and thereby make another owner's charge disappear.
	evaluation.releaseBytes(64)
	if got := evaluation.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed after oversized refund = %d, want 48", got)
	}
	if err := evaluation.consumeBytes(53); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("consumeBytes beyond remaining budget error = %v, want byte limit", err)
	}

	evaluation.releaseBytes(48)
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after exact refund = %d, want 0", got)
	}
}
