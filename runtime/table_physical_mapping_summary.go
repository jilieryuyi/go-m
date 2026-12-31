package runtime

import "sort"

// TablePhysicalOperationMapping summarizes physical-to-logical correspondence
// for one logical operation. CandidateNodeIDs is the sorted union of candidate
// plan-node IDs observed across physical iterators; it is not an attribution.
type TablePhysicalOperationMapping struct {
	Operation       string   `json:"operation"`
	PhysicalNodes   int      `json:"physicalNodes"`
	Exact           int      `json:"exact"`
	Candidate       int      `json:"candidate"`
	Ambiguous       int      `json:"ambiguous"`
	Unmapped        int      `json:"unmapped"`
	CandidateNodeIDs []string `json:"candidateNodeIds,omitempty"`
}

// SummarizeTablePhysicalMappingsByOperation produces deterministic per-operation
// mapping diagnostics from a traversal snapshot. A fused iterator with one
// candidate for an operation is reported as candidate, not exact, because the
// physical iterator still represents a fused execution boundary.
func SummarizeTablePhysicalMappingsByOperation(snapshot TableExecutionStatsSnapshot) []TablePhysicalOperationMapping {
	type accumulator struct {
		result TablePhysicalOperationMapping
		ids map[string]struct{}
	}
	byOperation := make(map[string]*accumulator)
	for _, node := range snapshot.PhysicalNodes {
		for _, operation := range node.LogicalOperations {
			entry := byOperation[operation]
			if entry == nil {
				entry = &accumulator{result: TablePhysicalOperationMapping{Operation: operation}, ids: make(map[string]struct{})}
				byOperation[operation] = entry
			}
			entry.result.PhysicalNodes++
			ids := node.LogicalNodeIDsByOperation[operation]
			for _, id := range ids {
				if id != "" { entry.ids[id] = struct{}{} }
			}
			switch {
			case len(ids) > 1:
				entry.result.Ambiguous++
			case len(ids) == 0:
				entry.result.Unmapped++
			case node.MappingStatus == "exact" && len(node.LogicalOperations) == 1:
				entry.result.Exact++
			default:
				entry.result.Candidate++
			}
		}
	}
	operations := make([]string, 0, len(byOperation))
	for operation := range byOperation { operations = append(operations, operation) }
	sort.Strings(operations)
	result := make([]TablePhysicalOperationMapping, 0, len(operations))
	for _, operation := range operations {
		entry := byOperation[operation]
		for id := range entry.ids { entry.result.CandidateNodeIDs = append(entry.result.CandidateNodeIDs, id) }
		sort.Strings(entry.result.CandidateNodeIDs)
		result = append(result, entry.result)
	}
	return result
}
