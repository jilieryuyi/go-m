package runtime

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func handoffFixture(t *testing.T) (ResourceRecoveryTaskConsumerCoordinationSnapshot, ResourceRecoveryTaskConsumerGroupState, ResourceRecoveryTaskEventConsumerLease, []ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	now := time.Now()
	oldToken := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "worker-a", TaskID: "task-a",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	payload := []byte("already committed")
	base := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1, UpdatedAt: now,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"worker-a": {ConsumerID: "worker-a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
					"worker-b": {ConsumerID: "worker-b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {GroupID: "g", ConsumerID: "worker-a", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{oldToken},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{{
			GroupID: "g", TaskID: "task-a", EffectID: "effect-before-handoff",
			ConsumerID: "worker-a", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
			Payload: payload, PayloadHash: sha256.Sum256(payload), CommittedAt: now,
		}},
	}
	nextGroup := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 2, Epoch: 2, UpdatedAt: now,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			"worker-b": {ConsumerID: "worker-b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
		},
		Assignment: ResourceRecoveryTaskConsumerAssignment{
			GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"worker-b": {"task-a"}},
		},
		Rebalance: &ResourceRecoveryTaskConsumerRebalanceSnapshot{
			GroupID: "g", Epoch: 2, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
			Assignment: ResourceRecoveryTaskConsumerAssignment{
				GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"worker-b": {"task-a"}},
			},
		},
	}
	nextLease := ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "worker-b", Generation: 2,
		ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	nextOwners := []ResourceRecoveryTaskConsumerOwnershipToken{{
		GroupID: "g", ConsumerID: "worker-b", TaskID: "task-a",
		AssignmentEpoch: 2, MemberGeneration: 1, LeaseGeneration: 2,
	}}
	return base, nextGroup, nextLease, nextOwners
}

func TestCoordinationHandoffCommitsGroupLeaseAndOwnersAtomically(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	base, group, lease, owners := handoffFixture(t)
	if err := store.CompareAndSwap(ctx, 0, base); err != nil {
		t.Fatal(err)
	}
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := handoff.CommitHandoff(ctx, base.Revision, group, lease, owners); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 2 || got.Groups["g"].Epoch != 2 || got.Leases["g"].ConsumerID != "worker-b" ||
		got.Leases["g"].Generation != 2 || len(got.Owners) != 1 || got.Owners[0].ConsumerID != "worker-b" {
		t.Fatalf("handoff did not commit all domains together: %+v", got)
	}
	if len(got.Effects) != 1 || got.Effects[0].EffectID != "effect-before-handoff" {
		t.Fatalf("handoff discarded effect history: %+v", got.Effects)
	}
	ownership, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	if err := ownership.CommitFenced(ctx, ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "worker-a", TaskID: "task-a",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}, "late-effect", []byte("must fail")); err == nil {
		t.Fatal("old owner committed after atomic handoff")
	}
	if err := ownership.CommitFenced(ctx, owners[0], "new-effect", []byte("accepted")); err != nil {
		t.Fatalf("new owner could not commit after handoff: %v", err)
	}
}

func TestCoordinationHandoffRejectsStaleGlobalRevisionWithoutMutation(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	base, group, lease, owners := handoffFixture(t)
	if err := store.CompareAndSwap(ctx, 0, base); err != nil {
		t.Fatal(err)
	}
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStore(store)
	other := cloneResourceRecoveryTaskConsumerCoordinationSnapshot(base)
	other.Revision = 2
	if err := store.CompareAndSwap(ctx, 1, other); err != nil {
		t.Fatal(err)
	}
	if err := handoff.CommitHandoff(ctx, 1, group, lease, owners); err == nil {
		t.Fatal("stale handoff revision was accepted")
	}
	got, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 2 || got.Leases["g"].ConsumerID != "worker-a" || got.Groups["g"].Epoch != 1 {
		t.Fatalf("stale handoff partially mutated state: %+v", got)
	}
}

func TestCoordinationHandoffRejectsMismatchedOwnerAndLease(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	base, group, lease, owners := handoffFixture(t)
	if err := store.CompareAndSwap(ctx, 0, base); err != nil {
		t.Fatal(err)
	}
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStore(store)
	owners[0].LeaseGeneration++
	if err := handoff.CommitHandoff(ctx, base.Revision, group, lease, owners); err == nil {
		t.Fatal("mismatched owner lease generation was accepted")
	}
	got, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 1 || got.Leases["g"].ConsumerID != "worker-a" {
		t.Fatal("invalid handoff changed persisted state")
	}
}

func TestCoordinationHandoffRejectsMultiLeaseHolderAssignment(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	base, group, lease, owners := handoffFixture(t)
	if err := store.CompareAndSwap(ctx, 0, base); err != nil {
		t.Fatal(err)
	}
	group.Assignment.TasksByConsumer["worker-c"] = []string{"task-b"}
	if err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreMust(store).CommitHandoff(ctx, base.Revision, group, lease, owners); err == nil {
		t.Fatal("assignment with multiple lease holders was accepted by single-lease schema")
	}
}

func NewResourceRecoveryTaskConsumerCoordinationHandoffStoreMust(store ResourceRecoveryTaskConsumerCoordinationStore) *ResourceRecoveryTaskConsumerCoordinationHandoffStore {
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStore(store)
	if err != nil {
		panic(err)
	}
	return adapter
}
