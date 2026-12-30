package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCoordinationLeaseAdapterLifecycleAndGenerationFencing(t *testing.T) {
	ctx := context.Background()
	aggregate := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStore(aggregate)
	if err != nil {
		t.Fatal(err)
	}

	first, err := adapter.Acquire(ctx, "group-a", "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if first.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", first.Generation)
	}
	if err := adapter.Validate(ctx, first); err != nil {
		t.Fatalf("new lease did not validate: %v", err)
	}
	if _, err := adapter.Acquire(ctx, "group-a", "worker-b", time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) {
		t.Fatalf("competing acquire error = %v", err)
	}

	renewed, err := adapter.Renew(ctx, first, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Generation != first.Generation {
		t.Fatalf("renew changed generation: %d -> %d", first.Generation, renewed.Generation)
	}
	if err := adapter.Release(ctx, renewed); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Validate(ctx, renewed); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("released lease validation error = %v", err)
	}

	second, err := adapter.Acquire(ctx, "group-a", "worker-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.Generation != first.Generation+1 {
		t.Fatalf("second generation = %d, want %d", second.Generation, first.Generation+1)
	}
	if _, err := adapter.Renew(ctx, first, time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("stale renew error = %v", err)
	}
	if err := adapter.Release(ctx, first); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("stale release error = %v", err)
	}
}

func TestCoordinationLeaseAdapterPersistsAcrossFileStoreInstances(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/coordination.json"
	firstStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStore(path)
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStore(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStore(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStore(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := first.Acquire(ctx, "group-file", "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Validate(ctx, lease); err != nil {
		t.Fatalf("second instance did not observe lease: %v", err)
	}
	if _, err := second.Acquire(ctx, "group-file", "worker-b", time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) {
		t.Fatalf("second instance competing acquire error = %v", err)
	}
}

func TestCoordinationLeaseAdapterCannotOrphanExistingOwners(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	group := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 1, Epoch: 1,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			"a": {ConsumerID: "a", Generation: 1},
		},
	}
	token := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "a", TaskID: "task",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{"g": group},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {GroupID: "g", ConsumerID: "a", Generation: 1, ExpiresAt: time.Now().Add(-time.Minute)},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{token},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Acquire(ctx, "g", "b", time.Minute); err == nil {
		t.Fatal("lease replacement orphaned existing owner token")
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != 1 || after.Leases["g"].ConsumerID != "a" {
		t.Fatalf("failed handoff mutated snapshot: %+v", after)
	}
}
