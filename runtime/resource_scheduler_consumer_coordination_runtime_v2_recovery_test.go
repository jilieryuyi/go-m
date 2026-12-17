package runtime

import (
	"context"
	"testing"
	"time"
)

func TestCoordinationRuntimeV2CommitRecoveryRebalanceTakesOverExpiredLease(t *testing.T) {
	ctx := context.Background()
	store, _, _, _ := newV2HandoffFixture(t)
	runtime, err := NewResourceRecoveryTaskConsumerCoordinationRuntimeV2(store)
	if err != nil { t.Fatal(err) }
	initial, ok, err := runtime.Coordinator.Load(ctx, "g")
	if err != nil || !ok { t.Fatalf("load initial group: %v, %v", ok, err) }
	plan, err := PlanResourceRecoveryTaskConsumerAssignment(
		"g", 2, []string{"a", "b"}, []string{"t1", "t2"}, &initial.Assignment,
	)
	if err != nil { t.Fatal(err) }
	begun, err := runtime.Coordinator.Begin(ctx, initial.Revision, plan)
	if err != nil { t.Fatal(err) }
	ready := begun
	for consumerID, tasks := range begun.Rebalance.PendingRevocations {
		for _, taskID := range tasks {
			ready, err = runtime.Coordinator.AcknowledgeRevoke(ctx, ready.Revision, "g", consumerID, taskID, 2)
			if err != nil { t.Fatal(err) }
		}
	}
	if ready.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("rebalance not ready: %v", ready.Rebalance.Phase) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	expired := snapshot.Leases["g"]["a"]
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	expired.UpdatedAt = time.Now().Add(-2*time.Minute)
	snapshot.Leases["g"]["a"] = expired
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	committed, err := runtime.CommitRecoveryRebalance(ctx, ready.Revision, "g", 2, time.Hour)
	if err != nil { t.Fatalf("commit recovery rebalance: %v", err) }
	if committed.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted { t.Fatalf("phase = %v", committed.Rebalance.Phase) }
	after, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if after.Leases["g"]["a"].Generation != 2 { t.Fatalf("expired lease generation = %d", after.Leases["g"]["a"].Generation) }
	if len(after.Owners) != 2 { t.Fatalf("owner count = %d", len(after.Owners)) }
	for _, owner := range after.Owners {
		if owner.AssignmentEpoch != 2 { t.Fatalf("owner epoch = %d", owner.AssignmentEpoch) }
		if err := runtime.Ownership.CommitFenced(ctx, owner, "recovered-"+owner.TaskID, []byte(owner.ConsumerID)); err != nil {
			t.Fatalf("new owner could not commit: %v", err)
		}
	}
}
