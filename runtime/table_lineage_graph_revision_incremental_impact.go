package runtime

import ("fmt"; "sort")

// TableLineageOutputIncrementalImpact describes the conservative recomputation
// decision for one output across the first and last snapshots.
type TableLineageOutputIncrementalImpact struct {
	OutputName string `json:"outputName"`
	RecomputeNodeIDs []string `json:"recomputeNodeIds,omitempty"`
	ReusableNodeIDs []string `json:"reusableNodeIds,omitempty"`
	RemovedNodeIDs []string `json:"removedNodeIds,omitempty"`
	AddedPathCount int `json:"addedPathCount"`
	RemovedPathCount int `json:"removedPathCount"`
	MatchedPathCount int `json:"matchedPathCount"`
}

// TableLineageIncrementalImpact is a conservative, endpoint-based incremental
// execution plan. RecomputeNodeIDs are nodes on newly introduced routes;
// ReusableNodeIDs are nodes on matched routes or unaffected portions of the
// impacted output subgraph. RemovedNodeIDs no longer exist in the final graph.
// The plan never claims that a node is reusable when its route identity changed.
type TableLineageIncrementalImpact struct {
	Outputs []TableLineageOutputIncrementalImpact `json:"outputs"`
	RecomputeNodeIDs []string `json:"recomputeNodeIds,omitempty"`
	ReusableNodeIDs []string `json:"reusableNodeIds,omitempty"`
	RemovedNodeIDs []string `json:"removedNodeIds,omitempty"`
}

// TableLineageGraphRevisionIncrementalImpact derives a conservative node-level
// recomputation plan from cross-revision path mappings. A newly introduced path
// invalidates its final-snapshot nodes; a removed path contributes only removed
// identities; a matched path remains reusable. Results are stable and deduped
// in output/path traversal order. This API reports lineage-level candidates;
// execution engines must still account for operator purity and external inputs.
func TableLineageGraphRevisionIncrementalImpact(impact TableLineageGraphRevisionImpact) (TableLineageIncrementalImpact, error) {
	mappings, err := TableLineageGraphRevisionPathMappings(impact)
	if err != nil { return TableLineageIncrementalImpact{}, fmt.Errorf("build revision path mappings: %w",err) }
	result:=TableLineageIncrementalImpact{Outputs:make([]TableLineageOutputIncrementalImpact,0)}
	outputIndex:=make(map[string]int)
	globalRecompute:=make(map[string]struct{})
	globalReusable:=make(map[string]struct{})
	globalRemoved:=make(map[string]struct{})
	afterNodeIDs:=make(map[string]struct{},len(impact.After.Nodes))
	for _, node := range impact.After.Nodes { afterNodeIDs[node.ID]=struct{}{} }
	for _,match:=range mappings.Paths {
		index,ok:=outputIndex[match.OutputName]
		if !ok {
			index=len(result.Outputs); outputIndex[match.OutputName]=index
			result.Outputs=append(result.Outputs,TableLineageOutputIncrementalImpact{OutputName:match.OutputName})
		}
		out:=&result.Outputs[index]
		switch match.Kind {
		case "added":
			out.AddedPathCount++
			for _,id:=range match.After.NodeIDs {
				out.RecomputeNodeIDs=appendUniqueLineageName(out.RecomputeNodeIDs,id)
				globalRecompute[id]=struct{}{}
			}
		case "removed":
			out.RemovedPathCount++
			for _,id:=range match.Before.NodeIDs {
				if _, stillPresent := afterNodeIDs[id]; stillPresent { continue }
				out.RemovedNodeIDs=appendUniqueLineageName(out.RemovedNodeIDs,id)
				globalRemoved[id]=struct{}{}
			}
		case "matched":
			out.MatchedPathCount++
			for _,id:=range match.After.NodeIDs {
				out.ReusableNodeIDs=appendUniqueLineageName(out.ReusableNodeIDs,id)
				globalReusable[id]=struct{}{}
			}
		default:
			return TableLineageIncrementalImpact{},fmt.Errorf("unknown revision path match kind %q",match.Kind)
		}
	}
	// Invalidation is global: a node shared by outputs cannot be reported as
	// reusable for one output when another output introduces a route through it.
	// Apply the global decision to every per-output view before aggregating.
	for i := range result.Outputs {
		output := &result.Outputs[i]
		for _, id := range output.RecomputeNodeIDs {
			result.RecomputeNodeIDs = appendUniqueLineageName(result.RecomputeNodeIDs, id)
		}
		filtered := output.ReusableNodeIDs[:0]
		for _, id := range output.ReusableNodeIDs {
			if _, invalidated := globalRecompute[id]; invalidated {
				continue
			}
			filtered = append(filtered, id)
		}
		output.ReusableNodeIDs = filtered
	}
	for id := range globalReusable {
		if _, invalidated := globalRecompute[id]; invalidated {
			continue
		}
		result.ReusableNodeIDs = append(result.ReusableNodeIDs, id)
	}
	for id := range globalRemoved {
		result.RemovedNodeIDs = append(result.RemovedNodeIDs, id)
	}
	// Sort aggregate sets for deterministic serialization independent of map iteration.
	sort.Strings(result.RecomputeNodeIDs)
	sort.Strings(result.ReusableNodeIDs)
	sort.Strings(result.RemovedNodeIDs)
	return result,nil
}
