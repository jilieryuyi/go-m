package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestOutboxBatchClaimUsesStateIndexAndPreservesSnapshotOrder(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)

	// Seed a large terminal prefix. Claim and ACK it so candidate selection
	// must avoid walking these records when the next batch is requested.
	const terminalCount = 64
	for i := 0; i < terminalCount; i++ {
		id := fmt.Sprintf("terminal-%03d", i)
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	terminal, err := adapter.ClaimOutboxBatch(ctx, "terminal-worker", time.Minute, terminalCount)
	if err != nil || len(terminal) != terminalCount {
		t.Fatalf("terminal claim = %d, %v", len(terminal), err)
	}
	terminalGenerations := make(map[string]uint64, len(terminal))
	for _, record := range terminal {
		terminalGenerations[record.ID] = record.DeliveryGeneration
	}
	if err := adapter.AckOutboxBatch(ctx, "terminal-worker", terminalGenerations); err != nil {
		t.Fatal(err)
	}

	// Deliberately use IDs whose lexical order differs from insertion order.
	ids := []string{"z-ready", "a-ready", "m-ready"}
	for _, id := range ids {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "indexed-worker", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 {
		t.Fatalf("claimed %d records, want 2", len(claimed))
	}
	if claimed[0].ID != ids[0] || claimed[1].ID != ids[1] {
		t.Fatalf("claim order = [%q %q], want snapshot order [%q %q]",
			claimed[0].ID, claimed[1].ID, ids[0], ids[1])
	}

	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		t.Fatalf("state index invalid after indexed claim: %v", err)
	}
	if len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivered]) != terminalCount {
		t.Fatalf("delivered index count = %d, want %d",
			len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivered]), terminalCount)
	}
}
