package runtime

import "fmt"

// TableLineageNodeImpact contains the output closures affected by a set of
// changed lineage nodes. Subgraph includes only roots that depend on at least
// one changed node, in the original snapshot's root order.
type TableLineageNodeImpact struct {
	NodeIDs []string `json:"nodeIds"`
	AffectedOutputs []string `json:"affectedOutputs"`
	Subgraph TableLineageGraph `json:"subgraph"`
}

// ImpactSubgraphForNodes returns the affected output names and their indexed
// dependency closures for one or more changed nodes. It performs one reverse
// reachability traversal for the complete change batch, then extracts all
// matching roots in a single indexed subgraph operation.
func (i *TableLineageGraphIndex) ImpactSubgraphForNodes(nodeIDs []string) (TableLineageNodeImpact, error) {
	if i == nil || !i.initialized {
		return TableLineageNodeImpact{}, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	outputs, err := i.AffectedOutputsForNodes(nodeIDs)
	if err != nil {
		return TableLineageNodeImpact{}, err
	}
	result := TableLineageNodeImpact{
		NodeIDs: append([]string(nil), nodeIDs...),
		AffectedOutputs: outputs,
	}
	if len(outputs) == 0 {
		return result, nil
	}
	result.Subgraph, err = i.SubgraphForOutputs(outputs)
	if err != nil {
		return TableLineageNodeImpact{}, fmt.Errorf("extract affected output subgraph: %w", err)
	}
	return result, nil
}
