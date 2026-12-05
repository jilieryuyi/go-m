package runtime

import (
	"errors"
	"testing"
	"time"
)

func TestUnsealedTaskRecoveryFailsClosedUntilProducerPublishesManifest(t *testing.T) {
	now := time.Now().UTC()
	run, err := NewTableIncrementalExecutionRun("crash-window-run", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", time.Hour)
	if err != nil || !ok { t.Fatalf("claim lease: ok=%v err=%v", ok, err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	operations := []TableIncrementalTaskOperationInput{
		{Identity:"rows", Result:[]byte("payload")},
		{Identity:"schema", Result:[]byte("schema")},
	}
	failure := errors.New("simulated crash before manifest publication")
	if _, err := run.CommitTaskExecutionOperations(results, failingTaskCompletionManifestPublisher{err:failure}, lease, operations, now); !errors.Is(err, failure) {
		t.Fatalf("expected simulated publication interruption, got %v", err)
	}
	sink := NewMemoryTableIncrementalTransactionalSink()
	checkpoints := NewTableIncrementalExecutionMemoryStore()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{Run:run, Results:results, Sink:sink, Checkpoints:checkpoints, CompletionManifests:manifests}
	if _, err := coordinator.ReconcileCommittedRun(now.Add(time.Second)); err == nil {
		t.Fatal("recovery accepted committed operations without a completion manifest")
	}
	if got := run.Snapshot().Tasks[0].State; got != TableIncrementalTaskRunning {
		t.Fatalf("unsealed task state=%q; recovery must not promote it", got)
	}
	if _, err := run.CommitTaskExecutionOperations(results, manifests, lease, operations, now.Add(2*time.Second)); err != nil {
		t.Fatalf("producer retry did not seal task: %v", err)
	}
	receipts, err := coordinator.ReconcileCommittedRun(now.Add(3*time.Second))
	if err != nil { t.Fatal(err) }
	if len(receipts) != 2 { t.Fatalf("recovery receipts=%d want=2", len(receipts)) }
	if got := run.Snapshot().Tasks[0].State; got != TableIncrementalTaskSucceeded {
		t.Fatalf("task state=%q after sealed recovery", got)
	}
}
