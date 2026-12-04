package runtime

import "fmt"

// AffectedOutputsForNodes returns output names whose dependency closure reaches
// any requested node. Traversal follows reverse stable-slot adjacency and the
// result preserves the snapshot's root order. Duplicate node IDs are ignored.
// The index is immutable, so the query is safe to reuse across concurrent reads.
func (i *TableLineageGraphIndex) AffectedOutputsForNodes(nodeIDs []string) ([]string, error) {
	if i == nil || !i.initialized {
		return nil, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	if len(nodeIDs) == 0 {
		return nil, fmt.Errorf("at least one lineage node ID is required")
	}
	visited := make([]bool, len(i.slotIDs))
	queue := make([]int, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		if id == "" { return nil, fmt.Errorf("lineage node ID must not be empty") }
		slot, exists := i.stableSlots[id]
		if !exists || slot < 0 || slot >= len(i.slotIDs) || i.slotIDs[slot] == "" {
			return nil, fmt.Errorf("unknown lineage node ID %q", id)
		}
		if visited[slot] { continue }
		visited[slot] = true
		queue = append(queue, slot)
	}
	for head := 0; head < len(queue); head++ {
		for _, edge := range i.reverseBySlot[queue[head]] {
			previous, exists := i.stableSlots[edge.From]
			if !exists || previous < 0 || previous >= len(visited) || i.slotIDs[previous] == "" {
				return nil, fmt.Errorf("lineage edge %q -> %q references an inactive node", edge.From, edge.To)
			}
			if visited[previous] { continue }
			visited[previous] = true
			queue = append(queue, previous)
		}
	}
	outputs := make([]string, 0)
	for _, root := range i.graph.Roots {
		slot, exists := i.stableSlots[root.NodeID]
		if exists && slot >= 0 && slot < len(visited) && visited[slot] {
			outputs = append(outputs, root.OutputName)
		}
	}
	return outputs, nil
}
