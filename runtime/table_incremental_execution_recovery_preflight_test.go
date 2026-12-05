package runtime

import (
	"testing"
	"time"
)

func TestRecoveryPreflightValidatesCheckpointJournalAndManifestWithoutSideEffects(t *testing.T) {
	coordinator, _, _, lease := prepareAuditFixture(t, "preflight-valid", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	before := coordinator.Run.Snapshot()
	report, err := coordinator.PreflightRecovery()
	if err != nil { t.Fatal(err) }
	if !report.Ready || report.CommittedRecordCount != 2 || report.CommittedTaskCount != 1 ||
		report.RecoverableCommittedTaskCount != 1 || report.AlreadyReconciledTaskCount != 0 ||
		report.JournalRecordCount != 2 || report.AuditDigest == "" || report.JournalDigest == "" {
		t.Fatalf("unexpected preflight report: %#v", report)
	}
	after := coordinator.Run.Snapshot()
	if before.UpdatedAt != after.UpdatedAt || before.Tasks[0].State != after.Tasks[0].State {
		t.Fatal("preflight mutated scheduler state")
	}
	for _, key := range report.UnresolvedOperationKeys {
		t.Fatalf("committed journal unexpectedly marked unresolved: %s", key)
	}
	if lease.PlanNodeID != before.Tasks[0].PlanNodeID { t.Fatal("fixture task identity mismatch") }
	sink := coordinator.Sink.(*MemoryTableIncrementalTransactionalSink)
	for _, task := range before.Tasks {
		if task.PlanNodeID != lease.PlanNodeID { continue }
		for _, operation := range report.AuditDigest {
			_ = operation
		}
	}
	for _, operationKey := range report.UnresolvedOperationKeys {
		if _, _, err := sink.Load(operationKey); err == nil { t.Fatalf("preflight unexpectedly wrote sink key %s", operationKey) }
	}
	for _, task := range reportAuditOperationKeysForTest(t, coordinator) {
		if _, _, err := sink.Load(task); err == nil { t.Fatalf("preflight unexpectedly wrote sink key %s", task) }
	}
}

func TestRecoveryPreflightBlocksWhenCheckpointIsMissing(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "preflight-no-checkpoint", "one")
	report, err := coordinator.PreflightRecovery()
	if err != nil { t.Fatal(err) }
	if report.Ready { t.Fatal("preflight accepted missing checkpoint") }
	if len(report.Issues) == 0 { t.Fatal("missing checkpoint did not produce a diagnostic") }
}

func TestRecoveryPreflightBlocksUnresolvedJournalOperations(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("preflight-executing", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", time.Minute)
	if err != nil || !ok { t.Fatalf("claim: ok=%v err=%v", ok, err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	if _, _, err := run.BeginTaskExecutionResult(results, lease, "unfinished", time.Now().UTC()); err != nil { t.Fatal(err) }
	checkpoints := NewTableIncrementalExecutionMemoryStore()
	if err := run.Checkpoint(checkpoints); err != nil { t.Fatal(err) }
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run:run, Results:results, Sink:NewMemoryTableIncrementalTransactionalSink(),
		Checkpoints:checkpoints, CompletionManifests:NewMemoryTableIncrementalTaskCompletionManifestStore(),
	}
	report, err := coordinator.PreflightRecovery()
	if err != nil { t.Fatal(err) }
	if report.Ready || report.ExecutingRecordCount != 1 || len(report.UnresolvedOperationKeys) != 1 {
		t.Fatalf("unresolved operation was not blocked: %#v", report)
	}
}

func reportAuditOperationKeysForTest(t *testing.T, coordinator *TableIncrementalExecutionRecoveryCoordinator) []string {
	t.Helper()
	audit, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	keys := make([]string, 0)
	for _, task := range audit.Tasks { keys = append(keys, task.OperationKeys...) }
	return keys
}
