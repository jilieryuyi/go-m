package runtime

import (
	"fmt"
	"sort"
)

// TableIncrementalExecutionActionReceiptAuditReport summarizes verification
// of the action receipts named by one immutable recovery plan.
type TableIncrementalExecutionActionReceiptAuditReport struct {
	RunID string
	PlanID string
	JournalDigest string
	VerifiedOperations int
	VerifiedTasks []string
}

// AuditActionReceipts cross-checks the plan, complete committed journal audit,
// task manifests, durable action receipts, and current sink records. It is
// read-only and can be run after recovery or independently by an operator.
func (e *TableIncrementalExecutionRecoveryExecutor) AuditActionReceipts(
	plan TableIncrementalExecutionRecoveryPlan,
) (TableIncrementalExecutionActionReceiptAuditReport, error) {
	report := TableIncrementalExecutionActionReceiptAuditReport{RunID:plan.RunID, PlanID:plan.PlanID}
	if e == nil || e.Coordinator == nil || e.Receipts == nil {
		return report, fmt.Errorf("recovery executor requires coordinator and action receipt store")
	}
	c := e.Coordinator
	if c.Run == nil || c.Results == nil || c.Sink == nil || c.CompletionManifests == nil {
		return report, fmt.Errorf("recovery coordinator is incomplete")
	}
	if err := validateRecoveryPlan(plan); err != nil {
		return report, fmt.Errorf("invalid recovery plan: %w", err)
	}
	if c.Run.Snapshot().RunID != plan.RunID {
		return report, fmt.Errorf("recovery plan belongs to another run")
	}

	// AuditCommittedRun supplies the producer and cooperating-file barriers.
	audit, err := c.AuditCommittedRun()
	if err != nil {
		return report, fmt.Errorf("audit committed journal before receipt audit: %w", err)
	}
	if audit.SnapshotDigest != plan.AuditDigest || audit.JournalDigest != plan.JournalDigest ||
		audit.JournalRecordCount != plan.JournalRecordCount {
		return report, fmt.Errorf("journal or completion manifests no longer match recovery plan")
	}
	report.JournalDigest = audit.JournalDigest

	seenTasks := make(map[string]struct{})
	for _, action := range plan.Actions {
		record, err := c.Results.Load(action.IdempotencyKey)
		if err != nil {
			return report, fmt.Errorf("load journal operation %q: %w", action.IdempotencyKey, err)
		}
		if record.RunID != plan.RunID || record.PlanNodeID != action.PlanNodeID ||
			record.IdempotencyKey != action.IdempotencyKey ||
			record.State != TableIncrementalTaskResultCommitted || record.FencingToken == 0 {
			return report, fmt.Errorf("journal operation %q does not match recovery action", action.IdempotencyKey)
		}
		receipt, err := e.Receipts.LoadActionReceipt(plan.RunID, plan.PlanID, action.IdempotencyKey)
		if err != nil {
			return report, fmt.Errorf("load action receipt %q: %w", action.IdempotencyKey, err)
		}
		if err := validateStoredRecoveryActionReceipt(receipt, plan, action, record); err != nil {
			return report, fmt.Errorf("audit action receipt %q: %w", action.IdempotencyKey, err)
		}
		sinkReceipt, payload, err := c.Sink.Load(action.IdempotencyKey)
		if err != nil {
			return report, fmt.Errorf("load sink evidence %q: %w", action.IdempotencyKey, err)
		}
		if err := validateRecoverySinkEvidence(sinkReceipt, payload, record); err != nil {
			return report, fmt.Errorf("audit sink evidence %q: %w", action.IdempotencyKey, err)
		}
		seenTasks[action.PlanNodeID] = struct{}{}
		report.VerifiedOperations++
	}
	for taskID := range seenTasks {
		report.VerifiedTasks = append(report.VerifiedTasks, taskID)
	}
	sort.Strings(report.VerifiedTasks)
	if report.VerifiedOperations != len(plan.Actions) {
		return report, fmt.Errorf("verified operation count differs from recovery plan")
	}
	return report, nil
}
