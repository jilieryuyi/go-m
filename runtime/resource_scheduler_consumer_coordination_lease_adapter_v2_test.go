package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newV2LeaseFixture(t *testing.T) *MemoryResourceRecoveryTaskConsumerCoordinationStoreV2 {
	t.Helper()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	now := time.Now()
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1,
				Assignment: ResourceRecoveryTaskConsumerAssignment{
					GroupID: "g", Epoch: 1,
					TasksByConsumer: map[string][]string{"a": {"task"}},
				},
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"a": {ConsumerID: "a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
					"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, snapshot); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCoordinationLeaseAdapterV2AllowsIndependentConsumers(t *testing.T) {
	ctx := context.Background()
	store := newV2LeaseFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(store)
	if err != nil { t.Fatal(err) }
	a, err := adapter.Acquire(ctx, "g", "a", time.Minute)
	if err != nil { t.Fatal(err) }
	b, err := adapter.Acquire(ctx, "g", "b", time.Minute)
	if err != nil { t.Fatal(err) }
	if a.Generation != 1 || b.Generation != 1 {
		t.Fatalf("initial per-consumer generations = %d, %d; want 1, 1", a.Generation, b.Generation)
	}
	if err := adapter.Validate(ctx, a); err != nil { t.Fatal(err) }
	if err := adapter.Validate(ctx, b); err != nil { t.Fatal(err) }
	renewed, err := adapter.Renew(ctx, a, 2*time.Minute)
	if err != nil { t.Fatal(err) }
	if renewed.Generation != a.Generation { t.Fatal("renew changed generation") }
	if err := adapter.Release(ctx, renewed); err != nil { t.Fatal(err) }
	if err := adapter.Validate(ctx, renewed); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("released lease validation = %v", err)
	}
	if err := adapter.Validate(ctx, b); err != nil { t.Fatalf("releasing a invalidated b: %v", err) }
}

func TestCoordinationLeaseAdapterV2ReacquireAdvancesOnlyOwnGeneration(t *testing.T) {
	ctx := context.Background()
	store := newV2LeaseFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(store)
	first, err := adapter.Acquire(ctx, "g", "a", time.Minute)
	if err != nil { t.Fatal(err) }
	if err := adapter.Release(ctx, first); err != nil { t.Fatal(err) }
	second, err := adapter.Acquire(ctx, "g", "a", time.Minute)
	if err != nil { t.Fatal(err) }
	other, err := adapter.Acquire(ctx, "g", "b", time.Minute)
	if err != nil { t.Fatal(err) }
	if second.Generation != first.Generation+1 { t.Fatalf("generation = %d, want %d", second.Generation, first.Generation+1) }
	if other.Generation != 1 { t.Fatalf("other consumer generation = %d, want 1", other.Generation) }
	if err := adapter.Validate(ctx, first); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("old lease validate = %v", err) }
}

func TestCoordinationLeaseAdapterV2DoesNotOrphanOwnerOnReacquire(t *testing.T) {
	ctx := context.Background()
	store := newV2LeaseFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(store)
	lease, err := adapter.Acquire(ctx, "g", "a", time.Minute)
	if err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	snapshot.Owners = append(snapshot.Owners, ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "a", TaskID: "task", AssignmentEpoch: 1,
		MemberGeneration: 1, LeaseGeneration: lease.Generation,
	})
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }
	if err := adapter.Release(ctx, lease); err != nil { t.Fatal(err) }
	if _, err := adapter.Acquire(ctx, "g", "a", time.Minute); err == nil {
		t.Fatal("reacquire orphaned an existing owner token")
	}
}
