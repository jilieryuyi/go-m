package runtime

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ReconcileCommittedRunConcurrent repairs committed task outputs in DAG waves.
// Only tasks whose dependencies have already succeeded are submitted in the
// same wave. Sink.Apply may be called concurrently: callers must provide a
// concurrency-safe sink implementation. The built-in memory and file sinks
// satisfy this requirement.
//
// A failed/cancelled wave may have applied some sink writes, but scheduler
// state is advanced only for validated receipts. Retrying is safe because the
// sink is required to deduplicate by idempotency key.
type TableIncrementalConcurrentRecoveryOptions struct {
	MaxConcurrency int
	// CheckpointEachWave persists the scheduler state after each dependency
	// wave, narrowing the crash window at the cost of additional durable writes.
	CheckpointEachWave bool
}

// ReconcileCommittedRunConcurrent preserves the original API and checkpoints
// once at the end. Use ReconcileCommittedRunConcurrentWithOptions when durable
// wave-by-wave progress is required.
func (c *TableIncrementalExecutionRecoveryCoordinator) ReconcileCommittedRunConcurrent(
	ctx context.Context,
	now time.Time,
	maxConcurrency int,
) ([]TableIncrementalRunRecoveryReceipt, error) {
	return c.ReconcileCommittedRunConcurrentWithOptions(ctx, now, TableIncrementalConcurrentRecoveryOptions{MaxConcurrency:maxConcurrency})
}

