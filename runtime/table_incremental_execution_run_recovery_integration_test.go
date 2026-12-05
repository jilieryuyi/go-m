package runtime

import (
	"testing"
	"time"
)

func TestReconcileCommittedRunRepairsDependenciesAndCheckpointsOnce(t *testing.T) {
	now := time.Unix(500, 0).UTC()
	run, err := NewTableIncrementalExecutionRun("run-recovery-all", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	for _, item := range []struct{ node, key string }{
		{"join", "z-join"}, {"right", "m-right"}, {"source", "a-source"}, {"left", "b-left"},
	} {
		lease := TableIncrementalTaskLease{
			RunID: "run-recovery-all", PlanNodeID: item.node, WorkerID: "recovered-worker",
			Token: 1, ExpiresAt: now.Add(time.Hour),
		}
		if _, _, err := results.Begin(lease, item.key, now); err != nil { t.Fatal(err) }
		if _, err := results.Commit(lease, item.key, []byte("output:"+item.node), now); err != nil { t.Fatal(err) }
	}
	sink := NewMemoryTableIncrementalTransactionalSink()
	checkpoints := NewTableIncrementalExecutionMemoryStore()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run, Results: results, Sink: sink, Checkpoints: checkpoints,
	}
	receipts, err := coordinator.ReconcileCommittedRun(now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if len(receipts) != 4 { t.Fatalf("recovered %d tasks, want 4", len(receipts)) }
	if got := run.Snapshot().State; got != TableIncrementalRunSucceeded {
		t.Fatalf("run state = %q, want succeeded", got)
	}
	snapshot, err := checkpoints.Load("run-recovery-all")
	if err != nil { t.Fatal(err) }
	if snapshot.State != TableIncrementalRunSucceeded {
		t.Fatalf("checkpoint state = %q", snapshot.State)
	}
	for _, receipt := range receipts {
		if receipt.Sink.PayloadHash != sinkPayloadHash(receipt.Result.Result) {
			t.Fatalf("invalid sink receipt for %q", receipt.PlanNodeID)
		}
	}
	replayed, err := coordinator.ReconcileCommittedRun(now.Add(2 * time.Second))
	if err != nil { t.Fatal(err) }
	if len(replayed) != 4 { t.Fatalf("replayed %d tasks, want 4", len(replayed)) }
	for _, receipt := range replayed {
		if !receipt.Sink.Duplicate { t.Fatalf("task %q was not deduplicated on replay", receipt.PlanNodeID) }
	}
}
