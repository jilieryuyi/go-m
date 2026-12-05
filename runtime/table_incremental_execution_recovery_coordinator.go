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
