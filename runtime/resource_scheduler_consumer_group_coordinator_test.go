package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func coordinatorTestPlan(t *testing.T) ResourceRecoveryTaskConsumerAssignmentPlan {
	t.Helper()
	previous := &ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}
	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 2, []string{"a","b"}, []string{"t1","t2"}, previous)
	if err != nil { t.Fatal(err) }
	return plan
}

func TestDurableRebalanceSurvivesRestartAndCommitsAfterRevokes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "groups.json")
	store, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if started.Revision != 2 || started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalancePreparing { t.Fatalf("started=%+v",started) }
	if _, err := coordinator.Grants(ctx, "g", "b", 2); err == nil { t.Fatal("grants visible before commit") }

	// Simulate process restart by reopening the durable file and coordinator.
	reopened, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	coordinator, _ = NewResourceRecoveryTaskConsumerGroupCoordinator(reopened)
	pending := started.Rebalance.PendingRevocations
	if countResourceRecoveryTaskConsumerPending(*started.Rebalance) == 0 { t.Fatal("test plan expected a revoke") }
	for member, tasks := range pending {
		for _, task := range tasks {
			started, err = coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", member, task, 2)
			if err != nil { t.Fatal(err) }
		}
	}
	if started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("phase=%v",started.Rebalance.Phase) }
	started, err = coordinator.Commit(ctx, started.Revision, "g", 2)
	if err != nil { t.Fatal(err) }
	if started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted || started.Assignment.Epoch != 2 { t.Fatalf("committed=%+v",started) }
	grants, err := coordinator.Grants(ctx, "g", "b", 2)
	if err != nil { t.Fatal(err) }
	if len(grants) != 1 || grants[0] != "t2" { t.Fatalf("grants=%v, want [t2]", grants) }
	if _, err := coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", "a", "invented", 2); err == nil { t.Fatal("unknown revoke acknowledgment accepted") }
}

func TestDurableRebalanceCASConflictAndAbort(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if _, err := coordinator.Abort(ctx, started.Revision-1, "g", 2); err == nil { t.Fatal("stale revision abort accepted") }
	aborted, err := coordinator.Abort(ctx, started.Revision, "g", 2)
	if err != nil { t.Fatal(err) }
	if aborted.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceAborted { t.Fatalf("phase=%v",aborted.Rebalance.Phase) }
	if _, err := coordinator.Commit(ctx, aborted.Revision, "g", 2); err == nil { t.Fatal("aborted rebalance committed") }
}

func TestDurableRebalanceRejectsConcurrentBeginAndStaleEpoch(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if _, err := coordinator.Begin(ctx, started.Revision, coordinatorTestPlan(t)); err == nil { t.Fatal("overlapping rebalance accepted") }
	if _, err := coordinator.Commit(ctx, started.Revision, "g", 1); err == nil { t.Fatal("stale epoch accepted") }
	if !started.UpdatedAt.IsZero() && started.UpdatedAt.Before(time.Time{}) { t.Fatal("unreachable timestamp check") }
}
