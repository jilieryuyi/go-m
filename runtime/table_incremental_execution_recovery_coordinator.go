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
	// LeaseGuard serializes sink publication against shared ownership changes.
	// If omitted, LeaseRecords is also checked for the guard capability.
	LeaseGuard TableIncrementalTaskLeaseCommitGuard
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
	// Serialize reconciliation for one in-memory run. Sink idempotency protects
	// external publication, while this gate protects the scheduler transition
	// and checkpoint sequence from competing recovery callers.
	c.Run.recoveryExecutionGate.Lock()
	defer c.Run.recoveryExecutionGate.Unlock()
	// Exclude producer batches before reading the journal and manifest.
	c.Run.operationCommitGate.Lock()
	defer c.Run.operationCommitGate.Unlock()
	snapshot := c.Run.Snapshot()
	key, err := TableIncrementalTaskIdempotencyKey(snapshot.RunID, planNodeID, operationIdentity)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	record, err := c.Results.Load(key)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	if record.RunID != snapshot.RunID || record.PlanNodeID != planNodeID || record.IdempotencyKey != key || record.State != TableIncrementalTaskResultCommitted {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("task %q has no matching committed result", planNodeID)
	}
	// The single-operation entry point must not mark a multi-operation task
	// successful after publishing only one journal record. Enumerate and seal
	// the complete committed operation set before any external side effect.
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("task result store does not support operation-set verification")
	}
	records, err := lister.ListByRun(snapshot.RunID)
	if err != nil {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("list task results before single-task recovery: %w", err)
	}
	taskRecords := make([]TableIncrementalTaskExecutionResult, 0, 1)
	for _, candidate := range records {
		if candidate.PlanNodeID == planNodeID && candidate.State == TableIncrementalTaskResultCommitted {
			taskRecords = append(taskRecords, candidate)
		}
	}
	groups, err := groupCommittedTaskOperations(taskRecords, snapshot.RunID, c.CompletionManifests)
	if err != nil {
		return TableIncrementalExecutionRecoveryReceipt{}, err
	}
	if len(groups) != 1 || len(groups[0].Operations) != 1 || groups[0].Operations[0].IdempotencyKey != key {
		return TableIncrementalExecutionRecoveryReceipt{}, fmt.Errorf("task %q has multiple committed operations; use run-wide recovery", planNodeID)
	}
	if err := validateCommittedResultLease(c.LeaseRecords, record, now); err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	sinkReceipt, err := c.applyCommittedResultToSink(record, now)
	if err != nil { return TableIncrementalExecutionRecoveryReceipt{}, err }
	if err := c.Run.ApplyCommittedTaskExecutionResult(c.Results, planNodeID, operationIdentity, now); err != nil {
		return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt}, err
	}
	if err := c.Run.Checkpoint(c.Checkpoints); err != nil {
		return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt, TaskMarkedSucceeded:true}, err
	}
	return TableIncrementalExecutionRecoveryReceipt{Result:record, Sink:sinkReceipt, TaskMarkedSucceeded:true, CheckpointSaved:true}, nil
}


func (c *TableIncrementalExecutionRecoveryCoordinator) applyCommittedResultToSink(record TableIncrementalTaskExecutionResult, now time.Time) (TableIncrementalSinkReceipt, error) {
	if c == nil || c.Sink == nil { return TableIncrementalSinkReceipt{}, fmt.Errorf("transactional sink is required") }
	guard := c.LeaseGuard
	if guard == nil && c.LeaseRecords != nil {
		var ok bool
		guard, ok = c.LeaseRecords.(TableIncrementalTaskLeaseCommitGuard)
		if !ok { return TableIncrementalSinkReceipt{}, fmt.Errorf("configured lease reader does not support atomic publication fencing") }
	}
	var receipt TableIncrementalSinkReceipt
	publish := func() error {
		var err error
		receipt, err = c.Sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
		return err
	}
	if guard != nil {
		if err := guard.WithCurrentIdentity(record.RunID, record.PlanNodeID, record.WorkerID, record.FencingToken, now, true, publish); err != nil {
			return TableIncrementalSinkReceipt{}, err
		}
	} else if err := publish(); err != nil {
		return TableIncrementalSinkReceipt{}, err
	}
	if receipt.IdempotencyKey != record.IdempotencyKey || receipt.FencingToken < record.FencingToken || receipt.PayloadHash != sinkPayloadHash(record.Result) {
		return TableIncrementalSinkReceipt{}, fmt.Errorf("sink returned a receipt inconsistent with committed task result")
	}
	// A successful Apply must identify exactly one outcome. Accepting an empty
	// or contradictory receipt would let recovery checkpoint success without
	// proof that the sink either applied or deduplicated this operation.
	if receipt.Applied == receipt.Duplicate {
		return TableIncrementalSinkReceipt{}, fmt.Errorf("sink receipt must report exactly one of applied or duplicate")
	}
	return receipt, nil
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
	case TableIncrementalTaskLeaseRecordActive:
		if record.WorkerID == "" || record.WorkerID != result.WorkerID {
			return fmt.Errorf("%w: committed result worker does not match shared lease for task %q", ErrTableIncrementalTaskLeaseFenced, result.PlanNodeID)
		}
	case TableIncrementalTaskLeaseRecordCompleted:
		if record.CompletedWorkerID == "" || record.CompletedWorkerID != result.WorkerID {
			return fmt.Errorf("%w: completed shared lease has no matching worker identity for task %q", ErrTableIncrementalTaskLeaseFenced, result.PlanNodeID)
		}
	default:
		return fmt.Errorf("task %q has committed output but shared lease is unclaimed", result.PlanNodeID)
	}
	return nil
}

