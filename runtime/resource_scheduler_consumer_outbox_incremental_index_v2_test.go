package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxBatchTransitionsMaintainStateIndexIncrementally(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	ids := []string{"incremental-c", "incremental-a", "incremental-b"}
	for _, id := range ids {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	before, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	originalIDs := append([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1(nil), before.OutboxIndex.ByID...)

	claimed, err := adapter.ClaimOutboxBatch(ctx, "incremental-worker", time.Minute, 3)
	if err != nil || len(claimed) != 3 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	generations := make(map[string]uint64, len(claimed))
	for _, record := range claimed {
		generations[record.ID] = record.DeliveryGeneration
	}
	if err := adapter.AckOutboxBatch(ctx, "incremental-worker", generations); err != nil {
		t.Fatal(err)
	}

	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(after); err != nil {
		t.Fatalf("incrementally maintained index invalid: %v", err)
	}
	if len(after.OutboxIndex.ByID) != len(originalIDs) {
		t.Fatalf("ID index cardinality changed: %d -> %d", len(originalIDs), len(after.OutboxIndex.ByID))
	}
	for i := range originalIDs {
		if after.OutboxIndex.ByID[i] != originalIDs[i] {
			t.Fatalf("state transition changed stable ID index at %d: %+v != %+v",
				i, after.OutboxIndex.ByID[i], originalIDs[i])
		}
	}
	if got := len(after.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivered]); got != len(ids) {
		t.Fatalf("delivered state index count = %d, want %d", got, len(ids))
	}
	if got := len(after.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivering]); got != 0 {
		t.Fatalf("delivering state index count = %d, want 0", got)
	}
}
