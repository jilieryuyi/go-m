package runtime

import (
	"strings"
	"testing"
)

func TestTableWorkingSetReleasePreservesReservationOnFailure(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	workingSet := newTableWorkingSet(context)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}

	err := workingSet.Release()
	if err == nil || !strings.Contains(err.Error(), "evaluation context byte balance") {
		t.Fatalf("Release error = %v, want accounting mismatch", err)
	}
	if got := workingSet.reservation.Bytes(); got != 64 {
		t.Fatalf("reservation bytes after failed Release = %d, want 64", got)
	}

	// Repair the aggregate ledger and retry through the same working-set owner.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := workingSet.Release(); err != nil {
		t.Fatalf("retry Release: %v", err)
	}
	if got := workingSet.reservation.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after retry = %d, want 0", got)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}
