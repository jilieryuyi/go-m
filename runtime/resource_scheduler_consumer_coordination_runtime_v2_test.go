package runtime

import (
	"context"
	"testing"
	"time"
)

func TestCoordinationRuntimeV2EndToEndCooperativeHandoff(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	runtime, err := NewMemoryResourceRecoveryTaskConsumerCoordinationRuntimeV2()
	if err != nil { t.Fatal(err) }
	oldAssignment := ResourceRecoveryTaskConsumerAssignment{
		GroupID: "g", Epoch: 1, TasksByConsumer: map[string][]string{"a": {"t1", "t2"}},
	}
	initialGroup := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 1, Epoch: 1, UpdatedAt: now,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			"a": {ConsumerID: "a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
			"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
		},
		Assignment: oldAssignment,
		Rebalance: &ResourceRecoveryTaskConsumerRebalanceSnapshot{
			GroupID: "g", Epoch: 1, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
			PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{},
			GrantsByConsumer: map[string][]string{}, Assignment: cloneResourceRecoveryTaskConsumerAssignment(oldAssignment),
		},
	}
	oldA := ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "g", ConsumerID: "a", TaskID: "t1", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1}
	oldB := ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "g", ConsumerID: "a", TaskID: "t2", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1}
	leaseA := ResourceRecoveryTaskEventConsumerLease{GroupID: "g", ConsumerID: "a", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now}
	leaseB := ResourceRecoveryTaskEventConsumerLease{GroupID: "g", ConsumerID: "b", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now}
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{"g": initialGroup},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{"g": {"a": leaseA, "b": leaseB}},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{oldA, oldB},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := runtime.Store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }

	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 2, []string{"a", "b"}, []string{"t1", "t2"}, &oldAssignment)
	if err != nil { t.Fatal(err) }
	begun, err := runtime.Coordinator.Begin(ctx, 1, plan)
	if err != nil { t.Fatal(err) }
	if begun.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalancePreparing { t.Fatalf("begin phase = %v", begun.Rebalance.Phase) }
	ready, err := runtime.Coordinator.AcknowledgeRevoke(ctx, begun.Revision, "g", "a", "t2", 2)
	if err != nil { t.Fatal(err) }
	if ready.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("ack phase = %v", ready.Rebalance.Phase) }

	tokens := []ResourceRecoveryTaskConsumerOwnershipToken{
		{GroupID: "g", ConsumerID: "a", TaskID: "t1", AssignmentEpoch: 2, MemberGeneration: 1, LeaseGeneration: 1},
		{GroupID: "g", ConsumerID: "b", TaskID: "t2", AssignmentEpoch: 2, MemberGeneration: 1, LeaseGeneration: 1},
	}
	committed, err := runtime.CommitRebalance(ctx, ready.Revision, "g", 2, tokens)
	if err != nil { t.Fatal(err) }
	if committed.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted || committed.Assignment.Epoch != 2 {
		t.Fatalf("committed state = %+v", committed)
	}
	if err := runtime.Ownership.CommitFenced(ctx, oldB, "late", []byte("stale")); err == nil {
		t.Fatal("old owner committed after v2 handoff")
	}
	for _, token := range tokens {
		if err := runtime.Ownership.CommitFenced(ctx, token, "effect-"+token.TaskID, []byte(token.ConsumerID)); err != nil {
			t.Fatalf("new owner %s failed to commit: %v", token.ConsumerID, err)
		}
	}
	got, err := runtime.Store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 6 || len(got.Owners) != 2 || len(got.Effects) != 2 {
		t.Fatalf("unexpected integrated snapshot revision=%d owners=%d effects=%d", got.Revision, len(got.Owners), len(got.Effects))
	}
}

func TestCoordinationRuntimeV2FileFactoryReopensPersistedState(t *testing.T) {
	path := t.TempDir()+"/coordination-v2.json"
	first, err := NewFileResourceRecoveryTaskConsumerCoordinationRuntimeV2(path)
	if err != nil { t.Fatal(err) }
	now := time.Now()
	group := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "persisted", Revision: 1, Epoch: 1, UpdatedAt: now,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{},
		Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "persisted", Epoch: 1, TasksByConsumer: map[string][]string{}},
	}
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1, Groups: map[string]ResourceRecoveryTaskConsumerGroupState{"persisted": group},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{}, Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := first.Store.CompareAndSwap(context.Background(), 0, initial); err != nil { t.Fatal(err) }
	second, err := NewFileResourceRecoveryTaskConsumerCoordinationRuntimeV2(path)
	if err != nil { t.Fatal(err) }
	loaded, ok, err := second.Groups.Load(context.Background(), "persisted")
	if err != nil || !ok || loaded.Revision != 1 { t.Fatalf("reopened group = %+v, %v, %v", loaded, ok, err) }
}
