package runtime

import "fmt"

// CompactStableSlots creates an equivalent index with a dense stable-slot
// space. The returned remap maps each old slot to its new slot; deleted
// tombstones map to -1. Compaction is explicit because callers holding old
// slot IDs must apply the remap before using slots against the new index.
func (i *TableLineageGraphIndex) CompactStableSlots() (*TableLineageGraphIndex, []int, error) {
	if i == nil || !i.initialized {
		return nil, nil, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	next, err := NewTableLineageGraphIndex(i.graph)
	if err != nil {
		return nil, nil, fmt.Errorf("rebuild compact lineage index: %w", err)
	}
	remap := make([]int, len(i.slotIDs))
	for slot := range remap { remap[slot] = -1 }
	next.stableSlots = make(map[string]int, len(i.graph.Nodes))
	next.slotIDs = make([]string, 0, len(i.graph.Nodes))
	for _, node := range i.graph.Nodes {
		oldSlot, exists := i.stableSlots[node.ID]
		if !exists { return nil, nil, fmt.Errorf("live node %q has no stable slot", node.ID) }
		newSlot := len(next.slotIDs)
		next.stableSlots[node.ID] = newSlot
		next.slotIDs = append(next.slotIDs, node.ID)
		if oldSlot < 0 || oldSlot >= len(remap) { return nil, nil, fmt.Errorf("node %q has invalid old stable slot %d", node.ID, oldSlot) }
		remap[oldSlot] = newSlot
	}
	rebuildLineageSlotDenseMaps(next)
	rebuildLineageStableSlotAdjacency(next)
	if err := next.ValidateStableSlotMappings(); err != nil { return nil, nil, fmt.Errorf("validate compact stable slots: %w", err) }
	if err := next.ValidateStableSlotAdjacency(); err != nil { return nil, nil, fmt.Errorf("validate compact stable-slot adjacency: %w", err) }
	return next, remap, nil
}
