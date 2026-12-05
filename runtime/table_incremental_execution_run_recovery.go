package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	if s == nil {
		return nil, fmt.Errorf("task result store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	directory := filepath.Join(s.directory, "task-results")
	entries, err := os.ReadDir(directory)
	if os.IsNotExist(err) {
		return []TableIncrementalTaskExecutionResult{}, nil
	}
	if err != nil {
		return nil, err
	}

	results := make([]TableIncrementalTaskExecutionResult, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Size() < 0 || info.Size() > 16*1024*1024 {
			return nil, fmt.Errorf("task result record %q exceeds size limit", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return nil, err
		}
		var envelope taskResultFileEnvelope
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, fmt.Errorf("decode task result record %q: %w", entry.Name(), err)
		}
		if envelope.Version != 1 {
			return nil, fmt.Errorf("unsupported task result version %d in %q", envelope.Version, entry.Name())
		}
		var identity struct {
			IdempotencyKey string `json:"idempotencyKey"`
		}
		if err := json.Unmarshal(envelope.Payload, &identity); err != nil {
			return nil, fmt.Errorf("decode task result identity %q: %w", entry.Name(), err)
		}
		record, err := decodeTaskResultRecord(data, identity.IdempotencyKey)
		if err != nil {
			return nil, fmt.Errorf("validate task result record %q: %w", entry.Name(), err)
		}
		sum := sha256.Sum256([]byte(record.IdempotencyKey))
		if entry.Name() != hex.EncodeToString(sum[:])+".json" {
			return nil, fmt.Errorf("task result record %q has an unexpected filename", entry.Name())
		}
		if record.RunID == runID {
			results = append(results, cloneTaskExecutionResult(record))
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].IdempotencyKey < results[j].IdempotencyKey
	})
	return results, nil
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
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok {
		return nil, fmt.Errorf("task result store does not support run enumeration")
	}
	runID := c.Run.Snapshot().RunID
	records, err := lister.ListByRun(runID)
	if err != nil {
		return nil, err
	}
	receipts := make([]TableIncrementalRunRecoveryReceipt, 0)
	pending := make([]TableIncrementalTaskExecutionResult, 0)
	seenTasks := make(map[string]struct{})
	for _, record := range records {
		if record.State == TableIncrementalTaskResultCommitted {
			if record.RunID != runID || record.PlanNodeID == "" || record.IdempotencyKey == "" || record.FencingToken == 0 {
				return receipts, fmt.Errorf("task result journal contains an invalid identity for run %q", runID)
			}
			if _, exists := seenTasks[record.PlanNodeID]; exists {
				return receipts, fmt.Errorf("multiple committed result records found for task %q; operation-level recovery is ambiguous", record.PlanNodeID)
			}
			seenTasks[record.PlanNodeID] = struct{}{}
			pending = append(pending, record)
		}
	}
	for len(pending) > 0 {
		progress := false
		next := pending[:0]
		for _, record := range pending {
			state, exists := incrementalTaskState(c.Run, record.PlanNodeID)
			if !exists {
				return receipts, fmt.Errorf("task result references unknown task %q", record.PlanNodeID)
			}
			if state == TableIncrementalTaskPending {
				next = append(next, record)
				continue
			}
			if state != TableIncrementalTaskReady && state != TableIncrementalTaskRunning && state != TableIncrementalTaskSucceeded {
				return receipts, fmt.Errorf("cannot recover committed task %q in scheduler state %q", record.PlanNodeID, state)
			}
			sinkReceipt, err := c.Sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
			if err != nil {
				return receipts, err
			}
			if sinkReceipt.IdempotencyKey != record.IdempotencyKey ||
				sinkReceipt.FencingToken < record.FencingToken ||
				sinkReceipt.PayloadHash != sinkPayloadHash(record.Result) {
				return receipts, fmt.Errorf("sink returned a receipt inconsistent with committed task result %q", record.IdempotencyKey)
			}
			if err := applyCommittedTaskResultByKey(c.Run, record, now); err != nil {
				return receipts, err
			}
			receipts = append(receipts, TableIncrementalRunRecoveryReceipt{
				PlanNodeID: record.PlanNodeID,
				Result: cloneTaskExecutionResult(record),
				Sink: sinkReceipt,
			})
			progress = true
		}
		if !progress && len(next) > 0 {
			return receipts, fmt.Errorf("committed task recovery is blocked by unresolved dependencies: %d task(s)", len(next))
		}
		pending = append([]TableIncrementalTaskExecutionResult(nil), next...)
	}
	if len(receipts) == 0 {
		return receipts, nil
	}
	if err := c.Run.Checkpoint(c.Checkpoints); err != nil {
		return receipts, err
	}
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
	status.State = TableIncrementalTaskSucceeded
	status.Error = ""
	status.FinishedAt = &now
	status.LeaseOwner = ""
	status.LeaseToken = 0
	status.LeaseExpiresAt = nil
	if run.snapshot.State != TableIncrementalRunCancelled {
		if err := run.refreshReadyLocked(); err != nil {
			return err
		}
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
