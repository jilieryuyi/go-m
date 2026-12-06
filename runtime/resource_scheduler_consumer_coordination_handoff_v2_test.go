package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newV2HandoffFixture(t *testing.T) (*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2, ResourceRecoveryTaskConsumerGroupState, map[string]ResourceRecoveryTaskEventConsumerLease, []ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	now := time.Now()
	group := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 1, Epoch: 1,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			"a": {ConsumerID: "a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
			"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
		},
		Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 1, TasksByConsumer: map[string][]string{"a": {"t1", "t2"}}},
		Rebalance: &ResourceRecoveryTaskConsumerRebalanceSnapshot{
			GroupID: "g", Epoch: 1, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
			PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{},
			GrantsByConsumer: map[string][]string{},
			Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 1, TasksByConsumer: map[string][]string{"a": {"t1", "t2"}}},
		},
	}
	leases := map[string]ResourceRecoveryTaskEventConsumerLease{
		"a": {GroupID: "g", ConsumerID: "a", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
		"b": {GroupID: "g", ConsumerID: "b", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
	}
	oldOwners := []ResourceRecoveryTaskConsumerOwnershipToken{
		{GroupID: "g", ConsumerID: "a", TaskID: "t1", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1},
		{GroupID: "g", ConsumerID: "a", TaskID: "t2", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1},
	}
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1, Groups: map[string]ResourceRecoveryTaskConsumerGroupState{"g": group},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{"g": leases},
		Owners: oldOwners, Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, initial); err != nil { t.Fatal(err) }

	next := cloneResourceRecoveryTaskConsumerGroupState(group)
	next.Revision = 2
	next.Epoch = 2
	next.Assignment = ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"a": {"t1"}, "b": {"t2"}}}
	next.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID: "g", Epoch: 2, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
		PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{},
		GrantsByConsumer: map[string][]string{},
		Assignment: cloneResourceRecoveryTaskConsumerAssignment(next.Assignment),
	}
	owners := []ResourceRecoveryTaskConsumerOwnershipToken{
		{GroupID: "g", ConsumerID: "a", TaskID: "t1", AssignmentEpoch: 2, MemberGeneration: 1, LeaseGeneration: 1},
		{GroupID: "g", ConsumerID: "b", TaskID: "t2", AssignmentEpoch: 2, MemberGeneration: 1, LeaseGeneration: 1},
	}
	return store, next, leases, owners
}

func TestCoordinationHandoffV2AtomicallyAssignsMultipleConsumers(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitHandoff(ctx, 1, group, leases, owners); err != nil { t.Fatal(err) }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 2 || got.Groups["g"].Epoch != 2 || len(got.Owners) != 2 { t.Fatalf("handoff snapshot = %+v", got) }
	ownership, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	for _, token := range owners {
		if err := ownership.CommitFenced(ctx, token, "effect-"+token.TaskID, []byte(token.ConsumerID)); err != nil { t.Fatalf("commit for %s: %v", token.ConsumerID, err) }
	}
}

func TestCoordinationHandoffV2RejectsInvalidLeaseAndStaleRevision(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	bad := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(leases))
	for k, v := range leases { bad[k] = v }
	bad["b"] = ResourceRecoveryTaskEventConsumerLease{GroupID: "g", ConsumerID: "b", Generation: 9, ExpiresAt: time.Now().Add(time.Hour)}
	if err := handoff.CommitHandoff(ctx, 1, group, bad, owners); err == nil { t.Fatal("non-current lease accepted") }
	if err := handoff.CommitHandoff(ctx, 0, group, leases, owners); err == nil { t.Fatal("stale snapshot revision accepted") }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 1 || got.Groups["g"].Epoch != 1 { t.Fatal("invalid handoff mutated snapshot") }
}

func TestCoordinationGroupAdapterV2RejectsNonAtomicAssignmentChange(t *testing.T) {
	ctx := context.Background()
	store, group, _, _ := newV2HandoffFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2(store)
	if err != nil { t.Fatal(err) }
	if _, ok, err := adapter.Load(ctx, "g"); err != nil || !ok { t.Fatalf("load = %v %v", ok, err) }
	group.Revision++
	group.Epoch++
	group.Assignment = ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"b": {"t1", "t2"}}}
	group.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID: "g", Epoch: 2, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
		PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{},
		GrantsByConsumer: map[string][]string{}, Assignment: cloneResourceRecoveryTaskConsumerAssignment(group.Assignment),
	}
	if err := adapter.CompareAndSwap(ctx, 1, group); err == nil { t.Fatal("group adapter accepted non-atomic assignment change with owner history") }
	after, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if after.Revision != 1 { t.Fatal("rejected group update mutated aggregate revision") }
}

func TestCoordinationGroupAdapterV2PreservesLeaseAndOwnerDomains(t *testing.T) {
	ctx := context.Background()
	store, _, _, _ := newV2HandoffFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2(store)
	state, _, err := adapter.Load(ctx, "g")
	if err != nil { t.Fatal(err) }
	state.Revision++
	state.Members["b"] = ResourceRecoveryTaskConsumerGroupMember{ConsumerID: "b", Generation: 1, JoinedAt: time.Now(), HeartbeatAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
	if err := adapter.CompareAndSwap(ctx, 1, state); err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if len(snapshot.Owners) != 2 || len(snapshot.Leases["g"]) != 2 { t.Fatal("group update lost lease or owner domains") }
}

func TestCoordinationHandoffV2RejectsExpiredLease(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	leases["b"] = ResourceRecoveryTaskEventConsumerLease{GroupID: "g", ConsumerID: "b", Generation: 1, ExpiresAt: time.Now().Add(-time.Minute)}
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	err := handoff.CommitHandoff(ctx, 1, group, leases, owners)
	if err == nil || errors.Is(err, context.Canceled) { t.Fatalf("expired lease error = %v", err) }
}
