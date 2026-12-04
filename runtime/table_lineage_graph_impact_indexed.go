package runtime

import "fmt"

// BuildTableLineageGraphIndexImpactSubgraph computes the impact diff and
// extracts affected output closures through the indexes' stable-slot
// adjacency. Unlike BuildTableLineageGraphImpactSubgraph, this path does not
// rebuild temporary string-keyed adjacency maps for either snapshot.
func BuildTableLineageGraphIndexImpactSubgraph(before, after *TableLineageGraphIndex) (TableLineageGraphImpactSubgraph, error) {
	if before == nil || !before.initialized {
		return TableLineageGraphImpactSubgraph{}, fmt.Errorf("before lineage index must be initialized")
	}
	if after == nil || !after.initialized {
		return TableLineageGraphImpactSubgraph{}, fmt.Errorf("after lineage index must be initialized")
	}
	diff, err := DiffTableLineageGraphs(before.graph, after.graph)
	if err != nil {
		return TableLineageGraphImpactSubgraph{}, fmt.Errorf("diff indexed lineage graphs: %w", err)
	}

	outputs := make([]string, 0, len(diff.AffectedOutputs)+len(diff.OutputChanges))
	seen := make(map[string]struct{}, cap(outputs))
	for _, name := range diff.AffectedOutputs {
		if _, exists := seen[name]; exists { continue }
		seen[name] = struct{}{}
		outputs = append(outputs, name)
	}
	for _, change := range diff.OutputChanges {
		if _, exists := seen[change.OutputName]; exists { continue }
		seen[change.OutputName] = struct{}{}
		outputs = append(outputs, change.OutputName)
	}

	beforeNames := existingLineageOutputNames(before.graph, outputs)
	afterNames := existingLineageOutputNames(after.graph, outputs)
	result := TableLineageGraphImpactSubgraph{AffectedOutputs: outputs, Diff: diff}
	if len(beforeNames) > 0 {
		result.Before, err = before.SubgraphForOutputs(beforeNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract indexed before impact subgraph: %w", err) }
	}
	if len(afterNames) > 0 {
		result.After, err = after.SubgraphForOutputs(afterNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract indexed after impact subgraph: %w", err) }
	}
	return result, nil
}


// ApplyGraphSnapshotWithImpact reconciles the index with a target snapshot and
// returns both the new immutable index and the before/after subgraphs affected
// by that transition. The impact is derived from the exact diff used by the
// snapshot reconciliation, so callers can update state and inspect its impact
// as one operation.
func (i *TableLineageGraphIndex) ApplyGraphSnapshotWithImpact(target TableLineageGraph) (*TableLineageGraphIndex, TableLineageGraphImpactSubgraph, error) {
	if i == nil || !i.initialized {
		return nil, TableLineageGraphImpactSubgraph{}, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	next, diff, err := i.ApplyGraphSnapshot(target)
	if err != nil {
		return nil, TableLineageGraphImpactSubgraph{}, fmt.Errorf("apply target graph snapshot: %w", err)
	}
	impact, err := buildTableLineageGraphIndexImpactSubgraph(i, next, diff)
	if err != nil {
		return nil, TableLineageGraphImpactSubgraph{}, err
	}
	return next, impact, nil
}

// buildTableLineageGraphIndexImpactSubgraph extracts the output closures for a
// precomputed transition diff. Keeping this separate lets snapshot application
// reuse its already-computed diff instead of comparing both snapshots again.
func buildTableLineageGraphIndexImpactSubgraph(before, after *TableLineageGraphIndex, diff TableLineageGraphDiff) (TableLineageGraphImpactSubgraph, error) {
	outputs := make([]string, 0, len(diff.AffectedOutputs)+len(diff.OutputChanges))
	seen := make(map[string]struct{}, cap(outputs))
	for _, name := range diff.AffectedOutputs {
		if _, exists := seen[name]; exists { continue }
		seen[name] = struct{}{}
		outputs = append(outputs, name)
	}
	for _, change := range diff.OutputChanges {
		if _, exists := seen[change.OutputName]; exists { continue }
		seen[change.OutputName] = struct{}{}
		outputs = append(outputs, change.OutputName)
	}
	beforeNames := existingLineageOutputNames(before.graph, outputs)
	afterNames := existingLineageOutputNames(after.graph, outputs)
	result := TableLineageGraphImpactSubgraph{AffectedOutputs: outputs, Diff: diff}
	var err error
	if len(beforeNames) > 0 {
		result.Before, err = before.SubgraphForOutputs(beforeNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract indexed before impact subgraph: %w", err) }
	}
	if len(afterNames) > 0 {
		result.After, err = after.SubgraphForOutputs(afterNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract indexed after impact subgraph: %w", err) }
	}
	return result, nil
}
