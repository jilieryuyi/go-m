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
	// Preserve the exact immutable snapshot representation on a no-op. Avoid
	// sending an unchanged graph through copy-on-write patch reconstruction,
	// which may normalize representation details such as nil versus empty slices.
	if reflect.DeepEqual(i.graph, target) {
		return i, diff, nil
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
		next, buildErr := i.rebuildGraphSnapshotIndex(target)
		if buildErr != nil { return nil, TableLineageGraphDiff{}, fmt.Errorf("rebuild index for changed edge metadata: %w", buildErr) }
		return next, diff, nil
	}
	next, err := i.ApplyChanges(changes)
	if err == nil && reflect.DeepEqual(next.graph, target) {
		return next, diff, nil
	}
	// Some mixed patches cannot preserve the caller's exact node/edge ordering
	// through the current copy-on-write primitives. Fall back to a validated
	// rebuild rather than returning a semantically correct but reordered graph.
	next, rebuildErr := i.rebuildGraphSnapshotIndex(target)
	if rebuildErr != nil {
		if err != nil { return nil, TableLineageGraphDiff{}, fmt.Errorf("apply derived changes (%v) and rebuild target: %w", err, rebuildErr) }
		return nil, TableLineageGraphDiff{}, fmt.Errorf("incremental result differed from target and rebuild failed: %w", rebuildErr)
	}
	return next, diff, nil
}

// rebuildGraphSnapshotIndex validates the target and preserves lineage-local
// stable slots across a conservative full rebuild.
func (i *TableLineageGraphIndex) rebuildGraphSnapshotIndex(target TableLineageGraph) (*TableLineageGraphIndex, error) {
	next, err := NewTableLineageGraphIndex(target)
	if err != nil { return nil, err }
	i.inheritStableSlots(next, target)
	return next, nil
}
