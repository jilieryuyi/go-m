package runtime

import (
	"fmt"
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
		if len(operations) > 1 {
			if manifests == nil { return nil, fmt.Errorf("task %q has %d committed operations but no completion manifest store is configured", id, len(operations)) }
			manifest, err := manifests.LoadTaskCompletionManifest(runID, id)
			if err != nil { return nil, fmt.Errorf("task %q operation set is not sealed: %w", id, err) }
			if manifest.RunID != runID || manifest.PlanNodeID != id || len(manifest.OperationKeys) != len(operations) { return nil, fmt.Errorf("task %q completion manifest does not match committed operation set", id) }
			for i, operation := range operations { if manifest.OperationKeys[i] != operation.IdempotencyKey { return nil, fmt.Errorf("task %q completion manifest does not match committed operation set", id) } }
		}
		groups = append(groups, committedTaskOperationGroup{PlanNodeID:id, Operations:operations})
	}
	return groups, nil
}
