package runtime

import (
	"errors"
	"testing"
)

func TestChargeTableResourceUpdatesBudgetAndStatsTogether(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	stats := newTableExecutionStats()
	if err := chargeTableResource(ctx, stats, "Distinct", tableResourceDistinctHashIndex, 64, 0); err != nil {
		t.Fatal(err)
	}
	if ctx.BytesConsumed() != 64 {
		t.Fatalf("budget consumed=%d, want 64", ctx.BytesConsumed())
	}
	got := stats.Snapshot().Operators["Distinct"]
	if got.DistinctHashIndexBytes != 64 {
		t.Fatalf("stats=%#v, want 64 distinct bytes", got)
	}
}

func TestChargeTableResourceDoesNotRecordFailedBudgetCharge(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 16)
	stats := newTableExecutionStats()
	err := chargeTableResource(ctx, stats, "Join", tableResourceJoinHashIndex, 32, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error=%v, want byte budget error", err)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("failed charge consumed %d bytes", ctx.BytesConsumed())
	}
	if got := stats.Snapshot().Operators["Join"].JoinHashIndexBytes; got != 0 {
		t.Fatalf("failed charge recorded %d bytes", got)
	}
}

func TestChargeTableResourceTracksGroupRowsAndRejectsInvalidCharges(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	stats := newTableExecutionStats()
	if err := chargeTableResource(ctx, stats, "Group", tableResourceGroupRetained, 24, 1); err != nil {
		t.Fatal(err)
	}
	got := stats.Snapshot().Operators["Group"]
	if got.GroupRetainedRows != 1 || got.GroupRetainedBytes != 24 {
		t.Fatalf("group stats=%#v", got)
	}
	if err := chargeTableResource(ctx, stats, "Group", tableResourceGroupRetained, -1, 0); err == nil {
		t.Fatal("negative resource charge unexpectedly succeeded")
	}
	if err := chargeTableResource(ctx, stats, "Group", tableResourceKind(255), 8, 0); err == nil {
		t.Fatal("unknown resource kind unexpectedly succeeded")
	}
	if ctx.BytesConsumed() != 24 {
		t.Fatalf("invalid charges changed budget to %d", ctx.BytesConsumed())
	}
}
