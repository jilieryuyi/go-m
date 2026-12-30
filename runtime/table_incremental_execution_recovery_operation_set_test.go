package runtime

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestRecoveryCoordinatorSingleTaskPathRejectsMultiOperationTask(t *testing.T) {
	coordinator, _, _, lease := prepareAuditFixture(t, "single-path-multi-operation", "rows", "schema")

	_, err := coordinator.ReconcileCommittedTask(lease.PlanNodeID, "rows", time.Now().UTC())
	if err == nil {
		t.Fatal("single-task recovery accepted only one operation from a multi-operation task")
	}
	if state, _ := incrementalTaskState(coordinator.Run, lease.PlanNodeID); state == TableIncrementalTaskSucceeded {
		t.Fatal("multi-operation task was marked succeeded by single-operation recovery")
	}
	key, keyErr := TableIncrementalTaskIdempotencyKey(lease.RunID, lease.PlanNodeID, "rows")
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	if _, _, loadErr := coordinator.Sink.(*MemoryTableIncrementalTransactionalSink).Load(key); !errors.Is(loadErr, os.ErrNotExist) {
		t.Fatalf("single-task recovery published a partial operation before rejecting task: %v", loadErr)
	}
}

func TestRecoveryCoordinatorSingleTaskPathRejectsManifestMismatchForLegacySingleOperation(t *testing.T) {
	run, results, lease, now := prepareCommittedRecovery(t, "single-path-manifest-mismatch")
	key, err := TableIncrementalTaskIdempotencyKey(lease.RunID, lease.PlanNodeID, "write-output")
	if err != nil {
		t.Fatal(err)
	}
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run,
		Results: results,
		Sink: NewMemoryTableIncrementalTransactionalSink(),
		Checkpoints: NewTableIncrementalExecutionMemoryStore(),
		CompletionManifests: fixedTaskCompletionManifestStore{
			manifest: TableIncrementalTaskCompletionManifest{
				RunID: lease.RunID,
				PlanNodeID: lease.PlanNodeID,
				OperationKeys: []string{key, "unexpected-extra-operation"},
			},
		},
	}
	if _, err := coordinator.ReconcileCommittedTask(lease.PlanNodeID, "write-output", now.Add(2*time.Second)); err == nil {
		t.Fatal("single-operation recovery accepted a manifest with an extra operation key")
	}
	if state, _ := incrementalTaskState(run, lease.PlanNodeID); state == TableIncrementalTaskSucceeded {
		t.Fatal("task was marked succeeded after manifest mismatch")
	}
}
