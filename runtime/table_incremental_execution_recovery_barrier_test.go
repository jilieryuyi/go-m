package runtime

import (
	"context"
	"testing"
	"time"
)

func TestRecoveryEntryPointsShareRunRecoveryBarrier(t *testing.T) {
	tests := []struct {
		name string
		run func(*TableIncrementalExecutionRecoveryCoordinator) error
	}{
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
			run, results, sink, checkpoints, manifests := prepareMultiOperationRecovery(t, "shared-recovery-gate-"+test.name)
			coordinator := &TableIncrementalExecutionRecoveryCoordinator{
				Run: run, Results: results, Sink: sink, Checkpoints: checkpoints, CompletionManifests: manifests,
			}

			run.recoveryExecutionGate.Lock()
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				close(started)
				done <- test.run(coordinator)
			}()
			<-started
			select {
			case err := <-done:
				run.recoveryExecutionGate.Unlock()
				t.Fatalf("recovery entry point bypassed shared barrier: %v", err)
			case <-time.After(25 * time.Millisecond):
			}
			run.recoveryExecutionGate.Unlock()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("recovery after barrier release: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("recovery did not resume after barrier release")
			}
		})
	}
}
