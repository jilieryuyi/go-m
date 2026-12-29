package runtime

import (
	"context"
	"testing"
	"time"
)

func TestRecoveryEntryPointsWaitForProducerOperationCommitGate(t *testing.T) {
	tests := []struct {
		name string
		wantErr bool
		run func(*TableIncrementalExecutionRecoveryCoordinator) error
	}{
		{
			name: "single-task",
			wantErr: true,
			run: func(c *TableIncrementalExecutionRecoveryCoordinator) error {
				_, err := c.ReconcileCommittedTask("source", "op-a", time.Unix(1300, 0).UTC())
				return err
			},
		},
		{
			name: "run-wide",
			run: func(c *TableIncrementalExecutionRecoveryCoordinator) error {
				_, err := c.ReconcileCommittedRun(time.Unix(1300, 0).UTC())
				return err
			},
		},
		{
			name: "run-wide-concurrent",
			run: func(c *TableIncrementalExecutionRecoveryCoordinator) error {
				_, err := c.ReconcileCommittedRunConcurrent(context.Background(), time.Unix(1300, 0).UTC(), 2)
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var coordinator *TableIncrementalExecutionRecoveryCoordinator
			if test.name == "single-task" {
				coordinator, _, _, _ = prepareAuditFixture(t, "producer-gate-"+test.name, "op-a", "op-b")
			} else {
				run, results, sink, checkpoints, manifests := prepareMultiOperationRecovery(t, "producer-gate-"+test.name)
				coordinator = &TableIncrementalExecutionRecoveryCoordinator{
					Run: run, Results: results, Sink: sink, Checkpoints: checkpoints, CompletionManifests: manifests,
				}
			}
			run := coordinator.Run
			run.operationCommitGate.RLock()
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				close(started)
				done <- test.run(coordinator)
			}()
			<-started
			select {
			case err := <-done:
				run.operationCommitGate.RUnlock()
				t.Fatalf("recovery observed an active producer batch: %v", err)
			case <-time.After(25 * time.Millisecond):
			}
			run.operationCommitGate.RUnlock()
			select {
			case err := <-done:
				if test.wantErr && err == nil {
					t.Fatal("single-task recovery unexpectedly accepted a multi-operation task")
				}
				if !test.wantErr && err != nil {
					t.Fatalf("recovery after producer batch completed: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("recovery did not resume after producer batch completed")
			}
		})
	}
}
