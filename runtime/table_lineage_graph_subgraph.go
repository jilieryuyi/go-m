package runtime

import "fmt"

// SubgraphForOutputs returns the minimal dependency subgraph reachable from the
// requested output roots. Node and edge ordering follows the source snapshot,
// not traversal order, so repeated calls are deterministic. Shared dependencies
// are represented once. The returned graph owns all of its slices.
func (g TableLineageGraph) SubgraphForOutputs(outputNames []string) (TableLineageGraph, error) {
	if err := g.Validate(); err != nil {
		return TableLineageGraph{}, fmt.Errorf("validate source lineage graph: %w", err)
	}
	if len(outputNames) == 0 {
		return TableLineageGraph{}, fmt.Errorf("at least one output name is required")
	}

	rootByName := make(map[string]TableLineageRoot, len(g.Roots))
	for _, root := range g.Roots {
		rootByName[root.OutputName] = root
	}
	selectedRoots := make([]TableLineageRoot, 0, len(outputNames))
	selectedNames := make(map[string]struct{}, len(outputNames))
	for _, name := range outputNames {
		if name == "" {
			return TableLineageGraph{}, fmt.Errorf("output name must not be empty")
		}
		if _, duplicate := selectedNames[name]; duplicate {
			return TableLineageGraph{}, fmt.Errorf("duplicate output name %q", name)
		}
		root, exists := rootByName[name]
		if !exists {
			return TableLineageGraph{}, fmt.Errorf("unknown output name %q", name)
		}
		selectedNames[name] = struct{}{}
		selectedRoots = append(selectedRoots, root)
	}

	forward := make(map[string][]string, len(g.Nodes))
	for _, edge := range g.Edges {
		forward[edge.From] = append(forward[edge.From], edge.To)
	}
	reachable := make(map[string]struct{})
	queue := make([]string, 0, len(selectedRoots))
	for _, root := range selectedRoots {
		if _, seen := reachable[root.NodeID]; seen {
			continue
		}
		reachable[root.NodeID] = struct{}{}
		queue = append(queue, root.NodeID)
	}
	for head := 0; head < len(queue); head++ {
		for _, next := range forward[queue[head]] {
			if _, seen := reachable[next]; seen {
				continue
			}
			reachable[next] = struct{}{}
			queue = append(queue, next)
		}
	}

	result := TableLineageGraph{
		Roots: append([]TableLineageRoot(nil), selectedRoots...),
		Nodes: make([]ColumnLineageGraphNode, 0, len(reachable)),
		Edges: make([]ColumnLineageGraphEdge, 0),
	}
	for _, node := range g.Nodes {
		if _, keep := reachable[node.ID]; keep {
			result.Nodes = append(result.Nodes, cloneColumnLineageGraphNode(node))
		}
	}
	for _, edge := range g.Edges {
		_, from := reachable[edge.From]
		_, to := reachable[edge.To]
		if from && to {
			result.Edges = append(result.Edges, cloneColumnLineageGraphEdge(edge))
		}
	}
	if err := result.Validate(); err != nil {
		return TableLineageGraph{}, fmt.Errorf("validate extracted lineage subgraph: %w", err)
	}
	return result, nil
}

// SubgraphForOutputs is the indexed equivalent of TableLineageGraph.SubgraphForOutputs.
func (i *TableLineageGraphIndex) SubgraphForOutputs(outputNames []string) (TableLineageGraph, error) {
	if i == nil || !i.initialized {
		return TableLineageGraph{}, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	return i.subgraphForOutputsIndexed(outputNames)
}
