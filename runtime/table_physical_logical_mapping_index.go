package runtime

import (
	"fmt"
	"sort"
)

// TablePhysicalLogicalMappingIndex is a detached bidirectional index over one
// traversal's physical iterator mappings. Candidate relationships are retained
// as candidates; this index never upgrades confidence.
type TablePhysicalLogicalMappingIndex struct {
	PhysicalToLogical map[string][]TablePhysicalLogicalMapping `json:"physicalToLogical"`
	LogicalToPhysical map[string][]TablePhysicalLogicalMapping `json:"logicalToPhysical"`
}

// TablePhysicalLogicalMapping describes one operation-specific relationship
// between a physical iterator and a logical plan node.
type TablePhysicalLogicalMapping struct {
	PhysicalNodeID string `json:"physicalNodeId"`
	LogicalNodeID  string `json:"logicalNodeId,omitempty"`
	Operation      string `json:"operation"`
	MappingStatus  string `json:"mappingStatus"`
}

// BuildTablePhysicalLogicalMappingIndex builds deterministic forward and
// reverse lookup maps. It rejects malformed physical identities rather than
// silently overwriting an earlier iterator.
func BuildTablePhysicalLogicalMappingIndex(snapshot TableExecutionStatsSnapshot) (TablePhysicalLogicalMappingIndex, error) {
	index := TablePhysicalLogicalMappingIndex{
		PhysicalToLogical: make(map[string][]TablePhysicalLogicalMapping),
		LogicalToPhysical: make(map[string][]TablePhysicalLogicalMapping),
	}
	seenPhysical := make(map[string]struct{}, len(snapshot.PhysicalNodes))
	for _, node := range snapshot.PhysicalNodes {
		if node.ID == "" {
			return TablePhysicalLogicalMappingIndex{}, fmt.Errorf("physical mapping index: empty physical node ID")
		}
		if _, exists := seenPhysical[node.ID]; exists {
			return TablePhysicalLogicalMappingIndex{}, fmt.Errorf("physical mapping index: duplicate physical node ID %q", node.ID)
		}
		seenPhysical[node.ID] = struct{}{}
		operations := append([]string(nil), node.LogicalOperations...)
		sort.Strings(operations)
		for _, operation := range operations {
			if operation == "" {
				return TablePhysicalLogicalMappingIndex{}, fmt.Errorf("physical mapping index: physical node %q has empty operation", node.ID)
			}
			ids := append([]string(nil), node.LogicalNodeIDsByOperation[operation]...)
			sort.Strings(ids)
			if len(ids) == 0 {
				relationship := TablePhysicalLogicalMapping{PhysicalNodeID: node.ID, Operation: operation, MappingStatus: "unmapped"}
				index.PhysicalToLogical[node.ID] = append(index.PhysicalToLogical[node.ID], relationship)
				continue
			}
			for _, logicalID := range ids {
				if logicalID == "" {
					return TablePhysicalLogicalMappingIndex{}, fmt.Errorf("physical mapping index: physical node %q operation %q has empty logical node ID", node.ID, operation)
				}
				status := node.MappingStatus
				if len(ids) > 1 {
					status = "ambiguous"
				} else if len(operations) > 1 && status == "exact" {
					status = "candidate"
				}
				relationship := TablePhysicalLogicalMapping{
					PhysicalNodeID: node.ID, LogicalNodeID: logicalID,
					Operation: operation, MappingStatus: status,
				}
				index.PhysicalToLogical[node.ID] = append(index.PhysicalToLogical[node.ID], relationship)
				index.LogicalToPhysical[logicalID] = append(index.LogicalToPhysical[logicalID], relationship)
			}
		}
	}
	for key := range index.PhysicalToLogical {
		sortTablePhysicalLogicalMappings(index.PhysicalToLogical[key])
	}
	for key := range index.LogicalToPhysical {
		sortTablePhysicalLogicalMappings(index.LogicalToPhysical[key])
	}
	return index, nil
}

func sortTablePhysicalLogicalMappings(items []TablePhysicalLogicalMapping) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Operation != items[j].Operation { return items[i].Operation < items[j].Operation }
		if items[i].PhysicalNodeID != items[j].PhysicalNodeID { return items[i].PhysicalNodeID < items[j].PhysicalNodeID }
		return items[i].LogicalNodeID < items[j].LogicalNodeID
	})
}

// PhysicalMappingsForLogicalNode returns a detached list of physical candidates
// for a logical plan node. Unknown IDs return an empty, non-nil slice.
func (index TablePhysicalLogicalMappingIndex) PhysicalMappingsForLogicalNode(logicalNodeID string) []TablePhysicalLogicalMapping {
	items := index.LogicalToPhysical[logicalNodeID]
	return append([]TablePhysicalLogicalMapping{}, items...)
}

// LogicalMappingsForPhysicalNode returns a detached list of logical candidates
// for a physical iterator. Unmapped operation entries are included.
func (index TablePhysicalLogicalMappingIndex) LogicalMappingsForPhysicalNode(physicalNodeID string) []TablePhysicalLogicalMapping {
	items := index.PhysicalToLogical[physicalNodeID]
	return append([]TablePhysicalLogicalMapping{}, items...)
}
