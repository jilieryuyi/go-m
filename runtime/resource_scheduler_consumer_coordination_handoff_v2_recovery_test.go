package runtime

import (
	"context"
	"testing"
	"time"
)

func TestCoordinationHandoffV2RecoveryAtomicallyReplacesExpiredLeaseAndOwner(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	now := time.Now()
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	expired := snapshot.Leases["g"]["a"]
	untouchedLease := snapshot.Leases["g"]["b"]
	expired.ExpiresAt = now.Add(-time.Minute)
	expired.UpdatedAt = now.Add(-2*time.Minute)
	snapshot.Leases["g"]["a"] = expired
	if err := store.CompareAndSwap(ctx, snapshot.Revision, snapshot); err != nil { t.Fatal(err) }

	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 2,
		ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	owners[0].LeaseGeneration = 2
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitRecoveryHandoff(ctx, 2, group, leases, owners); err != nil {
		t.Fatalf("recovery handoff failed: %v", err)
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 3 || got.Leases["g"]["a"].Generation != 2 || len(got.Owners) != 2 {
		t.Fatalf("recovery handoff result = revision %d, lease %+v, owners %d", got.Revision, got.Leases["g"]["a"], len(got.Owners))
	}
	if got.Leases["g"]["b"] != untouchedLease {
		t.Fatalf("recovery handoff changed an unrelated lease: got %+v, want %+v", got.Leases["g"]["b"], untouchedLease)
	}
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := ownership.CommitFenced(ctx, owners[0], "recovered-effect", []byte("ok")); err != nil {
		t.Fatalf("recovered owner could not commit: %v", err)
	}
}

func TestCoordinationHandoffV2RecoveryRejectsLiveLeaseGenerationBump(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 2,
		ExpiresAt: time.Now().Add(time.Hour), UpdatedAt: time.Now().Add(time.Second),
	}
	owners[0].LeaseGeneration = 2
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err := handoff.CommitRecoveryHandoff(ctx, 1, group, leases, owners); err == nil {
		t.Fatal("recovery handoff accepted generation bump over a live predecessor")
	}
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if snapshot.Revision != 1 { t.Fatal("rejected recovery handoff mutated snapshot") }
}
