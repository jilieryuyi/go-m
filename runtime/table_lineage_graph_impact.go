package runtime

import "fmt"

// TableLineageGraphImpactSubgraph contains the before/after dependency closures
// for every output affected by a graph diff. Each side contains only outputs
// that exist in that snapshot; an added output is absent from Before and a
// removed output is absent from After.
type TableLineageGraphImpactSubgraph struct {
	AffectedOutputs []string             `json:"affectedOutputs,omitempty"`
	Before           TableLineageGraph    `json:"before"`
	After            TableLineageGraph    `json:"after"`
	Diff             TableLineageGraphDiff `json:"diff"`
}

// BuildTableLineageGraphImpactSubgraph computes a graph diff and extracts the
// dependency closure for the affected outputs from both snapshots. It combines
// structural impact classification with output dependency changes so added,
// removed, and changed outputs are represented even when a root is present on
// only one side.
func BuildTableLineageGraphImpactSubgraph(before, after TableLineageGraph) (TableLineageGraphImpactSubgraph, error) {
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		return TableLineageGraphImpactSubgraph{}, fmt.Errorf("diff lineage graphs: %w", err)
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

	beforeNames := existingLineageOutputNames(before, outputs)
	afterNames := existingLineageOutputNames(after, outputs)
	beforeSubgraph := TableLineageGraph{}
	if len(beforeNames) > 0 {
		beforeSubgraph, err = before.SubgraphForOutputs(beforeNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract before impact subgraph: %w", err) }
	}
	afterSubgraph := TableLineageGraph{}
	if len(afterNames) > 0 {
		afterSubgraph, err = after.SubgraphForOutputs(afterNames)
		if err != nil { return TableLineageGraphImpactSubgraph{}, fmt.Errorf("extract after impact subgraph: %w", err) }
	}
	return TableLineageGraphImpactSubgraph{
		AffectedOutputs: outputs,
		Before: beforeSubgraph,
		After: afterSubgraph,
		Diff: diff,
	}, nil
}

// existingLineageOutputNames filters a stable requested output list against a
// snapshot while retaining that snapshot's root order.
func existingLineageOutputNames(graph TableLineageGraph, requested []string) []string {
	wanted := make(map[string]struct{}, len(requested))
	for _, name := range requested { wanted[name] = struct{}{} }
	result := make([]string, 0, len(wanted))
	for _, root := range graph.Roots {
		if _, ok := wanted[root.OutputName]; ok { result = append(result, root.OutputName) }
	}
	return result
}
