package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxBatchRenewExtendsLeaseWithoutChangingGeneration(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "renew-effect", "renew-outbox", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "renew-worker", 40*time.Millisecond, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	generation := claimed[0].DeliveryGeneration
	time.Sleep(25 * time.Millisecond)
	if err := adapter.RenewOutboxBatch(ctx, "renew-worker", map[string]uint64{"renew-outbox": generation}, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	record := snapshot.Outbox[0]
	if record.DeliveryGeneration != generation || !record.DeliveryLeaseUntil.After(time.Now().Add(100*time.Millisecond)) {
		t.Fatalf("renewed record = %+v", record)
	}
	if err := adapter.AckOutboxBatch(ctx, "renew-worker", map[string]uint64{"renew-outbox": generation}); err != nil {
		t.Fatalf("ack after renewal: %v", err)
	}
}

func TestOutboxBatchRenewRejectsStaleMemberAtomically(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"renew-a", "renew-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "renew-worker", time.Minute, 2)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	before, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	generations := map[string]uint64{
		claimed[0].ID: claimed[0].DeliveryGeneration,
		claimed[1].ID: claimed[1].DeliveryGeneration + 1,
	}
	if err := adapter.RenewOutboxBatch(ctx, "renew-worker", generations, time.Hour); err == nil {
		t.Fatal("accepted stale generation")
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Revision != after.Revision {
		t.Fatalf("failed renewal mutated revision: %d -> %d", before.Revision, after.Revision)
	}
	for i := range before.Outbox {
		if !before.Outbox[i].DeliveryLeaseUntil.Equal(after.Outbox[i].DeliveryLeaseUntil) {
			t.Fatalf("failed renewal partially changed %q", before.Outbox[i].ID)
		}
	}
}

func TestOutboxDispatcherRenewsLongRunningDeliveryLease(t *testing.T) {
	ctx := context.Background()
	_, store, token := newOutboxFixture(t)
	if err := store.CommitFencedOutbox(ctx, token, "long-effect", "long-outbox", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "long-worker", Lease: 60 * time.Millisecond,
		BatchSize: 1, Concurrency: 1,
		Dispatch: func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error {
			time.Sleep(180 * time.Millisecond)
			return nil
		},
	}
	result, err := dispatcher.DispatchOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 1 {
		t.Fatalf("dispatch result = %+v", result)
	}
	records, err := store.ListOutbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if records[0].State != ResourceRecoveryTaskConsumerOutboxDelivered {
		t.Fatalf("record state = %q", records[0].State)
	}
}
