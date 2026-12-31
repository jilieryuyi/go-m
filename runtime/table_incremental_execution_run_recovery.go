package runtime

import (
	"fmt"
	"sort"
	"time"
)

// TableIncrementalTaskResultLister is an optional capability for stores that
// can enumerate journal entries belonging to one execution run. It is kept
// separate from TableIncrementalTaskResultStore so existing adapters remain
// source-compatible.
type TableIncrementalTaskResultLister interface {
	ListByRun(runID string) ([]TableIncrementalTaskExecutionResult, error)
}

// ListByRun returns detached records in deterministic idempotency-key order.
func (s *MemoryTableIncrementalTaskResultStore) ListByRun(runID string) ([]TableIncrementalTaskExecutionResult, error) {
	if s == nil {
		return nil, fmt.Errorf("task result store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	results := make([]TableIncrementalTaskExecutionResult, 0)
	for _, record := range s.records {
		if record.RunID == runID {
			results = append(results, cloneTaskExecutionResult(record))
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].IdempotencyKey < results[j].IdempotencyKey
	})
	return results, nil
}

// ListByRun scans only the journal's own record directory. It ignores
// non-regular entries and temporary files, but fails closed on malformed
// journal records rather than silently skipping potentially committed work.
func (s *FileTableIncrementalTaskResultStore) ListByRun(runID string) ([]TableIncrementalTaskExecutionResult, error) {
	if s == nil { return nil, fmt.Errorf("task result store is nil") }
	if runID == "" { return nil, fmt.Errorf("run ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listByRunIndexed(runID)
}

// TableIncrementalRunRecoveryReceipt summarizes one committed task repaired
// during run-wide recovery.
type TableIncrementalRunRecoveryReceipt struct {
	PlanNodeID string
	Result TableIncrementalTaskExecutionResult
	Sink TableIncrementalSinkReceipt
}

// ReconcileCommittedRun enumerates a run's journal and repairs every committed
// task in deterministic key order. The checkpoint is written once, after all
// committed outputs have been accepted by the sink and reflected in scheduler
// state. Non-committed journal entries are intentionally left untouched.
func (c *TableIncrementalExecutionRecoveryCoordinator) ReconcileCommittedRun(now time.Time) ([]TableIncrementalRunRecoveryReceipt, error) {
	if c == nil || c.Run == nil || c.Results == nil || c.Sink == nil || c.Checkpoints == nil {
		return nil, fmt.Errorf("recovery coordinator requires run, result store, sink, and checkpoint store")
	}
	// All recovery entry points for the same in-memory run share one barrier.
	c.Run.recoveryExecutionGate.Lock()
	defer c.Run.recoveryExecutionGate.Unlock()
	// Exclude producer batches until their journal entries and manifest are fully published.
	c.Run.operationCommitGate.Lock()
	defer c.Run.operationCommitGate.Unlock()
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok { return nil, fmt.Errorf("task result store does not support run enumeration") }
	runID := c.Run.Snapshot().RunID
	records, err := lister.ListByRun(runID)
	if err != nil { return nil, err }
	groups, err := groupCommittedTaskOperations(records, runID, c.CompletionManifests)
	if err != nil { return nil, err }
	for _, record := range records {
		if record.State == TableIncrementalTaskResultCommitted {
			if err := validateCommittedResultLease(c.LeaseRecords, record, now); err != nil { return nil, err }
		}
	}
	pending := append([]committedTaskOperationGroup(nil), groups...)
	receipts := make([]TableIncrementalRunRecoveryReceipt, 0)
	for len(pending) > 0 {
		progress := false
		next := make([]committedTaskOperationGroup, 0, len(pending))
		for _, group := range pending {
			state, exists := incrementalTaskState(c.Run, group.PlanNodeID)
			if !exists { return receipts, fmt.Errorf("task result references unknown task %q", group.PlanNodeID) }
			if state == TableIncrementalTaskPending { next = append(next, group); continue }
			if state != TableIncrementalTaskReady && state != TableIncrementalTaskRunning && state != TableIncrementalTaskSucceeded {
				return receipts, fmt.Errorf("cannot recover committed task %q in scheduler state %q", group.PlanNodeID, state)
			}
			// Apply every committed operation before making the scheduler task
			// successful. Partial sink progress is replayed by idempotency key.
			groupReceipts := make([]TableIncrementalRunRecoveryReceipt, 0, len(group.Operations))
			for _, record := range group.Operations {
				sinkReceipt, applyErr := c.applyCommittedResultToSink(record, now)
				if applyErr != nil { return receipts, applyErr }
				if sinkReceipt.IdempotencyKey != record.IdempotencyKey || sinkReceipt.FencingToken < record.FencingToken || sinkReceipt.PayloadHash != sinkPayloadHash(record.Result) {
					return receipts, fmt.Errorf("sink returned a receipt inconsistent with committed task result %q", record.IdempotencyKey)
				}
				groupReceipts = append(groupReceipts, TableIncrementalRunRecoveryReceipt{PlanNodeID:group.PlanNodeID, Result:cloneTaskExecutionResult(record), Sink:sinkReceipt})
			}
			if err := applyCommittedTaskResultByKey(c.Run, group.Operations[0], now); err != nil { return receipts, err }
			receipts = append(receipts, groupReceipts...)
			progress = true
		}
		if !progress && len(next) > 0 { return receipts, fmt.Errorf("committed task recovery is blocked by unresolved dependencies: %d task(s)", len(next)) }
		pending = next
	}
	if len(receipts) == 0 { return receipts, nil }
	if err := c.Run.Checkpoint(c.Checkpoints); err != nil { return receipts, err }
	return receipts, nil
}

func applyCommittedTaskResultByKey(run *TableIncrementalExecutionRun, record TableIncrementalTaskExecutionResult, now time.Time) error {
	if run == nil {
		return fmt.Errorf("execution run is nil")
	}
	snapshot := run.Snapshot()
	if record.RunID != snapshot.RunID || record.State != TableIncrementalTaskResultCommitted || record.IdempotencyKey == "" {
		return fmt.Errorf("task result does not belong to this run or is not committed")
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	index, ok := run.taskIndex[record.PlanNodeID]
	if !ok {
		return fmt.Errorf("unknown task %q", record.PlanNodeID)
	}
	status := &run.snapshot.Tasks[index]
	if status.State == TableIncrementalTaskSucceeded {
		return nil
	}
	if status.State != TableIncrementalTaskReady && status.State != TableIncrementalTaskRunning {
		return fmt.Errorf("cannot apply committed result to task %q in state %q", record.PlanNodeID, status.State)
	}
	run.setTaskStateLocked(index, TableIncrementalTaskSucceeded)
	status.Error = ""
	status.FinishedAt = &now
	status.LeaseOwner = ""
	status.LeaseToken = 0
	status.LeaseExpiresAt = nil
	if run.snapshot.State != TableIncrementalRunCancelled {
		run.refreshDependentsLocked(record.PlanNodeID, now)
	}
	run.snapshot.UpdatedAt = now
	run.updateRunStateLocked()
	return nil
}


func incrementalTaskState(run *TableIncrementalExecutionRun, planNodeID string) (TableIncrementalTaskState, bool) {
	if run == nil {
		return "", false
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	index, ok := run.taskIndex[planNodeID]
	if !ok {
		return "", false
	}
	return run.snapshot.Tasks[index].State, true
}
