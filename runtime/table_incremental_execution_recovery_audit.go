package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// TableIncrementalTaskCompletionAuditEntry describes one task's verified
// committed operation set. OperationKeys are detached and sorted.
type TableIncrementalTaskCompletionAuditEntry struct {
	PlanNodeID string
	OperationCount int
	OperationKeys []string
}

// TableIncrementalTaskCompletionAuditReport is a point-in-time audit of every
// committed task operation in one run. It does not mutate scheduler or sink.
type TableIncrementalTaskCompletionAuditReport struct {
	RunID string
	SnapshotVersion int
	SnapshotDigest string
	JournalRecordCount int
	JournalDigest string
	CommittedOperationCount int
	Tasks []TableIncrementalTaskCompletionAuditEntry
}

// AuditCommittedRun verifies that every committed operation in the journal is
// named exactly once by its task's durable completion manifest. Unlike normal
// recovery's legacy single-operation compatibility path, this audit is strict:
// every task with committed output must have a manifest.
func (c *TableIncrementalExecutionRecoveryCoordinator) AuditCommittedRun() (TableIncrementalTaskCompletionAuditReport, error) {
	if c == nil || c.Run == nil || c.Results == nil || c.CompletionManifests == nil {
		return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("audit requires run, result store, and completion manifest store")
	}
	lister, ok := c.Results.(TableIncrementalTaskResultLister)
	if !ok {
		return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task result store does not support run enumeration")
	}
	// Exclude producer batches until their journal records and immutable manifest
	// are both visible. Producers using CommitTaskExecutionOperations take RLock.
	c.Run.operationCommitGate.Lock()
	defer c.Run.operationCommitGate.Unlock()
	runID := c.Run.Snapshot().RunID
	unlockFileBarrier, err := acquireTaskOperationRunFileBarrier(c.Results, c.CompletionManifests, runID)
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, err }
	defer unlockFileBarrier()
	records, err := lister.ListByRun(runID)
	if err != nil {
		return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("list task results for audit: %w", err)
	}
	seenKeys := make(map[string]struct{}, len(records))
	for _, record := range records {
		if record.RunID != runID || record.PlanNodeID == "" || record.IdempotencyKey == "" || record.FencingToken == 0 || !validTaskResultState(record.State) {
			return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task result journal contains invalid record identity or state")
		}
		if _, exists := seenKeys[record.IdempotencyKey]; exists {
			return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task result journal contains duplicate idempotency key %q", record.IdempotencyKey)
		}
		seenKeys[record.IdempotencyKey] = struct{}{}
	}
	groups, err := groupCommittedTaskOperations(records, runID, c.CompletionManifests)
	if err != nil {
		return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("group committed task operations: %w", err)
	}
	report := TableIncrementalTaskCompletionAuditReport{RunID: runID, SnapshotVersion: 1}
	for _, group := range groups {
		manifest, err := c.CompletionManifests.LoadTaskCompletionManifest(runID, group.PlanNodeID)
		if err != nil {
			return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task %q has no auditable completion manifest: %w", group.PlanNodeID, err)
		}
		if manifest.RunID != runID || manifest.PlanNodeID != group.PlanNodeID {
			return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task %q completion manifest identity mismatch", group.PlanNodeID)
		}
		if len(manifest.OperationKeys) != len(group.Operations) {
			return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task %q manifest operation count %d differs from committed journal count %d", group.PlanNodeID, len(manifest.OperationKeys), len(group.Operations))
		}
		keys := make([]string, len(group.Operations))
		for i, operation := range group.Operations {
			keys[i] = operation.IdempotencyKey
			if manifest.OperationKeys[i] != operation.IdempotencyKey {
				return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("task %q manifest contains missing, extra, or mismatched operation key", group.PlanNodeID)
			}
		}
		sort.Strings(keys)
		report.Tasks = append(report.Tasks, TableIncrementalTaskCompletionAuditEntry{
			PlanNodeID: group.PlanNodeID,
			OperationCount: len(keys),
			OperationKeys: keys,
		})
		report.CommittedOperationCount += len(keys)
	}
	sort.Slice(report.Tasks, func(i, j int) bool { return report.Tasks[i].PlanNodeID < report.Tasks[j].PlanNodeID })
	// Include the complete journal records (including opaque result bytes) in
	// the digest so consumers can identify the exact audited point-in-time set.
	digestRecords := canonicalTaskExecutionJournalRecords(records)
	journalDigest, err := tableIncrementalTaskJournalDigest(digestRecords)
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, err }
	report.JournalRecordCount = len(digestRecords)
	report.JournalDigest = journalDigest
	digestInput, err := json.Marshal(struct {
		Version int
		Report TableIncrementalTaskCompletionAuditReport
		Records []TableIncrementalTaskExecutionResult
	}{Version: 1, Report: report, Records: digestRecords})
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("encode audit snapshot digest input: %w", err) }
	sum := sha256.Sum256(digestInput)
	report.SnapshotDigest = hex.EncodeToString(sum[:])
	return report, nil
}


// canonicalTaskExecutionJournalRecords returns a detached, deterministic copy.
func canonicalTaskExecutionJournalRecords(records []TableIncrementalTaskExecutionResult) []TableIncrementalTaskExecutionResult {
	canonical := append([]TableIncrementalTaskExecutionResult(nil), records...)
	sort.Slice(canonical, func(i, j int) bool { return canonical[i].IdempotencyKey < canonical[j].IdempotencyKey })
	return canonical
}

func tableIncrementalTaskJournalDigest(records []TableIncrementalTaskExecutionResult) (string, error) {
	data, err := json.Marshal(canonicalTaskExecutionJournalRecords(records))
	if err != nil { return "", fmt.Errorf("encode audit journal digest input: %w", err) }
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
