package runtime

import "fmt"

// subgraphForOutputsIndexed extracts an output dependency subgraph using the
// immutable index's stable-slot adjacency. It avoids rebuilding the string-keyed
// adjacency map used by TableLineageGraph.SubgraphForOutputs.
func (i *TableLineageGraphIndex) subgraphForOutputsIndexed(outputNames []string) (TableLineageGraph, error) {
	if len(outputNames) == 0 {
		return TableLineageGraph{}, fmt.Errorf("at least one output name is required")
	}

	selectedRoots := make([]TableLineageRoot, 0, len(outputNames))
	selected := make(map[string]struct{}, len(outputNames))
	for _, name := range outputNames {
		if name == "" {
			return TableLineageGraph{}, fmt.Errorf("output name must not be empty")
		}
		if _, duplicate := selected[name]; duplicate {
			return TableLineageGraph{}, fmt.Errorf("duplicate output name %q", name)
		}
		nodeID, exists := i.roots[name]
		if !exists {
			return TableLineageGraph{}, fmt.Errorf("unknown output name %q", name)
		}
		selected[name] = struct{}{}
		selectedRoots = append(selectedRoots, TableLineageRoot{OutputName: name, NodeID: nodeID})
	}

	// Traverse stable slots so the query can reuse the index's existing
	// adjacency buckets and remain correct after dense positions are compacted.
	reachable := make([]bool, len(i.slotIDs))
	queue := make([]int, 0, len(selectedRoots))
	for _, root := range selectedRoots {
		slot, exists := i.stableSlots[root.NodeID]
		if !exists || slot < 0 || slot >= len(reachable) || i.slotIDs[slot] == "" {
			return TableLineageGraph{}, fmt.Errorf("lineage output %q references an inactive root node %q", root.OutputName, root.NodeID)
		}
		if reachable[slot] {
			continue
		}
		reachable[slot] = true
		queue = append(queue, slot)
	}
	for head := 0; head < len(queue); head++ {
		for _, edge := range i.forwardBySlot[queue[head]] {
			nextSlot, exists := i.stableSlots[edge.To]
			if !exists || nextSlot < 0 || nextSlot >= len(reachable) || i.slotIDs[nextSlot] == "" {
				return TableLineageGraph{}, fmt.Errorf("lineage edge %q -> %q references an inactive node", edge.From, edge.To)
			}
			if reachable[nextSlot] {
				continue
			}
			reachable[nextSlot] = true
			queue = append(queue, nextSlot)
		}
	}

	nodeCount := 0
	for _, isReachable := range reachable {
		if isReachable {
			nodeCount++
		}
	}
	edgeCount := 0
	for _, edge := range i.graph.Edges {
		fromSlot, fromExists := i.stableSlots[edge.From]
		toSlot, toExists := i.stableSlots[edge.To]
		if fromExists && toExists && reachable[fromSlot] && reachable[toSlot] {
			edgeCount++
		}
	}

	result := TableLineageGraph{
		Roots: append([]TableLineageRoot(nil), selectedRoots...),
		Nodes: make([]ColumnLineageGraphNode, 0, nodeCount),
		Edges: make([]ColumnLineageGraphEdge, 0, edgeCount),
	}
	for _, node := range i.graph.Nodes {
		slot, exists := i.stableSlots[node.ID]
		if exists && slot >= 0 && slot < len(reachable) && reachable[slot] {
			result.Nodes = append(result.Nodes, cloneColumnLineageGraphNode(node))
		}
	}
	for _, edge := range i.graph.Edges {
		fromSlot, fromExists := i.stableSlots[edge.From]
		toSlot, toExists := i.stableSlots[edge.To]
		if fromExists && toExists && reachable[fromSlot] && reachable[toSlot] {
			result.Edges = append(result.Edges, cloneColumnLineageGraphEdge(edge))
		}
	}
	if err := result.Validate(); err != nil {
		return TableLineageGraph{}, fmt.Errorf("validate extracted indexed lineage subgraph: %w", err)
	}
	return result, nil
}
