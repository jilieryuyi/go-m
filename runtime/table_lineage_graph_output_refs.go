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
		workspace.nextGeneration()
		workspace.queue = append(workspace.queue, root.NodeID)
		workspace.visited[root.NodeID] = workspace.generation
		for head := 0; head < len(workspace.queue); head++ {
			id := workspace.queue[head]
			refs[id] = append(refs[id], root.OutputName)
			for _, edge := range forward[id] {
				if workspace.visited[edge.To] == workspace.generation {
					continue
				}
				workspace.visited[edge.To] = workspace.generation
				workspace.queue = append(workspace.queue, edge.To)
			}
		}
	}
	return refs
}

// tableLineageOutputReferenceWorkspace reuses per-root reachability state while
// constructing one immutable node-to-output index. Generation stamps avoid
// clearing the visited map for each root. It is local to the build, never
// retained by the index, and therefore needs no synchronization.
type tableLineageOutputReferenceWorkspace struct {
	queue []string
	visited map[string]uint64
	generation uint64
}

func (w *tableLineageOutputReferenceWorkspace) nextGeneration() {
	w.generation++
	if w.generation == 0 {
		clear(w.visited)
		w.generation = 1
	}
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
