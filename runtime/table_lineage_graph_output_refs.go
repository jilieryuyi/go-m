package runtime

// buildTableLineageOutputReferences builds the reverse reachability index from
// every node to the output roots whose lineage contains that node. Root order
// is preserved and duplicate paths to a shared node do not duplicate outputs.
func buildTableLineageOutputReferences(
	roots []TableLineageRoot,
	forward map[string][]ColumnLineageGraphEdge,
) map[string][]string {
	refs := make(map[string][]string)
	workspace := tableLineageOutputReferenceWorkspace{
		queue: make([]string, 0),
		visited: make(map[string]struct{}),
	}
	for _, root := range roots {
		workspace.queue = workspace.queue[:0]
		clear(workspace.visited)
		workspace.queue = append(workspace.queue, root.NodeID)
		workspace.visited[root.NodeID] = struct{}{}
		for head := 0; head < len(workspace.queue); head++ {
			id := workspace.queue[head]
			refs[id] = append(refs[id], root.OutputName)
			for _, edge := range forward[id] {
				if _, exists := workspace.visited[edge.To]; exists {
					continue
				}
				workspace.visited[edge.To] = struct{}{}
				workspace.queue = append(workspace.queue, edge.To)
			}
		}
	}
	return refs
}

// tableLineageOutputReferenceWorkspace reuses per-root reachability state while
// constructing one immutable node-to-output index. It is local to the build,
// never retained by the index, and therefore needs no synchronization.
type tableLineageOutputReferenceWorkspace struct {
	queue []string
	visited map[string]struct{}
}

// AffectedOutputsForNode returns output names whose reachable lineage contains
// nodeID. The returned slice is detached. Unknown nodes return nil.
func (i *TableLineageGraphIndex) AffectedOutputsForNode(nodeID string) []string {
	if i == nil || !i.initialized {
		return nil
	}
	refs := i.outputRefs
	if refs == nil {
		refs = buildTableLineageOutputReferences(i.graph.Roots, i.forward)
	}
	return append([]string(nil), refs[nodeID]...)
}
