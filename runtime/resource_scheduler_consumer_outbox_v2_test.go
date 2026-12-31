package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newOutboxFixture(t testing.TB) (*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2, *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2, ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	store, token := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(context.Background(), token); err != nil { t.Fatal(err) }
	return store, adapter, token
}

func TestOutboxCommitAtomicallyPersistsEffectAndDeliveryIntent(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	payload := []byte("send invoice")
	if err := adapter.CommitFencedOutbox(ctx, token, "effect-1", "outbox-1", payload); err != nil { t.Fatal(err) }
	if err := adapter.CommitFencedOutbox(ctx, token, "effect-1", "outbox-1", payload); err != nil { t.Fatalf("idempotent replay: %v", err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if len(snapshot.Effects) != 1 || len(snapshot.Outbox) != 1 { t.Fatalf("effects/outbox = %d/%d", len(snapshot.Effects), len(snapshot.Outbox)) }
	if snapshot.Outbox[0].State != ResourceRecoveryTaskConsumerOutboxPending || snapshot.Outbox[0].Attempts != 0 {
		t.Fatalf("initial outbox state = %+v", snapshot.Outbox[0])
	}
	if err := adapter.CommitFencedOutbox(ctx, token, "effect-1", "outbox-1", []byte("different")); err == nil {
		t.Fatal("outbox ID accepted different payload")
	}
}

func TestOutboxClaimAckAndIdempotentTerminalState(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "effect", "outbox", []byte("payload")); err != nil { t.Fatal(err) }
	record, ok, err := adapter.ClaimOutbox(ctx, "dispatcher-a", time.Minute)
	if err != nil || !ok { t.Fatalf("claim = %+v, %v, %v", record, ok, err) }
	if record.Attempts != 1 || record.State != ResourceRecoveryTaskConsumerOutboxDelivering { t.Fatalf("claim state = %+v", record) }
	if err := adapter.AckOutbox(ctx, record.ID, "dispatcher-b", record.DeliveryGeneration); err == nil { t.Fatal("non-owner acknowledged delivery") }
	if err := adapter.AckOutbox(ctx, record.ID, "dispatcher-a", record.DeliveryGeneration); err != nil { t.Fatal(err) }
	if err := adapter.AckOutbox(ctx, record.ID, "dispatcher-a", record.DeliveryGeneration); err == nil { t.Fatal("duplicate ack unexpectedly changed terminal state") }
	list, err := adapter.ListOutbox(ctx)
	if err != nil || len(list) != 1 || list[0].State != ResourceRecoveryTaskConsumerOutboxDelivered { t.Fatalf("list = %+v, %v", list, err) }
}

func TestOutboxRetryAndDeadLetterTransitions(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "effect", "outbox", []byte("payload")); err != nil { t.Fatal(err) }
	record, ok, err := adapter.ClaimOutbox(ctx, "dispatcher", time.Minute)
	if err != nil || !ok { t.Fatalf("claim: %v %v", ok, err) }
	state, err := adapter.RetryOutbox(ctx, record.ID, "dispatcher", record.DeliveryGeneration, "temporary", time.Now().Add(-time.Second), 3)
	if err != nil || state != ResourceRecoveryTaskConsumerOutboxRetryable { t.Fatalf("retry = %q, %v", state, err) }
	record, ok, err = adapter.ClaimOutbox(ctx, "dispatcher", time.Minute)
	if err != nil || !ok { t.Fatalf("reclaim retryable: %v %v", ok, err) }
	state, err = adapter.RetryOutbox(ctx, record.ID, "dispatcher", record.DeliveryGeneration, "permanent", time.Now(), 2)
	if err != nil || state != ResourceRecoveryTaskConsumerOutboxDeadLetter { t.Fatalf("dead letter = %q, %v", state, err) }
	if _, ok, err := adapter.ClaimOutbox(ctx, "dispatcher", time.Minute); err != nil || ok { t.Fatalf("dead letter was claimable: %v %v", ok, err) }
}

func TestOutboxExpiredDeliveryLeaseCanBeReclaimedAndFencesOldWorker(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "effect", "outbox", []byte("payload")); err != nil { t.Fatal(err) }
	first, ok, err := adapter.ClaimOutbox(ctx, "dispatcher-old", time.Minute)
	if err != nil || !ok { t.Fatalf("first claim: %v %v", ok, err) }

	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	snapshot.Outbox[0].DeliveryLeaseUntil = time.Now().Add(-time.Second)
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	second, ok, err := adapter.ClaimOutbox(ctx, "dispatcher-old", time.Minute)
	if err != nil || !ok { t.Fatalf("reclaim: %v %v", ok, err) }
	if second.ID != first.ID || second.DeliveryOwner != "dispatcher-old" || second.Attempts != 2 || second.DeliveryGeneration != first.DeliveryGeneration+1 {
		t.Fatalf("reclaimed record = %+v", second)
	}
	if err := adapter.AckOutbox(ctx, first.ID, "dispatcher-old", first.DeliveryGeneration); err == nil {
		t.Fatal("expired dispatcher acknowledged after lease takeover")
	} else if errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	if err := adapter.AckOutbox(ctx, second.ID, "dispatcher-old", second.DeliveryGeneration); err != nil { t.Fatal(err) }
}

func TestOutboxListReturnsDetachedPayload(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "effect", "outbox", []byte("payload")); err != nil { t.Fatal(err) }
	list, err := adapter.ListOutbox(ctx)
	if err != nil { t.Fatal(err) }
	list[0].Payload[0] = 'X'
	again, err := adapter.ListOutbox(ctx)
	if err != nil || string(again[0].Payload) != "payload" { t.Fatalf("payload was not detached: %+v %v", again, err) }
}

func TestOutboxSurvivesFileStoreReopen(t *testing.T) {
	ctx := context.Background()
	seed, token := newV2OwnershipFixture(t)
	snapshot, err := seed.Load(ctx)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "coordination.json")
	fileStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	if err := fileStore.CompareAndSwap(ctx, 0, snapshot); err != nil { t.Fatal(err) }
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileStore)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := adapter.CommitFencedOutbox(ctx, token, "file-effect", "file-outbox", []byte("durable")); err != nil { t.Fatal(err) }

	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	reopenedAdapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(reopened)
	if err != nil { t.Fatal(err) }
	records, err := reopenedAdapter.ListOutbox(ctx)
	if err != nil { t.Fatal(err) }
	if len(records) != 1 || records[0].ID != "file-outbox" || string(records[0].Payload) != "durable" {
		t.Fatalf("reopened outbox = %+v", records)
	}
}
