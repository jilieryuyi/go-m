package runtime

import "reflect"

// TableLineageDependencyChangeKind identifies the shallowest dependency layer
// that changed for an output between the first and final revision snapshots.
type TableLineageDependencyChangeKind string

const (
	TableLineageDependencyAdded TableLineageDependencyChangeKind = "added"
	TableLineageDependencyRemoved TableLineageDependencyChangeKind = "removed"
	TableLineageDependencyDirect TableLineageDependencyChangeKind = "direct"
	TableLineageDependencyIndirect TableLineageDependencyChangeKind = "indirect"
	TableLineageDependencyUnchanged TableLineageDependencyChangeKind = "unchanged"
)

// TableLineageOutputDependencyChange describes endpoint dependency changes for
// one output. DirectEdgesBefore/After contain the output root's immediate
// dependencies; IndirectNodeIDsBefore/After list the downstream closure beyond
// those immediate dependencies. The graph snapshots are not retained.
type TableLineageOutputDependencyChange struct {
	OutputName string `json:"outputName"`
	Kind TableLineageDependencyChangeKind `json:"kind"`
	DirectEdgesBefore []ColumnLineageGraphEdge `json:"directEdgesBefore,omitempty"`
	DirectEdgesAfter []ColumnLineageGraphEdge `json:"directEdgesAfter,omitempty"`
	IndirectNodeIDsBefore []string `json:"indirectNodeIdsBefore,omitempty"`
	IndirectNodeIDsAfter []string `json:"indirectNodeIdsAfter,omitempty"`
	IndirectNodesBefore []ColumnLineageGraphNode `json:"indirectNodesBefore,omitempty"`
	IndirectNodesAfter []ColumnLineageGraphNode `json:"indirectNodesAfter,omitempty"`
	IndirectEdgesBefore []ColumnLineageGraphEdge `json:"indirectEdgesBefore,omitempty"`
	IndirectEdgesAfter []ColumnLineageGraphEdge `json:"indirectEdgesAfter,omitempty"`
}

// TableLineageGraphRevisionDependencyChanges classifies first-to-last output
// dependency changes. It intentionally uses FinalStateDiff's output set rather
// than the union of transition changes: intermediate-only edits are not net
// changes and remain available through the transition event stream.
//
// A changed root or changed immediate edge is classified as direct. If the
// immediate edges are identical but a deeper node or edge differs, it is
// classified as indirect. Added and removed outputs are classified separately.
func TableLineageGraphRevisionDependencyChanges(impact TableLineageGraphRevisionImpact) []TableLineageOutputDependencyChange {
	names := append([]string(nil), impact.FinalStateAffectedOutputs...)
	if len(names) == 0 {
		for _, change := range impact.FinalStateDiff.OutputChanges {
			names = appendUniqueLineageName(names, change.OutputName)
		}
	}
	result := make([]TableLineageOutputDependencyChange, 0, len(names))
	for _, name := range names {
		beforeRoot, beforeOK := lineageRootForOutput(impact.Before, name)
		afterRoot, afterOK := lineageRootForOutput(impact.After, name)
		change := TableLineageOutputDependencyChange{OutputName:name}
		switch {
		case !beforeOK && afterOK:
			change.Kind = TableLineageDependencyAdded
		case beforeOK && !afterOK:
			change.Kind = TableLineageDependencyRemoved
		case !beforeOK && !afterOK:
			continue
		default:
			change.DirectEdgesBefore = lineageDirectEdges(impact.Before, beforeRoot.NodeID)
			change.DirectEdgesAfter = lineageDirectEdges(impact.After, afterRoot.NodeID)
			change.IndirectNodeIDsBefore, change.IndirectNodesBefore, change.IndirectEdgesBefore = lineageIndirectSnapshot(impact.Before, beforeRoot.NodeID)
			change.IndirectNodeIDsAfter, change.IndirectNodesAfter, change.IndirectEdgesAfter = lineageIndirectSnapshot(impact.After, afterRoot.NodeID)
			switch {
			case beforeRoot.NodeID != afterRoot.NodeID || !reflect.DeepEqual(change.DirectEdgesBefore, change.DirectEdgesAfter):
				change.Kind = TableLineageDependencyDirect
			case !reflect.DeepEqual(change.IndirectNodeIDsBefore, change.IndirectNodeIDsAfter) ||
				!reflect.DeepEqual(change.IndirectNodesBefore, change.IndirectNodesAfter) ||
				!reflect.DeepEqual(change.IndirectEdgesBefore, change.IndirectEdgesAfter):
				change.Kind = TableLineageDependencyIndirect
			default:
				change.Kind = TableLineageDependencyUnchanged
			}
		}
		result = append(result, change)
	}
	return result
}

func lineageRootForOutput(graph TableLineageGraph, name string) (TableLineageRoot, bool) {
	for _, root := range graph.Roots {
		if root.OutputName == name { return root, true }
	}
	return TableLineageRoot{}, false
}

func lineageDirectEdges(graph TableLineageGraph, rootID string) []ColumnLineageGraphEdge {
	result := make([]ColumnLineageGraphEdge, 0)
	for _, edge := range graph.Edges {
		if edge.From == rootID { result = append(result, cloneColumnLineageGraphEdge(edge)) }
	}
	return result
}

func lineageIndirectSnapshot(graph TableLineageGraph, rootID string) ([]string, []ColumnLineageGraphNode, []ColumnLineageGraphEdge) {
	forward := make(map[string][]string, len(graph.Nodes))
	for _, edge := range graph.Edges { forward[edge.From] = append(forward[edge.From], edge.To) }
	seen := map[string]struct{}{rootID:{}}
	queue := make([]string, 0, len(graph.Nodes))
	for _, id := range forward[rootID] {
		if _, ok := seen[id]; ok { continue }
		seen[id] = struct{}{}
		queue = append(queue, id)
	}
	for head:=0; head<len(queue); head++ {
		for _, next := range forward[queue[head]] {
			if _, ok := seen[next]; ok { continue }
			seen[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	nodeByID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	for _, node := range graph.Nodes { nodeByID[node.ID] = node }
	nodes := make([]ColumnLineageGraphNode, 0, len(queue))
	for _, id := range queue {
		if node, ok := nodeByID[id]; ok { nodes = append(nodes, cloneColumnLineageGraphNode(node)) }
	}
	edges := make([]ColumnLineageGraphEdge, 0)
	for _, edge := range graph.Edges {
		if edge.From == rootID { continue }
		if _, fromOK := seen[edge.From]; fromOK {
			if _, toOK := seen[edge.To]; toOK { edges = append(edges, cloneColumnLineageGraphEdge(edge)) }
		}
	}
	return append([]string(nil), queue...), nodes, edges
}

func appendUniqueLineageName(values []string, name string) []string {
	for _, value := range values { if value == name { return values } }
	return append(values, name)
}
