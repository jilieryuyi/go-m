package runtime

import (
	"fmt"
	"reflect"
)

// ApplyGraphSnapshot reconciles this immutable index with a validated target
// graph. It derives a change set from the current snapshot and uses the
// existing copy-on-write patch paths for structural additions/removals. Edge
// metadata replacements that retain the same edge identity use a validated
// rebuild fallback because ApplyChanges models edge identity as immutable.
func (i *TableLineageGraphIndex) ApplyGraphSnapshot(target TableLineageGraph) (*TableLineageGraphIndex, TableLineageGraphDiff, error) {
	if i == nil || !i.initialized {
		return nil, TableLineageGraphDiff{}, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	diff, err := DiffTableLineageGraphs(i.graph, target)
	if err != nil {
		return nil, TableLineageGraphDiff{}, fmt.Errorf("diff target lineage graph: %w", err)
	}
	changes := TableLineageGraphChangeSet{
		AddedNodes: make([]ColumnLineageGraphNode, 0, len(diff.AddedNodes)),
		UpdatedNodes: make([]ColumnLineageGraphNode, 0, len(diff.ChangedNodes)),
		RemovedNodeIDs: make([]string, 0, len(diff.RemovedNodes)),
		AddedEdges: make([]ColumnLineageGraphEdge, 0, len(diff.AddedEdges)),
		RemovedEdges: make([]ColumnLineageGraphEdge, 0, len(diff.RemovedEdges)),
	}
	for _, node := range diff.AddedNodes { changes.AddedNodes = append(changes.AddedNodes, cloneColumnLineageGraphNode(node)) }
	for _, change := range diff.ChangedNodes { changes.UpdatedNodes = append(changes.UpdatedNodes, cloneColumnLineageGraphNode(change.After)) }
	for _, node := range diff.RemovedNodes { changes.RemovedNodeIDs = append(changes.RemovedNodeIDs, node.ID) }
	for _, edge := range diff.AddedEdges { changes.AddedEdges = append(changes.AddedEdges, cloneColumnLineageGraphEdge(edge)) }
	for _, edge := range diff.RemovedEdges { changes.RemovedEdges = append(changes.RemovedEdges, cloneColumnLineageGraphEdge(edge)) }

	if !reflect.DeepEqual(i.graph.Roots, target.Roots) {
		roots := append([]TableLineageRoot(nil), target.Roots...)
		changes.Roots = &roots
	}
	if len(diff.ChangedEdges) > 0 {
		// A changed edge has the same stable identity but different metadata.
		// Avoid pretending it is a remove+add (which is intentionally rejected
		// by ApplyChanges); rebuild the target and retain lineage-local slots.
		next, buildErr := NewTableLineageGraphIndex(target)
		if buildErr != nil { return nil, TableLineageGraphDiff{}, fmt.Errorf("rebuild index for changed edge metadata: %w", buildErr) }
		i.inheritStableSlots(next, target)
		return next, diff, nil
	}
	next, err := i.ApplyChanges(changes)
	if err != nil { return nil, TableLineageGraphDiff{}, fmt.Errorf("apply derived lineage graph changes: %w", err) }
	if !reflect.DeepEqual(next.graph, target) {
		return nil, TableLineageGraphDiff{}, fmt.Errorf("incremental graph does not match target snapshot")
	}
	return next, diff, nil
}
