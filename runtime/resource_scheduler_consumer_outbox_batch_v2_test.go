package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxBatchClaimAndAckAreAtomic(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"batch-a", "batch-b", "batch-c"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "batch-worker", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 || claimed[0].State != ResourceRecoveryTaskConsumerOutboxDelivering ||
		claimed[1].State != ResourceRecoveryTaskConsumerOutboxDelivering {
		t.Fatalf("batch claim = %+v", claimed)
	}
	generations := map[string]uint64{
		claimed[0].ID: claimed[0].DeliveryGeneration,
		claimed[1].ID: claimed[1].DeliveryGeneration,
	}
	if err := adapter.AckOutboxBatch(ctx, "batch-worker", generations); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	delivered := 0
	delivering := 0
	for _, record := range snapshot.Outbox {
		switch record.State {
		case ResourceRecoveryTaskConsumerOutboxDelivered:
			delivered++
		case ResourceRecoveryTaskConsumerOutboxDelivering:
			delivering++
		}
	}
	if delivered != 2 || delivering != 0 {
		t.Fatalf("delivered/delivering = %d/%d", delivered, delivering)
	}
}

func TestOutboxBatchAckRejectsStaleMemberWithoutPartialMutation(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"atomic-a", "atomic-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "atomic-worker", time.Minute, 2)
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
	if err := adapter.AckOutboxBatch(ctx, "atomic-worker", generations); err == nil {
		t.Fatal("accepted stale generation in batch")
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision {
		t.Fatalf("failed batch mutated revision: before=%d after=%d", before.Revision, after.Revision)
	}
	for i := range before.Outbox {
		if before.Outbox[i].State != after.Outbox[i].State ||
			before.Outbox[i].DeliveryGeneration != after.Outbox[i].DeliveryGeneration {
			t.Fatalf("failed batch partially mutated record %q", before.Outbox[i].ID)
		}
	}
}

func TestOutboxBatchRetryTransitionsAllRecords(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"retry-a", "retry-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := adapter.ClaimOutboxBatch(ctx, "retry-worker", time.Minute, 10)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	generations := make(map[string]uint64, len(claimed))
	for _, record := range claimed {
		generations[record.ID] = record.DeliveryGeneration
	}
	states, err := adapter.RetryOutboxBatch(ctx, "retry-worker", generations, "temporary outage", time.Now().Add(time.Minute), 5)
	if err != nil {
		t.Fatal(err)
	}
	for id, state := range states {
		if state != ResourceRecoveryTaskConsumerOutboxRetryable {
			t.Fatalf("%s state = %q", id, state)
		}
	}
}

func TestOutboxBatchClaimValidatesBounds(t *testing.T) {
	_, adapter, _ := newOutboxFixture(t)
	for _, limit := range []int{0, -1, 1001} {
		if _, err := adapter.ClaimOutboxBatch(context.Background(), "worker", time.Minute, limit); err == nil {
			t.Fatalf("accepted limit %d", limit)
		}
	}
}
