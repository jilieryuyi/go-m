package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestOutboxFileStoreRecoversExpiredDeliveryAfterWorkerCrash(t *testing.T) {
	ctx := context.Background()
	memoryStore, _, token := newOutboxFixture(t)
	initial, err := memoryStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial.Revision = 1

	path := filepath.Join(t.TempDir(), "crash-recovery.json")
	seedStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seedStore.CompareAndSwap(ctx, 0, initial); err != nil {
		t.Fatal(err)
	}
	seedAdapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(seedStore)
	if err != nil {
		t.Fatal(err)
	}
	if err := seedAdapter.CommitFencedOutbox(ctx, token, "crash-effect", "crash-outbox", []byte("durable payload")); err != nil {
		t.Fatal(err)
	}

	// Worker A claims the record and then disappears without ACK or retry.
	workerAStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	workerA, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(workerAStore)
	if err != nil {
		t.Fatal(err)
	}
	firstClaim, err := workerA.ClaimOutboxBatch(ctx, "crashed-worker", 60*time.Millisecond, 1)
	if err != nil || len(firstClaim) != 1 {
		t.Fatalf("first claim = %d, %v", len(firstClaim), err)
	}
	firstGeneration := firstClaim[0].DeliveryGeneration
	if firstClaim[0].State != ResourceRecoveryTaskConsumerOutboxDelivering {
		t.Fatalf("first claim state = %q", firstClaim[0].State)
	}

	// A newly opened store instance observes the durable in-flight lease.
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reopened.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Outbox) != 1 || persisted.Outbox[0].DeliveryOwner != "crashed-worker" ||
		persisted.Outbox[0].DeliveryGeneration != firstGeneration {
		t.Fatalf("persisted crashed delivery = %+v", persisted.Outbox)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && time.Now().Before(firstClaim[0].DeliveryLeaseUntil) {
		time.Sleep(time.Millisecond)
	}
	if time.Now().Before(firstClaim[0].DeliveryLeaseUntil) {
		t.Fatal("first delivery lease did not expire within the test deadline")
	}

	// Worker B reclaims the expired record with a strictly newer fencing token.
	workerBStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	workerB, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(workerBStore)
	if err != nil {
		t.Fatal(err)
	}
	secondClaim, err := workerB.ClaimOutboxBatch(ctx, "recovery-worker", time.Minute, 1)
	if err != nil || len(secondClaim) != 1 {
		t.Fatalf("recovery claim = %d, %v", len(secondClaim), err)
	}
	if secondClaim[0].ID != firstClaim[0].ID ||
		secondClaim[0].DeliveryGeneration != firstGeneration+1 ||
		secondClaim[0].DeliveryOwner != "recovery-worker" {
		t.Fatalf("recovery claim did not advance fencing generation: first=%+v second=%+v", firstClaim[0], secondClaim[0])
	}

	// A delayed ACK from the crashed worker must not acknowledge the new claim.
	if err := workerA.AckOutboxBatch(ctx, "crashed-worker", map[string]uint64{
		firstClaim[0].ID: firstGeneration,
	}); err == nil {
		t.Fatal("stale worker ACK succeeded after lease recovery")
	}
	if err := workerB.AckOutboxBatch(ctx, "recovery-worker", map[string]uint64{
		secondClaim[0].ID: secondClaim[0].DeliveryGeneration,
	}); err != nil {
		t.Fatalf("recovery worker ACK: %v", err)
	}

	finalStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	finalSnapshot, err := finalStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(finalSnapshot.Outbox) != 1 || finalSnapshot.Outbox[0].State != ResourceRecoveryTaskConsumerOutboxDelivered {
		t.Fatalf("final durable outbox state = %+v", finalSnapshot.Outbox)
	}
}
