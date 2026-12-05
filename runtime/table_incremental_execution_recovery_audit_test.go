package runtime

import (
	"errors"
	"os"
	"sort"
	"testing"
	"time"
)

func prepareAuditFixture(t *testing.T, runID string, operationIDs ...string) (*TableIncrementalExecutionRecoveryCoordinator, *MemoryTableIncrementalTaskResultStore, *MemoryTableIncrementalTaskCompletionManifestStore, TableIncrementalTaskLease) {
	t.Helper()
	run, err := NewTableIncrementalExecutionRun(runID, incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	lease, ok, err := run.ClaimReadyTaskWithLease("audit-worker", time.Hour)
	if err != nil || !ok { t.Fatalf("claim lease: ok=%v err=%v", ok, err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	inputs := make([]TableIncrementalTaskOperationInput, 0, len(operationIDs))
	for _, id := range operationIDs { inputs = append(inputs, TableIncrementalTaskOperationInput{Identity:id, Result:[]byte("result:"+id)}) }
	if _, err := run.CommitTaskExecutionOperations(results, manifests, lease, inputs, now); err != nil { t.Fatal(err) }
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run:run, Results:results, Sink:NewMemoryTableIncrementalTransactionalSink(),
		Checkpoints:NewTableIncrementalExecutionMemoryStore(), CompletionManifests:manifests,
	}
	return coordinator, results, manifests, lease
}

func TestAuditCommittedRunReportsExactManifestOperationSet(t *testing.T) {
	coordinator, _, _, lease := prepareAuditFixture(t, "audit-valid", "rows", "schema")
	report, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	if report.RunID != lease.RunID || report.CommittedOperationCount != 2 || len(report.Tasks) != 1 {
		t.Fatalf("unexpected audit report: %#v", report)
	}
	if report.Tasks[0].PlanNodeID != lease.PlanNodeID || report.Tasks[0].OperationCount != 2 {
		t.Fatalf("unexpected task audit entry: %#v", report.Tasks[0])
	}
	if !sort.StringsAreSorted(report.Tasks[0].OperationKeys) { t.Fatalf("audit keys are not sorted: %v", report.Tasks[0].OperationKeys) }
	// Auditing is observational: it must not apply output or mutate scheduler state.
	if state, _ := incrementalTaskState(coordinator.Run, lease.PlanNodeID); state != TableIncrementalTaskRunning {
		t.Fatalf("audit changed scheduler task state to %q", state)
	}
	for _, key := range report.Tasks[0].OperationKeys {
		if _, _, err := coordinator.Sink.(*MemoryTableIncrementalTransactionalSink).Load(key); !errors.Is(err, os.ErrNotExist) { t.Fatalf("audit wrote to sink for %q: %v", key, err) }
	}
}

func TestAuditCommittedRunRejectsMissingManifestEvenForSingleOperation(t *testing.T) {
	coordinator, _, _, lease := prepareAuditFixture(t, "audit-missing", "one")
	coordinator.CompletionManifests = NewMemoryTableIncrementalTaskCompletionManifestStore()
	if _, err := coordinator.AuditCommittedRun(); err == nil {
		t.Fatal("strict audit accepted a committed task without a manifest")
	}
	if state, _ := incrementalTaskState(coordinator.Run, lease.PlanNodeID); state != TableIncrementalTaskRunning {
		t.Fatalf("failed audit mutated scheduler state to %q", state)
	}
}

func TestAuditCommittedRunRejectsManifestWithMissingOrExtraKeys(t *testing.T) {
	for _, tc := range []struct{name string; keys []string}{
		{name:"missing", keys:[]string{"only-one"}},
		{name:"extra", keys:[]string{"one","two","three"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coordinator, _, manifests, lease := prepareAuditFixture(t, "audit-"+tc.name, "one", "two")
			if err := manifests.PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest{
				RunID:lease.RunID, PlanNodeID:lease.PlanNodeID, OperationKeys:tc.keys,
			}); err == nil {
				t.Fatal("immutable manifest store unexpectedly replaced published manifest")
			}
			// Build an isolated journal/manifest pair to model on-disk corruption
			// or a foreign store implementation returning a divergent manifest.
			coordinator.CompletionManifests = fixedTaskCompletionManifestStore{manifest:TableIncrementalTaskCompletionManifest{
				RunID:lease.RunID, PlanNodeID:lease.PlanNodeID, OperationKeys:tc.keys,
			}}
			if _, err := coordinator.AuditCommittedRun(); err == nil {
				t.Fatalf("audit accepted %s manifest keys", tc.name)
			}
		})
	}
}

type fixedTaskCompletionManifestStore struct { manifest TableIncrementalTaskCompletionManifest }
func (s fixedTaskCompletionManifestStore) LoadTaskCompletionManifest(runID, planNodeID string) (TableIncrementalTaskCompletionManifest, error) {
	if s.manifest.RunID != runID || s.manifest.PlanNodeID != planNodeID { return TableIncrementalTaskCompletionManifest{}, errAuditManifestNotFound }
	out := s.manifest
	out.OperationKeys = append([]string(nil), out.OperationKeys...)
	return out, nil
}

var errAuditManifestNotFound = auditManifestNotFoundError{}
type auditManifestNotFoundError struct{}
func (auditManifestNotFoundError) Error() string { return "audit test manifest not found" }


func TestAuditCommittedRunWaitsForActiveProducerCommitGate(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "audit-gate", "one", "two")
	coordinator.Run.operationCommitGate.RLock()
	done := make(chan error, 1)
	go func() {
		_, err := coordinator.AuditCommittedRun()
		done <- err
	}()
	select {
	case err := <-done:
		coordinator.Run.operationCommitGate.RUnlock()
		t.Fatalf("audit passed an active producer gate: %v", err)
	case <-time.After(25 * time.Millisecond):
		// The audit is blocked on the producer's shared gate as intended.
	}
	coordinator.Run.operationCommitGate.RUnlock()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("audit after producer gate release: %v", err) }
	case <-time.After(time.Second):
		t.Fatal("audit did not resume after producer gate release")
	}
}

func TestAuditCommittedRunProducesStableVersionedSnapshotDigest(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "audit-digest", "rows", "schema")
	first, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	second, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	if first.SnapshotVersion != 1 || len(first.SnapshotDigest) != 64 {
		t.Fatalf("invalid snapshot identity: version=%d digest=%q", first.SnapshotVersion, first.SnapshotDigest)
	}
	if first.SnapshotDigest != second.SnapshotDigest {
		t.Fatalf("unchanged audit produced different digests: %q != %q", first.SnapshotDigest, second.SnapshotDigest)
	}
}
