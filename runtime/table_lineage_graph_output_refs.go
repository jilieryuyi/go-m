package runtime

// buildTableLineageOutputReferences builds the reverse reachability index from
// every node to the output roots whose lineage contains that node. Root order
// is preserved and duplicate paths to a shared node do not duplicate outputs.
func buildTableLineageOutputReferences(
	roots []TableLineageRoot,
	reverse map[string][]ColumnLineageGraphEdge,
) map[string][]string {
	refs := make(map[string][]string)
	for _, root := range roots {
		seen := make(map[string]struct{})
		queue := []string{root.NodeID}
		seen[root.NodeID] = struct{}{}
		for head := 0; head < len(queue); head++ {
			id := queue[head]
			refs[id] = append(refs[id], root.OutputName)
			for _, edge := range reverse[id] {
				if _, exists := seen[edge.From]; exists { continue }
				seen[edge.From] = struct{}{}
				queue = append(queue, edge.From)
			}
		}
	}
	return refs
}

// AffectedOutputsForNode returns output names whose reachable lineage contains
// nodeID. The returned slice is detached. Unknown nodes return nil.
func (i *TableLineageGraphIndex) AffectedOutputsForNode(nodeID string) []string {
	if i == nil || !i.initialized { return nil }
	refs := i.outputRefs
	if refs == nil {
		refs = buildTableLineageOutputReferences(i.graph.Roots, i.reverse)
	}
	return append([]string(nil), refs[nodeID]...)
}
