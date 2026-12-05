package runtime

import (
	"fmt"
	"time"
)

// TableIncrementalTaskOperationInput is one logical operation result produced
// by a task. Identity must be stable across retries; Result is opaque bytes.
type TableIncrementalTaskOperationInput struct {
	Identity string
	Result []byte
}

// TableIncrementalTaskCompletionManifestPublisher is the write capability
// required by the producer protocol. It is intentionally separate from the
// read-only recovery interface.
type TableIncrementalTaskCompletionManifestPublisher interface {
	PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest) error
}

// CommitTaskExecutionOperations commits every operation journal entry before
// publishing the immutable completion manifest. A retry may safely encounter
// already-committed operations: Begin reports replay and the original bytes
// are retained. The method never publishes a manifest after a partial failure.
//
// This is an ordered, recoverable protocol, not a cross-file transaction.
// If the process stops before manifest publication, recovery rejects the
// unsealed multi-operation task; the producer may retry with a valid lease.
func (r *TableIncrementalExecutionRun) CommitTaskExecutionOperations(
	store TableIncrementalTaskResultStore,
	manifests TableIncrementalTaskCompletionManifestReadWriter,
	lease TableIncrementalTaskLease,
	operations []TableIncrementalTaskOperationInput,
	now time.Time,
) ([]TableIncrementalTaskExecutionResult, error) {
	if r == nil || store == nil || manifests == nil {
		return nil, fmt.Errorf("execution run, result store, and manifest publisher are required")
	}
	// Hold a shared gate for the whole multi-record publication. Strict audits
	// take the exclusive side, so they cannot observe a partial producer batch.
	r.operationCommitGate.RLock()
	defer r.operationCommitGate.RUnlock()
	unlockFileBarrier, err := acquireTaskOperationRunFileBarrier(store, manifests, lease.RunID)
	if err != nil { return nil, err }
	defer unlockFileBarrier()
	if len(operations) == 0 {
		return nil, fmt.Errorf("at least one task operation is required")
	}
	seen := make(map[string]struct{}, len(operations))
	keys := make([]string, 0, len(operations))
	results := make([]TableIncrementalTaskExecutionResult, 0, len(operations))
	for _, operation := range operations {
		if operation.Identity == "" {
			return nil, fmt.Errorf("task operation identity must not be empty")
		}
		if _, exists := seen[operation.Identity]; exists {
			return nil, fmt.Errorf("duplicate task operation identity %q", operation.Identity)
		}
		seen[operation.Identity] = struct{}{}
		key, err := TableIncrementalTaskIdempotencyKey(lease.RunID, lease.PlanNodeID, operation.Identity)
		if err != nil { return nil, err }
		record, replay, err := r.BeginTaskExecutionResult(store, lease, operation.Identity, now)
		if err != nil { return nil, fmt.Errorf("begin task operation %q: %w", operation.Identity, err) }
		if replay {
			if record.IdempotencyKey != key || record.State != TableIncrementalTaskResultCommitted {
				return nil, fmt.Errorf("replayed task operation %q is not committed", operation.Identity)
			}
			// Preserve the first committed value. A retry's newly computed bytes
			// must never overwrite an operation that has already committed.
			results = append(results, record)
			keys = append(keys, key)
			continue
		}
		record, err = r.CommitTaskExecutionResult(store, lease, operation.Identity, operation.Result, now)
		if err != nil { return nil, fmt.Errorf("commit task operation %q: %w", operation.Identity, err) }
		results = append(results, record)
		keys = append(keys, key)
	}
	if err := manifests.PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest{
		RunID: lease.RunID, PlanNodeID: lease.PlanNodeID, OperationKeys: keys, CompletedAt: now,
	}); err != nil {
		return results, fmt.Errorf("publish task completion manifest after all operation commits: %w", err)
	}
	return results, nil
}
