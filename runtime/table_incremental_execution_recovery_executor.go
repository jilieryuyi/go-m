package runtime

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"time"
)

// TableIncrementalExecutionRecoveryExecutor executes a previously audited
// recovery plan. The coordinator remains the authority for plan validation,
// journal reads, scheduler transitions, and checkpoint persistence.
type TableIncrementalExecutionRecoveryExecutor struct {
	Coordinator *TableIncrementalExecutionRecoveryCoordinator
	Receipts TableIncrementalExecutionActionReceiptStore
}

// TableIncrementalExecutionRecoveryExecutionReport describes durable work
// completed by one invocation. Receipts are detached and deterministically ordered.
type TableIncrementalExecutionRecoveryExecutionReport struct {
	RunID string
	PlanID string
	AppliedOperations int
	ReplayedOperations int
	CompletedTasks []string
	CheckpointSaved bool
	ActionReceipts []TableIncrementalExecutionActionReceipt
}

// Execute validates the plan once before the first side effect, then applies
// committed operations idempotently. Each task is marked successful only after
// every operation in its immutable completion manifest has a verified receipt.
func (e *TableIncrementalExecutionRecoveryExecutor) Execute(plan TableIncrementalExecutionRecoveryPlan, now time.Time) (TableIncrementalExecutionRecoveryExecutionReport, error) {
	report := TableIncrementalExecutionRecoveryExecutionReport{RunID: plan.RunID, PlanID: plan.PlanID}
	if e == nil || e.Coordinator == nil || e.Receipts == nil {
		return report, fmt.Errorf("recovery executor requires coordinator and action receipt store")
	}
	c := e.Coordinator
	if c.Run == nil || c.Results == nil || c.Sink == nil || c.Checkpoints == nil || c.CompletionManifests == nil {
		return report, fmt.Errorf("recovery executor coordinator is incomplete")
	}
	if now.IsZero() { return report, fmt.Errorf("recovery execution time must not be zero") }

	// Serialize recovery attempts sharing this run before validating the plan.
	c.Run.recoveryExecutionGate.Lock()
	defer c.Run.recoveryExecutionGate.Unlock()

	// This is deliberately performed before any sink or receipt-store mutation.
	if _, err := c.ValidateRecoveryPlan(plan); err != nil {
		return report, fmt.Errorf("recovery plan validation failed: %w", err)
	}

	// Block in-process producer commit batches, then take the cooperating-file
	// barrier and verify that the journal still matches the audited plan. This
	// closes the validation-to-first-write race for both memory and file stores.
	c.Run.operationCommitGate.Lock()
	defer c.Run.operationCommitGate.Unlock()
	unlockFileBarrier, err := acquireTaskOperationRunFileBarrier(c.Results, c.CompletionManifests, plan.RunID)
	if err != nil { return report, fmt.Errorf("acquire recovery execution file barrier: %w", err) }
	defer unlockFileBarrier()
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok { return report, fmt.Errorf("task result store does not support run enumeration") }
	currentRecords, err := lister.ListByRun(plan.RunID)
	if err != nil { return report, fmt.Errorf("re-read journal under recovery barrier: %w", err) }
	currentDigest, err := tableIncrementalTaskJournalDigest(currentRecords)
	if err != nil { return report, err }
	if len(currentRecords) != plan.JournalRecordCount || currentDigest != plan.JournalDigest {
		return report, fmt.Errorf("recovery plan became stale before execution side effects")
	}

	byTask := make(map[string][]TableIncrementalExecutionRecoveryAction)
	taskIDs := make([]string, 0)
	for _, action := range plan.Actions {
		if _, ok := byTask[action.PlanNodeID]; !ok { taskIDs = append(taskIDs, action.PlanNodeID) }
		byTask[action.PlanNodeID] = append(byTask[action.PlanNodeID], action)
	}
	sort.Strings(taskIDs)
	pending := append([]string(nil), taskIDs...)
	for len(pending) > 0 {
		progress := false
		next := make([]string, 0, len(pending))
		for _, taskID := range pending {
			state, exists := incrementalTaskState(c.Run, taskID)
			if !exists { return report, fmt.Errorf("recovery plan references unknown task %q", taskID) }
			if state == TableIncrementalTaskPending {
				next = append(next, taskID)
				continue
			}
			if state == TableIncrementalTaskSucceeded { continue }
			if state != TableIncrementalTaskReady && state != TableIncrementalTaskRunning {
				return report, fmt.Errorf("task %q is not recoverable from scheduler state %q", taskID, state)
			}

			manifest, err := c.CompletionManifests.LoadTaskCompletionManifest(plan.RunID, taskID)
			if err != nil { return report, fmt.Errorf("load completion manifest for task %q: %w", taskID, err) }
			actions := byTask[taskID]
			if manifest.RunID != plan.RunID || manifest.PlanNodeID != taskID || len(manifest.OperationKeys) != len(actions) {
				return report, fmt.Errorf("task %q recovery actions do not match its completion manifest", taskID)
			}
			for i, action := range actions {
				if manifest.OperationKeys[i] != action.IdempotencyKey {
					return report, fmt.Errorf("task %q recovery action order or identity differs from completion manifest", taskID)
				}
			}

			taskRecords := make([]TableIncrementalTaskExecutionResult, 0, len(actions))
			for _, action := range actions {
				record, err := c.Results.Load(action.IdempotencyKey)
				if err != nil { return report, fmt.Errorf("load committed operation %q: %w", action.IdempotencyKey, err) }
				if record.RunID != plan.RunID || record.PlanNodeID != taskID || record.IdempotencyKey != action.IdempotencyKey || record.State != TableIncrementalTaskResultCommitted || record.FencingToken == 0 {
					return report, fmt.Errorf("journal operation %q does not match recovery action", action.IdempotencyKey)
				}
				taskRecords = append(taskRecords, record)
				receipt, loadErr := e.Receipts.LoadActionReceipt(plan.RunID, plan.PlanID, action.IdempotencyKey)
				if loadErr == nil {
					if err := validateStoredRecoveryActionReceipt(receipt, plan, action, record); err != nil {
						return report, err
					}
					sinkReceipt, payload, sinkErr := c.Sink.Load(action.IdempotencyKey)
					if sinkErr != nil { return report, fmt.Errorf("verify sink output for receipted operation %q: %w", action.IdempotencyKey, sinkErr) }
					if err := validateRecoverySinkEvidence(sinkReceipt, payload, record); err != nil { return report, err }
					report.ReplayedOperations++
					report.ActionReceipts = append(report.ActionReceipts, receipt)
					continue
				}
				if !errors.Is(loadErr, os.ErrNotExist) {
					return report, fmt.Errorf("load action receipt %q: %w", action.IdempotencyKey, loadErr)
				}

				// Apply is intentionally repeated if the previous process crashed
				// after the sink commit but before receipt persistence.
				sinkReceipt, err := c.Sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
				if err != nil { return report, fmt.Errorf("apply committed output %q: %w", action.IdempotencyKey, err) }
				if err := validateRecoverySinkReceipt(sinkReceipt, record); err != nil { return report, err }
				receipt = TableIncrementalExecutionActionReceipt{
					Version: 1, RunID: plan.RunID, PlanID: plan.PlanID,
					PlanNodeID: taskID, IdempotencyKey: action.IdempotencyKey,
					PayloadHash: sinkPayloadHash(record.Result), Sink: sinkReceipt,
					RecordedAt: now.UTC(),
				}
				if err := e.Receipts.SaveActionReceipt(receipt); err != nil {
					return report, fmt.Errorf("persist action receipt %q: %w", action.IdempotencyKey, err)
				}
				if sinkReceipt.Duplicate {
					report.ReplayedOperations++
				} else {
					report.AppliedOperations++
				}
				report.ActionReceipts = append(report.ActionReceipts, receipt)
			}

			// Re-read and verify every receipt after the operation loop. This is
			// the task-level barrier before scheduler success.
			for _, record := range taskRecords {
				receipt, err := e.Receipts.LoadActionReceipt(plan.RunID, plan.PlanID, record.IdempotencyKey)
				if err != nil { return report, fmt.Errorf("task %q is missing durable receipt for %q: %w", taskID, record.IdempotencyKey, err) }
				action := TableIncrementalExecutionRecoveryAction{PlanNodeID: taskID, IdempotencyKey: record.IdempotencyKey, Kind: "apply_committed_output"}
				if err := validateStoredRecoveryActionReceipt(receipt, plan, action, record); err != nil { return report, err }
				sinkReceipt, payload, err := c.Sink.Load(record.IdempotencyKey)
				if err != nil { return report, fmt.Errorf("verify sink output for %q: %w", record.IdempotencyKey, err) }
				if err := validateRecoverySinkEvidence(sinkReceipt, payload, record); err != nil { return report, err }
			}
			if len(taskRecords) == 0 { return report, fmt.Errorf("task %q has no committed operations", taskID) }
			if err := applyCommittedTaskResultByKey(c.Run, taskRecords[0], now); err != nil {
				return report, fmt.Errorf("mark recovered task %q successful: %w", taskID, err)
			}
			report.CompletedTasks = append(report.CompletedTasks, taskID)
			progress = true
		}
		if !progress && len(next) > 0 {
			return report, fmt.Errorf("recovery is blocked by unresolved task dependencies: %v", next)
		}
		pending = next
	}
	if len(report.CompletedTasks) > 0 {
		if err := c.Run.Checkpoint(c.Checkpoints); err != nil {
			return report, fmt.Errorf("persist recovered scheduler checkpoint: %w", err)
		}
		report.CheckpointSaved = true
	}
	return report, nil
}