// ReconcileCommittedRunConcurrentWithOptions performs bounded DAG recovery.
// When CheckpointEachWave is enabled, each fully applied dependency wave is
// checkpointed before any dependent wave is allowed to start.
func (c *TableIncrementalExecutionRecoveryCoordinator) ReconcileCommittedRunConcurrentWithOptions(
	ctx context.Context,
	now time.Time,
	options TableIncrementalConcurrentRecoveryOptions,
) ([]TableIncrementalRunRecoveryReceipt, error) {
	maxConcurrency := options.MaxConcurrency
	if c == nil || c.Run == nil || c.Results == nil || c.Sink == nil || c.Checkpoints == nil {
		return nil, fmt.Errorf("recovery coordinator requires run, result store, sink, and checkpoint store")
	}
	if ctx == nil { return nil, fmt.Errorf("recovery context must not be nil") }
	if maxConcurrency <= 0 { return nil, fmt.Errorf("max concurrency must be positive") }
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok { return nil, fmt.Errorf("task result store does not support run enumeration") }
	runID := c.Run.Snapshot().RunID
	records, err := lister.ListByRun(runID)
	if err != nil { return nil, err }

	byTask := make(map[string]TableIncrementalTaskExecutionResult)
	for _, record := range records {
		if record.State != TableIncrementalTaskResultCommitted { continue }
		if record.RunID != runID || record.PlanNodeID == "" || record.IdempotencyKey == "" || record.FencingToken == 0 {
			return nil, fmt.Errorf("task result journal contains an invalid identity for run %q", runID)
		}
		if _, exists := byTask[record.PlanNodeID]; exists {
			return nil, fmt.Errorf("multiple committed result records found for task %q; operation-level recovery is ambiguous", record.PlanNodeID)
		}
		byTask[record.PlanNodeID] = record
	}
	pending := make(map[string]TableIncrementalTaskExecutionResult, len(byTask))
	for id, record := range byTask {
		if _, exists := c.Run.taskIndex[id]; !exists { return nil, fmt.Errorf("task result references unknown task %q", id) }
		pending[id] = record
	}
	receipts := make([]TableIncrementalRunRecoveryReceipt, 0, len(pending))
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil { return receipts, err }
		snapshot := c.Run.Snapshot()
		states := make(map[string]TableIncrementalTaskState, len(snapshot.Tasks))
		for _, task := range snapshot.Tasks { states[task.PlanNodeID] = task.State }
		wave := make([]TableIncrementalTaskExecutionResult, 0)
		for id, record := range pending {
			state, exists := states[id]
			if !exists { return receipts, fmt.Errorf("task result references unknown task %q", id) }
			if state != TableIncrementalTaskPending && state != TableIncrementalTaskReady && state != TableIncrementalTaskRunning && state != TableIncrementalTaskSucceeded {
				return receipts, fmt.Errorf("cannot recover committed task %q in scheduler state %q", id, state)
			}
			ready := true
			for _, dependency := range c.Run.dependencies[id] {
				if states[dependency] != TableIncrementalTaskSucceeded { ready = false; break }
			}
			if ready { wave = append(wave, record) }
		}
		if len(wave) == 0 {
			return receipts, fmt.Errorf("committed task recovery is blocked by unresolved dependencies: %d task(s)", len(pending))
		}
		// Stable ordering makes error selection and returned receipts deterministic.
		sortTaskExecutionResults(wave)
		type applied struct { record TableIncrementalTaskExecutionResult; receipt TableIncrementalSinkReceipt; err error }
		results := make([]applied, len(wave))
		workerCount := maxConcurrency
		if workerCount > len(wave) { workerCount = len(wave) }
		jobs := make(chan int)
		var wg sync.WaitGroup
		for worker := 0; worker < workerCount; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					record := wave[i]
					receipt, applyErr := c.Sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
					if applyErr == nil && (receipt.IdempotencyKey != record.IdempotencyKey || receipt.FencingToken < record.FencingToken || receipt.PayloadHash != sinkPayloadHash(record.Result)) {
						applyErr = fmt.Errorf("sink returned a receipt inconsistent with committed task result %q", record.IdempotencyKey)
					}
					results[i] = applied{record:record, receipt:receipt, err:applyErr}
				}
			}()
		}
		submitted := 0
		for i := range wave {
			if err := ctx.Err(); err != nil { break }
			select {
			case jobs <- i:
				submitted++
			case <-ctx.Done():
				break
			}
			if ctx.Err() != nil { break }
		}
		close(jobs)
		wg.Wait()
		if submitted != len(wave) {
			if err := ctx.Err(); err != nil { return receipts, err }
			return receipts, fmt.Errorf("recovery wave submitted %d of %d tasks", submitted, len(wave))
		}
		if err := ctx.Err(); err != nil { return receipts, err }
		for _, result := range results {
			if result.err != nil { return receipts, result.err }
			if result.record.IdempotencyKey == "" { return receipts, fmt.Errorf("recovery wave was interrupted before all tasks were submitted") }
		}
		// Scheduler transitions happen only after every sink receipt in the wave
		// has been validated; the next wave cannot observe a partial dependency set.
		for _, result := range results {
			if err := applyCommittedTaskResultByKey(c.Run, result.record, now); err != nil { return receipts, err }
			receipts = append(receipts, TableIncrementalRunRecoveryReceipt{
				PlanNodeID: result.record.PlanNodeID,
				Result: cloneTaskExecutionResult(result.record),
				Sink: result.receipt,
			})
			delete(pending, result.record.PlanNodeID)
		}
		if options.CheckpointEachWave {
			if err := ctx.Err(); err != nil { return receipts, err }
			if err := c.Run.Checkpoint(c.Checkpoints); err != nil { return receipts, err }
		}
	}
	if len(receipts) > 0 && !options.CheckpointEachWave {
		if err := ctx.Err(); err != nil { return receipts, err }
		if err := c.Run.Checkpoint(c.Checkpoints); err != nil { return receipts, err }
	}
	return receipts, nil
}

func sortTaskExecutionResults(records []TableIncrementalTaskExecutionResult) {
	// The journal lister is already sorted, but map-based wave collection is not.
	for i := 1; i < len(records); i++ {
		for j := i; j > 0 && records[j].IdempotencyKey < records[j-1].IdempotencyKey; j-- {
			records[j], records[j-1] = records[j-1], records[j]
		}
	}
}
