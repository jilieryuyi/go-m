package runtime

import (
	"fmt"
	"reflect"
	"sort"
)

// TableIncrementalExecutionRecoveryPreflight is a read-only consistency report.
// Ready is false whenever recovery should be stopped for operator review.
type TableIncrementalExecutionRecoveryPreflight struct {
	RunID string
	CheckpointState TableIncrementalRunState
	CheckpointUpdatedAt string
	JournalRecordCount int
	CommittedRecordCount int
	ExecutingRecordCount int
	PendingRecordCount int
	RetryableRecordCount int
	RejectedRecordCount int
	CommittedTaskCount int
	RecoverableCommittedTaskCount int
	AlreadyReconciledTaskCount int
	BlockedTaskIDs []string
	UnresolvedOperationKeys []string
	AuditDigest string
	JournalDigest string
	Ready bool
	Issues []string
}

// PreflightRecovery performs a read-only check across the current scheduler,
// durable checkpoint, task journal, and completion manifests. It never calls
// the transactional sink, changes scheduler state, or writes a checkpoint.
func (c *TableIncrementalExecutionRecoveryCoordinator) PreflightRecovery() (TableIncrementalExecutionRecoveryPreflight, error) {
	if c == nil || c.Run == nil || c.Results == nil || c.Checkpoints == nil || c.CompletionManifests == nil {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("recovery preflight requires run, result store, checkpoint store, and completion manifest store")
	}
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok { return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("task result store does not support run enumeration") }

	current := c.Run.Snapshot()
	report := TableIncrementalExecutionRecoveryPreflight{RunID:current.RunID, Ready:true}
	checkpoint, err := c.Checkpoints.Load(current.RunID)
	if err != nil {
		report.Ready = false
		report.Issues = append(report.Issues, "checkpoint unavailable: "+err.Error())
	} else {
		report.CheckpointState = checkpoint.State
		if !checkpoint.UpdatedAt.IsZero() { report.CheckpointUpdatedAt = checkpoint.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00") }
		if validationErr := validateIncrementalRunSnapshot(checkpoint); validationErr != nil {
			report.Issues = append(report.Issues, "checkpoint invalid: "+validationErr.Error())
		}
		if checkpoint.RunID != current.RunID || checkpoint.ScheduleFingerprint != current.ScheduleFingerprint ||
			checkpoint.BeforeVersionID != current.BeforeVersionID || checkpoint.AfterVersionID != current.AfterVersionID {
			report.Issues = append(report.Issues, "checkpoint run or schedule identity differs from current run")
		}
		checkpointIDs := make(map[string]struct{}, len(checkpoint.Tasks))
		for _, task := range checkpoint.Tasks { checkpointIDs[task.PlanNodeID] = struct{}{} }
		for _, task := range current.Tasks {
			if _, exists := checkpointIDs[task.PlanNodeID]; !exists {
				report.Issues = append(report.Issues, "checkpoint is missing current task "+task.PlanNodeID)
			}
			delete(checkpointIDs, task.PlanNodeID)
		}
		if len(checkpointIDs) != 0 {
			ids := make([]string, 0, len(checkpointIDs))
			for id := range checkpointIDs { ids = append(ids, id) }
			sort.Strings(ids)
			report.Issues = append(report.Issues, "checkpoint contains tasks absent from current run: "+fmt.Sprint(ids))
		}
	}
	records, err := lister.ListByRun(current.RunID)
	if err != nil { return report, fmt.Errorf("list journal for recovery preflight: %w", err) }
	report.JournalRecordCount = len(records)
	statuses := make(map[string]TableIncrementalTaskState, len(current.Tasks))
	for _, task := range current.Tasks { statuses[task.PlanNodeID] = task.State }
	committedTasks := make(map[string]struct{})
	for _, record := range records {
		switch record.State {
		case TableIncrementalTaskResultCommitted:
			report.CommittedRecordCount++
			committedTasks[record.PlanNodeID] = struct{}{}
		case TableIncrementalTaskResultExecuting:
			report.ExecutingRecordCount++
			report.UnresolvedOperationKeys = append(report.UnresolvedOperationKeys, record.IdempotencyKey)
		case TableIncrementalTaskResultPending:
			report.PendingRecordCount++
			report.UnresolvedOperationKeys = append(report.UnresolvedOperationKeys, record.IdempotencyKey)
		case TableIncrementalTaskResultRetryable:
			report.RetryableRecordCount++
			report.UnresolvedOperationKeys = append(report.UnresolvedOperationKeys, record.IdempotencyKey)
		case TableIncrementalTaskResultRejected:
			report.RejectedRecordCount++
		default:
			report.Issues = append(report.Issues, "journal contains unknown state for operation "+record.IdempotencyKey)
		}
	}
	report.CommittedTaskCount = len(committedTasks)
	for id := range committedTasks {
		state, exists := statuses[id]
		if !exists {
			report.BlockedTaskIDs = append(report.BlockedTaskIDs, id)
			report.Issues = append(report.Issues, "committed journal references unknown scheduler task "+id)
			continue
		}
		switch state {
		case TableIncrementalTaskPending, TableIncrementalTaskReady, TableIncrementalTaskRunning:
			report.RecoverableCommittedTaskCount++
		case TableIncrementalTaskSucceeded:
			report.AlreadyReconciledTaskCount++
		default:
			report.BlockedTaskIDs = append(report.BlockedTaskIDs, id)
			report.Issues = append(report.Issues, fmt.Sprintf("committed task %s is in incompatible scheduler state %s", id, state))
		}
	}
	sort.Strings(report.BlockedTaskIDs)
	sort.Strings(report.UnresolvedOperationKeys)
	audit, auditErr := c.AuditCommittedRun()
	if auditErr != nil {
		report.Issues = append(report.Issues, "committed journal/manifest audit failed: "+auditErr.Error())
	} else {
		report.AuditDigest = audit.SnapshotDigest
		report.JournalDigest = audit.JournalDigest
		beforeDigest, digestErr := tableIncrementalTaskJournalDigest(records)
		if digestErr != nil {
			report.Issues = append(report.Issues, "could not fingerprint preflight journal: "+digestErr.Error())
		} else if audit.JournalRecordCount != len(records) || audit.JournalDigest != beforeDigest {
			report.Issues = append(report.Issues, "journal changed during preflight audit")
		}
	}
	if report.RejectedRecordCount > 0 {
		report.Issues = append(report.Issues, "journal contains rejected operations requiring explicit policy review")
	}
	if report.ExecutingRecordCount+report.PendingRecordCount+report.RetryableRecordCount > 0 {
		report.Issues = append(report.Issues, "journal contains non-committed operations requiring separate retry or ownership resolution")
	}
	if !reflect.DeepEqual(current, c.Run.Snapshot()) {
		report.Issues = append(report.Issues, "scheduler state changed during preflight")
	}
	report.Ready = len(report.Issues) == 0
	return report, nil
}
