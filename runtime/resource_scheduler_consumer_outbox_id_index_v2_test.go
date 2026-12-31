package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxIDIndexLookupResolvesAndRejectsAtomically(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"lookup-z", "lookup-a", "lookup-m"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	positions, err := findResourceRecoveryTaskConsumerOutboxPositionsV1(&snapshot, map[string]uint64{
		"lookup-z": 1, "lookup-a": 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Outbox[positions["lookup-z"]].ID != "lookup-z" ||
		snapshot.Outbox[positions["lookup-a"]].ID != "lookup-a" {
		t.Fatalf("resolved wrong positions: %+v", positions)
	}
	if _, err := findResourceRecoveryTaskConsumerOutboxPositionsV1(&snapshot, map[string]uint64{
		"lookup-a": 1, "missing-id": 1,
	}); err == nil {
		t.Fatal("missing ID unexpectedly resolved")
	}
}

func TestOutboxBatchAckMissingIDDoesNotMutateSnapshot(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "lookup-effect", "lookup-record", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "lookup-worker", 0, 1)
	if err == nil || len(claimed) != 0 {
		t.Fatalf("invalid lease claim = %d, %v", len(claimed), err)
	}
	claimed, err = adapter.ClaimOutboxBatch(ctx, "lookup-worker", time.Minute, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	before, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = adapter.AckOutboxBatch(ctx, "lookup-worker", map[string]uint64{
		claimed[0].ID: claimed[0].DeliveryGeneration,
		"missing-record": 1,
	})
	if err == nil {
		t.Fatal("ack accepted missing batch member")
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision {
		t.Fatalf("failed ACK changed revision: %d -> %d", before.Revision, after.Revision)
	}
}
