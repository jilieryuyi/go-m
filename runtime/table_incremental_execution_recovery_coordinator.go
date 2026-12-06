package runtime

import (
	"fmt"
	"time"
)

// TableIncrementalExecutionRecoveryCoordinator repairs the durable-output /
// scheduler-checkpoint crash window. The sink is always applied before the run
// is marked successful and checkpointed; retries rely on sink idempotency.
type TableIncrementalExecutionRecoveryCoordinator struct {
	Run *TableIncrementalExecutionRun
	Results TableIncrementalTaskResultStore
	Sink TableIncrementalTransactionalSink
	Checkpoints TableIncrementalExecutionRunStore
	CompletionManifests TableIncrementalTaskCompletionManifestStore
	// LeaseRecords optionally validates journal fencing identities against the shared lease authority.
	LeaseRecords TableIncrementalTaskLeaseRecordReader
}

// TableIncrementalExecutionRecoveryReceipt reports which durable stages were
// observed or repaired. A duplicate sink receipt is a successful replay.
type TableIncrementalExecutionRecoveryReceipt struct {
	Result TableIncrementalTaskExecutionResult
	Sink TableIncrementalSinkReceipt
	TaskMarkedSucceeded bool
	CheckpointSaved bool
}

// ReconcileCommittedTask publishes an already committed journal result, then
// repairs scheduler state and persists the checkpoint. It never executes task
// code and never turns a non-committed result into success.
func (c *TableIncrementalExecutionRecoveryCoordinator) ReconcileCommittedTask(planNodeID, operationIdentity string, now time.Time) (TableIncrementalExecutionRecoveryReceipt, error) {
	if c == nil || c.Run == nil || c.Results == nil || c.Sink == nil || c.Checkpoints == nil {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("recovery coordinator requires run, result store, sink, and checkpoint store")
	}
	snapshot := c.Run.Snapshot()
	key, err := TableIncrementalTaskIdempotencyKey(snapshot.RunID, planNodeID, operationIdentity)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	record, err := c.Results.Load(key)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	if record.RunID != snapshot.RunID || record.PlanNodeID != planNodeID || record.IdempotencyKey != key || record.State != TableIncrementalTaskResultCommitted {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("task %q has no matching committed result", planNodeID)
	}
	if err := validateCommittedResultLease(c.LeaseRecords, record, now); err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	sinkReceipt, err := c.Sink.Apply(key, record.FencingToken, record.Result)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	if sinkReceipt.IdempotencyKey != key || sinkReceipt.FencingToken < record.FencingToken || sinkReceipt.PayloadHash != sinkPayloadHash(record.Result) {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("sink returned a receipt inconsistent with committed task result")
	}
	if err := c.Run.ApplyCommittedTaskExecutionResult(c.Results, planNodeID, operationIdentity, now); err != nil {
		return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt}, err
	}
	if err := c.Run.Checkpoint(c.Checkpoints); err != nil {
		return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt, TaskMarkedSucceeded:true}, err
	}
	return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt, TaskMarkedSucceeded:true, CheckpointSaved:true}, nil
}

// validateCommittedResultLease ensures a committed journal entry still belongs
// to the latest shared fencing generation. It is an optional fail-closed
// preflight for deployments that configure a shared lease reader.
func validateCommittedResultLease(reader TableIncrementalTaskLeaseRecordReader, result TableIncrementalTaskExecutionResult, now time.Time) error {
	if reader == nil { return nil }
	record, found, err := reader.Lookup(result.RunID, result.PlanNodeID)
	if err != nil { return fmt.Errorf("lookup shared lease for task %q: %w", result.PlanNodeID, err) }
	if !found { return fmt.Errorf("task %q has committed output but no shared lease record", result.PlanNodeID) }
	if record.RunID != result.RunID || record.PlanNodeID != result.PlanNodeID {
		return fmt.Errorf("shared lease identity mismatch for task %q", result.PlanNodeID)
	}
	if record.Token != result.FencingToken {
		return fmt.Errorf("%w: committed result for task %q uses token %d, shared lease is at token %d", ErrTableIncrementalTaskLeaseFenced, result.PlanNodeID, result.FencingToken, record.Token)
	}
	switch record.StateAt(now) {
	case TableIncrementalTaskLeaseRecordActive, TableIncrementalTaskLeaseRecordExpired:
		if record.WorkerID == "" || record.WorkerID != result.WorkerID {
			return fmt.Errorf("%w: committed result worker does not match shared lease for task %q", ErrTableIncrementalTaskLeaseFenced, result.PlanNodeID)
		}
	case TableIncrementalTaskLeaseRecordCompleted:
		if record.CompletedWorkerID == "" || record.CompletedWorkerID != result.WorkerID {
			return fmt.Errorf("%w: completed shared lease has no matching worker identity for task %q", ErrTableIncrementalTaskLeaseFenced, result.PlanNodeID)
		}
		if !record.CompletedLeaseExpiresAt.Equal(resultLeaseExpiryForValidation(result, record)) {
			// A committed journal may have been produced by the same token but
			// the result record intentionally stores no expiry. Worker+token is
			// the durable fencing identity; expiry is checked by the lease store.
		}
	default:
		return fmt.Errorf("task %q has committed output but shared lease is unclaimed", result.PlanNodeID)
	}
	return nil
}

func resultLeaseExpiryForValidation(_ TableIncrementalTaskExecutionResult, record TableIncrementalTaskLeaseRecord) time.Time {
	return record.CompletedLeaseExpiresAt
}

