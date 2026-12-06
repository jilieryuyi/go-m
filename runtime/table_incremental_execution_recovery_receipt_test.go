package runtime

import (
	"errors"
	"os"
	"testing"
	"time"
)

type malformedRecoveryReceiptSink struct {
	applied   bool
	duplicate bool
}

func (s malformedRecoveryReceiptSink) Apply(key string, token uint64, payload []byte) (TableIncrementalSinkReceipt, error) {
	return TableIncrementalSinkReceipt{
		IdempotencyKey: key,
		FencingToken:   token,
		PayloadHash:    sinkPayloadHash(payload),
		Applied:        s.applied,
		Duplicate:      s.duplicate,
	}, nil
}

func (s malformedRecoveryReceiptSink) Load(string) (TableIncrementalSinkReceipt, []byte, error) {
	return TableIncrementalSinkReceipt{}, nil, os.ErrNotExist
}

func TestRecoveryCoordinatorRejectsSinkReceiptWithoutSingleOutcome(t *testing.T) {
	tests := []struct {
		name      string
		applied   bool
		duplicate bool
	}{
		{name: "neither outcome", applied: false, duplicate: false},
		{name: "contradictory outcomes", applied: true, duplicate: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run, results, lease, now := prepareCommittedRecovery(t, "malformed-receipt-"+test.name)
			checkpoints := NewTableIncrementalExecutionMemoryStore()
			coordinator := &TableIncrementalExecutionRecoveryCoordinator{
				Run:         run,
				Results:     results,
				Sink:        malformedRecoveryReceiptSink{applied: test.applied, duplicate: test.duplicate},
				Checkpoints: checkpoints,
			}

			receipt, err := coordinator.ReconcileCommittedTask(lease.PlanNodeID, "write-output", now.Add(2*time.Second))
			if err == nil {
				t.Fatalf("malformed sink receipt accepted: %#v", receipt)
			}
			if receipt.TaskMarkedSucceeded || receipt.CheckpointSaved {
				t.Fatalf("malformed receipt advanced recovery state: %#v", receipt)
			}

			snapshot := run.Snapshot()
			for _, task := range snapshot.Tasks {
				if task.PlanNodeID == lease.PlanNodeID && task.State != TableIncrementalTaskRunning {
					t.Fatalf("task state after rejected receipt = %q, want running", task.State)
				}
			}
			if _, loadErr := checkpoints.Load(lease.RunID); loadErr == nil || errors.Is(loadErr, os.ErrNotExist) == false {
				t.Fatalf("checkpoint load error = %v, want not-exist", loadErr)
			}
		})
	}
}
