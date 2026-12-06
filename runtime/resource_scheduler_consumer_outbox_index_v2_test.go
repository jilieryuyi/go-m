package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxMaterializedIndexTracksAtomicStateTransitions(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"index-c", "index-a", "index-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.OutboxIndex == nil || snapshot.OutboxIndex.Version != 1 {
		t.Fatalf("missing materialized index: %+v", snapshot.OutboxIndex)
	}
	if got := snapshot.OutboxIndex.ByID; len(got) != 3 || got[0].ID != "index-a" || got[1].ID != "index-b" || got[2].ID != "index-c" {
		t.Fatalf("sorted ID index = %v", got)
	}
	if got := snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxPending]; len(got) != 3 {
		t.Fatalf("pending state index = %v", got)
	}
	for _, entry := range snapshot.OutboxIndex.ByID {
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) ||
			snapshot.Outbox[entry.Position].ID != entry.ID {
			t.Fatalf("index entry does not point to canonical record: %+v", entry)
		}
	}
	if _, ok, err := adapter.ClaimOutbox(ctx, "index-worker", time.Minute); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	snapshot, err = store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivering]) != 1 ||
		len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxPending]) != 2 {
		t.Fatalf("state index not updated with claim: %+v", snapshot.OutboxIndex.ByState)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		t.Fatalf("valid indexed snapshot rejected: %v", err)
	}
}

func TestOutboxMaterializedIndexValidationDetectsCorruption(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "index-effect", "index-record", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.OutboxIndex.ByID[0].ID = "wrong-id"
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("accepted corrupt Outbox ID index")
	}
}

func TestOutboxMaterializedIndexCloneIsDetached(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "clone-effect", "clone-record", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cloned := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
	cloned.OutboxIndex.ByID[0].ID = "mutated"
	cloned.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxPending][0].ID = "mutated"
	if snapshot.OutboxIndex.ByID[0].ID == "mutated" ||
		snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxPending][0].ID == "mutated" {
		t.Fatal("cloned outbox index aliases source snapshot")
	}
}

func TestOutboxPageReadsLegacySnapshotWithoutPersistedIndex(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"legacy-b", "legacy-a"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	before, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	legacy := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(before)
	legacy.OutboxIndex = nil
	legacy.Revision++
	if err := store.CompareAndSwap(ctx, before.Revision, legacy); err != nil {
		t.Fatal(err)
	}
	page, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 1 || page.Records[0].ID != "legacy-a" || !page.HasMore {
		t.Fatalf("legacy page = %+v", page)
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.OutboxIndex != nil {
		t.Fatal("read-only legacy query unexpectedly mutated persisted snapshot")
	}
}
