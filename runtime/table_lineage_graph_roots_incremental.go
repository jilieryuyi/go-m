package runtime

// reindexRoots refreshes only dependency rows whose output root was added or
// redirected. Existing rows for unchanged output-to-node bindings are reused
// as detached values; removed roots disappear from the matrix.
func (i *TableLineageGraphIndex) reindexRoots(graph TableLineageGraph) *TableLineageGraphIndex {
	snapshot := cloneTableLineageGraph(graph)
	oldRoots := i.roots
	newRoots := make(map[string]string, len(snapshot.Roots))
	for _, root := range snapshot.Roots { newRoots[root.OutputName] = root.NodeID }

	oldRows := make(map[string]TableColumnDependency, len(i.dependencyMatrix))
	for _, row := range i.dependencyMatrix { oldRows[row.OutputName] = row }
	dependencies := make([]TableColumnDependency, 0, len(snapshot.Roots))
	for _, root := range snapshot.Roots {
		if oldNodeID, exists := oldRoots[root.OutputName]; exists && oldNodeID == root.NodeID {
			if row, ok := oldRows[root.OutputName]; ok {
				dependencies = append(dependencies, cloneTableColumnDependency(row))
				continue
			}
		}
		rows := buildTableColumnDependencyRows([]TableLineageRoot{root}, i.nodes, i.forward)
		if len(rows) == 1 {
			dependencies = append(dependencies, cloneTableColumnDependency(rows[0]))
		}
	}
	return &TableLineageGraphIndex{
		graph: snapshot, nodes: i.nodes, forward: i.forward, reverse: i.reverse,
		roots: newRoots, positions: i.positions,
		topological: i.topological, topologicalRanks: i.topologicalRanks,
		terminalPositions: i.terminalPositions, dependencyMatrix: dependencies,
		outputRefs: buildTableLineageOutputReferences(snapshot.Roots, i.forward),
		stableSlots: cloneLineageStableSlots(i.stableSlots),
		slotIDs: append([]string(nil), i.slotIDs...),
		slotToDense: append([]int(nil), i.slotToDense...),
		denseToSlot: append([]int(nil), i.denseToSlot...),
		forwardBySlot: i.forwardBySlot, reverseBySlot: i.reverseBySlot,
		initialized: true,
	}
}
