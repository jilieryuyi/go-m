package runtime

import (
	"fmt"
	"errors"
	"sort"
)

type committedTaskOperationGroup struct {
	PlanNodeID string
	Operations []TableIncrementalTaskExecutionResult
}

// groupCommittedTaskOperations validates operation-level completion before a
// task can be exposed as succeeded. Legacy single-operation records remain
// compatible; multi-operation tasks require an immutable completion manifest.
func groupCommittedTaskOperations(records []TableIncrementalTaskExecutionResult, runID string, manifests TableIncrementalTaskCompletionManifestStore) ([]committedTaskOperationGroup, error) {
	byTask := make(map[string][]TableIncrementalTaskExecutionResult)
	for _, record := range records {
		if record.State != TableIncrementalTaskResultCommitted { continue }
		if record.RunID != runID || record.PlanNodeID == "" || record.IdempotencyKey == "" || record.FencingToken == 0 { return nil, fmt.Errorf("task result journal contains an invalid identity for run %q", runID) }
		byTask[record.PlanNodeID] = append(byTask[record.PlanNodeID], record)
	}
	ids := make([]string, 0, len(byTask))
	for id := range byTask { ids = append(ids, id) }
	sort.Strings(ids)
	groups := make([]committedTaskOperationGroup, 0, len(ids))
	for _, id := range ids {
		operations := byTask[id]
		sort.Slice(operations, func(i, j int) bool { return operations[i].IdempotencyKey < operations[j].IdempotencyKey })
		// A task is one scheduler ownership unit. Its committed operations must
		// therefore share one worker and one fencing token; otherwise a manifest
		// could accidentally combine outputs from different lease generations.
		generation := operations[0]
		if generation.WorkerID == "" || generation.FencingToken == 0 {
			return nil, fmt.Errorf("task %q has an incomplete committed ownership identity", id)
		}
		for _, operation := range operations[1:] {
			if operation.FencingToken != generation.FencingToken || operation.WorkerID != generation.WorkerID {
				return nil, fmt.Errorf("%w: task %q mixes worker/token identities (%q/%d and %q/%d)",
					ErrTableIncrementalTaskResultMixedFencingGeneration, id,
					generation.WorkerID, generation.FencingToken, operation.WorkerID, operation.FencingToken)
			}
		}
		if len(operations) > 1 && manifests == nil {
			return nil, fmt.Errorf("task %q has %d committed operations but no completion manifest store is configured", id, len(operations))
		}
		if manifests != nil {
			manifest, err := manifests.LoadTaskCompletionManifest(runID, id)
			if err != nil {
				// A missing manifest remains compatible only with the historical
				// one-operation protocol. Corrupt or inaccessible manifests fail closed.
				if len(operations) == 1 && errors.Is(err, ErrTableIncrementalTaskCompletionManifestNotFound) {
					groups = append(groups, committedTaskOperationGroup{PlanNodeID:id, Operations:operations})
					continue
				}
				return nil, fmt.Errorf("task %q operation set is not sealed: %w", id, err)
			}
			if manifest.RunID != runID || manifest.PlanNodeID != id || len(manifest.OperationKeys) != len(operations) {
				return nil, fmt.Errorf("task %q completion manifest does not match committed operation set", id)
			}
			for i, operation := range operations {
				if manifest.OperationKeys[i] != operation.IdempotencyKey {
					return nil, fmt.Errorf("task %q completion manifest does not match committed operation set", id)
				}
			}
		}
		groups = append(groups, committedTaskOperationGroup{PlanNodeID:id, Operations:operations})
	}
	return groups, nil
}