func validateRecoverySinkReceipt(receipt TableIncrementalSinkReceipt, record TableIncrementalTaskExecutionResult) error {
	if receipt.IdempotencyKey != record.IdempotencyKey || receipt.FencingToken < record.FencingToken || receipt.PayloadHash != sinkPayloadHash(record.Result) || receipt.Applied == receipt.Duplicate {
		return fmt.Errorf("sink receipt is inconsistent with committed operation %q", record.IdempotencyKey)
	}
	return nil
}

func validateRecoverySinkEvidence(receipt TableIncrementalSinkReceipt, payload []byte, record TableIncrementalTaskExecutionResult) error {
	if err := validateRecoverySinkReceipt(receipt, record); err != nil { return err }
	if sinkPayloadHash(payload) != sinkPayloadHash(record.Result) {
		return fmt.Errorf("sink payload differs from committed operation %q", record.IdempotencyKey)
	}
	return nil
}

func validateStoredRecoveryActionReceipt(receipt TableIncrementalExecutionActionReceipt, plan TableIncrementalExecutionRecoveryPlan, action TableIncrementalExecutionRecoveryAction, record TableIncrementalTaskExecutionResult) error {
	if err := validateActionReceipt(receipt); err != nil { return err }
	if receipt.RunID != plan.RunID || receipt.PlanID != plan.PlanID || receipt.PlanNodeID != action.PlanNodeID ||
		receipt.IdempotencyKey != action.IdempotencyKey || receipt.PayloadHash != sinkPayloadHash(record.Result) {
		return fmt.Errorf("durable action receipt identity differs from recovery plan or journal")
	}
	return validateRecoverySinkReceipt(receipt.Sink, record)
}
