package runtime

import (
	"fmt"
	"strings"
)

// ColumnLineageGraph is a detached, deterministic dependency graph for one
// output column. Nodes represent a column at a specific plan node; edges point
// from an output column to the input column(s) it depends on.
type ColumnLineageGraph struct {
	OutputName string                 `json:"outputName"`
	Nodes      []ColumnLineageGraphNode `json:"nodes"`
	Edges      []ColumnLineageGraphEdge `json:"edges"`
}

// ColumnLineageGraphNode identifies one column at one plan node.
type ColumnLineageGraphNode struct {
	ID         string   `json:"id"`
	PlanNodeID string   `json:"planNodeId"`
	Operation  string   `json:"operation"`
	Column     string   `json:"column"`
	SourcePath []string `json:"sourcePath,omitempty"`
	Terminal   bool     `json:"terminal"`
	Unresolved bool     `json:"unresolved,omitempty"`
}

// ColumnLineageGraphEdge records a dependency from an output node to an input
// node. SourceInputIndex is the child index in the plan node.
type ColumnLineageGraphEdge struct {
	From string `json:"from"`
	To string `json:"to"`
	SourceInputIndex int `json:"sourceInputIndex"`
	SourcePath []string `json:"sourcePath,omitempty"`
	References []ColumnDependencyReference `json:"references,omitempty"`
}

// TraceColumnLineageGraph expands explicit lineage metadata recursively. It
// follows every declared aggregate input, and uses explicit child indexes for
// multi-input operators. Where legacy metadata lacks an input index, it only
// follows a unique child containing the source column.
func (t *Table) TraceColumnLineageGraph(outputName string) (ColumnLineageGraph, error) {
	return t.TraceColumnLineageGraphWithOptions(outputName, DefaultLineageTraceOptions())
}

// LineageTraceOptions bounds graph expansion for callers processing untrusted or
// unusually deep plans. Zero limits are not accepted; use the default helper.
type LineageTraceOptions struct {
	MaxDepth int
	MaxNodes int
}

// DefaultLineageTraceOptions returns conservative limits for recursive tracing.
func DefaultLineageTraceOptions() LineageTraceOptions {
	return LineageTraceOptions{MaxDepth: 1024, MaxNodes: 100000}
}

