package runtime

import (
	"sync"
	"testing"
	"time"
)

func TestRecoveryCoordinatorSerializesConcurrentReconciliation(t *testing.T) {
	run, results, lease, now := prepareCommittedRecovery(t, "coordinator-concurrent-reconcile")
	sink := NewMemoryTableIncrementalTransactionalSink()
	checkpoints := NewTableIncrementalExecutionMemoryStore()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run, Results: results, Sink: sink, Checkpoints: checkpoints,
	}

	const callers = 12
	start := make(chan struct{})
	type outcome struct {
		receipt TableIncrementalExecutionRecoveryReceipt
		err     error
	}
	outcomes := make(chan outcome, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			receipt, err := coordinator.ReconcileCommittedTask(
				lease.PlanNodeID,
				"write-output",
				now.Add(time.Duration(i+2)*time.Second),
			)
			outcomes <- outcome{receipt: receipt, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(outcomes)

	applied, duplicates := 0, 0
	for result := range outcomes {
		if result.err != nil {
			t.Fatalf("concurrent reconciliation failed: %v", result.err)
		}
		if !result.receipt.TaskMarkedSucceeded || !result.receipt.CheckpointSaved {
			t.Fatalf("reconciliation did not finish all durable stages: %#v", result.receipt)
		}
		if result.receipt.Sink.Applied {
			applied++
		}
		if result.receipt.Sink.Duplicate {
			duplicates++
		}
	}
	if applied != 1 || duplicates != callers-1 {
		t.Fatalf("sink outcomes applied=%d duplicate=%d; want 1 and %d", applied, duplicates, callers-1)
	}

	snapshot, err := checkpoints.Load(lease.RunID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range snapshot.Tasks {
		if task.PlanNodeID == lease.PlanNodeID {
			if task.State != TableIncrementalTaskSucceeded {
				t.Fatalf("checkpoint task state=%q, want succeeded", task.State)
			}
			return
		}
	}
	t.Fatalf("task %q missing from final checkpoint", lease.PlanNodeID)
}