// TraceColumnLineageGraphWithOptions expands lineage with explicit resource
// limits. Depth counts plan-node/column nodes from the output root (root=1).
func (t *Table) TraceColumnLineageGraphWithOptions(outputName string, options LineageTraceOptions) (ColumnLineageGraph, error) {
	if options.MaxDepth <= 0 || options.MaxNodes <= 0 {
		return ColumnLineageGraph{}, fmt.Errorf("lineage trace limits must be positive")
	}
	if t == nil { return ColumnLineageGraph{}, fmt.Errorf("cannot trace lineage on a nil table") }
	if outputName == "" { return ColumnLineageGraph{}, fmt.Errorf("column name must not be empty") }
	plan := t.Plan()
	if !containsPlanColumn(plan.OutputColumns, outputName) {
		return ColumnLineageGraph{}, fmt.Errorf("unknown output column %q", outputName)
	}
	graph := ColumnLineageGraph{OutputName: outputName}
	seen := make(map[string]bool)
	edges := make(map[string]bool)
	// A graph node can have multiple outgoing dependencies. Its legacy
	// SourcePath field is meaningful only when every outgoing edge carries
	// the same selector; edge-level paths remain authoritative otherwise.
	nodePaths := make(map[string][]string)
	nodePathSeen := make(map[string]bool)
	nodePathConflict := make(map[string]bool)
	var visit func(node TablePlanNode, column string, depth int) (string, error)
	visit = func(node TablePlanNode, column string, depth int) (string, error) {
		if depth > options.MaxDepth { return "", fmt.Errorf("lineage trace exceeded maximum depth %d", options.MaxDepth) }
		if !containsPlanColumn(node.OutputColumns, column) {
			return "", fmt.Errorf("column %q is absent from plan node %s (%s)", column, node.ID, node.Operation)
		}
		id := node.ID + "::" + column
		if seen[id] { return id, nil }
		if len(graph.Nodes) >= options.MaxNodes { return "", fmt.Errorf("lineage trace exceeded maximum node count %d", options.MaxNodes) }
		seen[id] = true
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID:id, PlanNodeID:node.ID, Operation:node.Operation, Column:column,
		})
		var mapping *ColumnLineage
		for i := range node.ColumnLineage {
			if node.ColumnLineage[i].OutputName != column { continue }
			if mapping != nil { return "", fmt.Errorf("ambiguous lineage for column %q at plan node %s", column, node.ID) }
			mapping = &node.ColumnLineage[i]
		}
		if len(node.Children) == 0 {
			graph.Nodes[len(graph.Nodes)-1].Terminal = true
			return id, nil
		}
		addEdge := func(inputIndex int, sourceColumn string, sourcePath []string) error {
			if inputIndex < 0 || inputIndex >= len(node.Children) {
				return fmt.Errorf("invalid source input %d for column %q at plan node %s", inputIndex, column, node.ID)
			}
			child := node.Children[inputIndex]
			if !containsPlanColumn(child.OutputColumns, sourceColumn) {
				return fmt.Errorf("source column %q is absent from input %d at plan node %s", sourceColumn, inputIndex, node.ID)
			}
			to, err := visit(child, sourceColumn, depth+1)
			if err != nil { return err }
			if !nodePathSeen[id] {
				nodePaths[id] = append([]string(nil), sourcePath...)
				nodePathSeen[id] = true
			} else if !sameLineagePathSegments(nodePaths[id], sourcePath) {
				nodePathConflict[id] = true
			}
			if !nodePathConflict[id] {
				for i := range graph.Nodes {
					if graph.Nodes[i].ID == id {
						graph.Nodes[i].SourcePath = append([]string(nil), nodePaths[id]...)
						break
					}
				}
			} else {
				for i := range graph.Nodes {
					if graph.Nodes[i].ID == id {
						graph.Nodes[i].SourcePath = nil
						break
					}
				}
			}
			edgeKey := fmt.Sprintf("%s->%s#%d:%q", id, to, inputIndex, sourcePath)
			references := make([]ColumnDependencyReference, 0)
			if mapping != nil {
				for _, reference := range mapping.References {
					if reference.Column == sourceColumn {
						references = append(references, reference)
					}
				}
			}
			if !edges[edgeKey] {
				edges[edgeKey] = true
				graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From:id, To:to, SourceInputIndex:inputIndex, SourcePath:append([]string(nil), sourcePath...), References:references})
			}
			return nil
		}
		if mapping != nil && len(mapping.Sources) > 0 {
			for _, source := range mapping.Sources {
				if err := addEdge(source.InputIndex, source.ColumnName, source.Path); err != nil { return "", err }
			}
			return id, nil
		}
		if mapping != nil && len(mapping.SourceColumns) > 0 {
			inputIndex := mapping.SourceInputIndex
			for _, sourceColumn := range mapping.SourceColumns {
				if err := addEdge(inputIndex, sourceColumn, nil); err != nil { return "", err }
			}
			return id, nil
		}
		if mapping != nil {
			inputIndex := mapping.SourceInputIndex
			if inputIndex < 0 || inputIndex >= len(node.Children) {
				return "", fmt.Errorf("invalid source input %d for column %q at plan node %s", inputIndex, column, node.ID)
			}
			if err := addEdge(inputIndex, mapping.SourceName, mapping.SourcePath); err != nil { return "", err }
			return id, nil
		}
		childIndex := -1
		for i := range node.Children {
			if containsPlanColumn(node.Children[i].OutputColumns, column) {
				if childIndex >= 0 { return "", fmt.Errorf("ambiguous source column %q below plan node %s", column, node.ID) }
				childIndex = i
			}
		}
		if childIndex < 0 {
			// The output exists at this operator but has no recorded source
			// mapping. Keep it distinct from a physical/source leaf.
			graph.Nodes[len(graph.Nodes)-1].Unresolved = true
			return id, nil
		}
		if err := addEdge(childIndex, column, nil); err != nil { return "", err }
		return id, nil
	}
	if _, err := visit(plan, outputName, 1); err != nil { return ColumnLineageGraph{}, err }
	return graph, nil
}

func sameLineagePathSegments(left, right []string) bool {
	if len(left) != len(right) { return false }
	for i := range left { if left[i] != right[i] { return false } }
	return true
}

// TraceTableLineage returns one dependency graph for every output column in
// schema order. The returned graphs and their slices are detached values.
func (t *Table) TraceTableLineage() ([]ColumnLineageGraph, error) {
	if t == nil { return nil, fmt.Errorf("cannot trace lineage on a nil table") }
	graphs := make([]ColumnLineageGraph, 0, len(t.columns))
	for _, column := range t.columns {
		graph, err := t.TraceColumnLineageGraph(column.Name)
		if err != nil { return nil, fmt.Errorf("trace column %q: %w", column.Name, err) }
		graphs = append(graphs, graph)
	}
	return graphs, nil
}

// String returns a compact deterministic representation useful in diagnostics.
func (g ColumnLineageGraph) String() string {
	parts := make([]string, len(g.Edges))
	for i, edge := range g.Edges { parts[i] = edge.From + "->" + edge.To }
	return fmt.Sprintf("%s: %s", g.OutputName, strings.Join(parts, ", "))
}
