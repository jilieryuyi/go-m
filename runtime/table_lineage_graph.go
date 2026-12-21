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
	// pathHint carries the nested selector the consumer already resolved, so a
	// multi-input producer that lists every field of a nested payload is
	// narrowed to the one the consumer actually selected.
	var visit func(node TablePlanNode, column string, pathHint []string, depth int) (string, error)
	visit = func(node TablePlanNode, column string, pathHint []string, depth int) (string, error) {
		if depth > options.MaxDepth { return "", fmt.Errorf("lineage trace exceeded maximum depth %d", options.MaxDepth) }
		// A materialization snapshot re-presents the plan it wrapped: one child
		// with the identical output schema and the wrapped lineage copied
		// verbatim. Hop through it so the copied source indexes are resolved
		// against the node that actually produced them.
		if target, transparent := lineageTransparentChild(node); transparent { return visit(target, column, pathHint, depth+1) }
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
		// A rejected dependency is recorded on the node rather than returned:
		// identity operators copy upstream mappings verbatim, so one column may
		// name a source its input no longer exposes while every other column of
		// the same node still resolves. Failing the whole trace would discard
		// the provenance that survives.
		markUnresolved := func() {
			for i := range graph.Nodes {
				if graph.Nodes[i].ID == id { graph.Nodes[i].Unresolved = true; break }
			}
		}
		addEdge := func(inputIndex int, sourceColumn string, sourcePath []string) error {
			if inputIndex < 0 || inputIndex >= len(node.Children) { markUnresolved(); return nil }
			child := node.Children[inputIndex]
			if !containsPlanColumn(child.OutputColumns, sourceColumn) { markUnresolved(); return nil }
			// Resolve the input vertex identity before recursing so edges are
			// recorded top-down: a consumer is listed before its producers.
			to := lineageResolvedPlanNode(child).ID + "::" + sourceColumn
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
			if _, err := visit(child, sourceColumn, sourcePath, depth+1); err != nil { return err }
			return nil
		}
		if mapping != nil && len(mapping.Sources) == 0 && !lineageMappingResolvesInChildren(node, *mapping) {
			// Legacy single-source identity mappings can name a source that the
			// immediate input no longer exposes. Multi-source mappings must not
			// collapse to one alias when only one declared branch is stale:
			// process each declared edge below and mark only missing branches
			// unresolved, preserving every dependency that still resolves.
			if inputIndex, sourceColumn, ok := lineageAliasInput(node, *mapping); ok {
				if err := addEdge(inputIndex, sourceColumn, lineageMappingSourcePath(*mapping)); err != nil { return "", err }
				return id, nil
			}
		}
		if mapping != nil && len(mapping.Sources) > 0 {
			sources := mapping.Sources
			// A consumer that selected one field inside a nested payload narrows
			// the producer's field list to that selector; otherwise every field of
			// the payload would be reported as a dependency of the one output.
			if len(pathHint) > 0 {
				narrowed := make([]ColumnLineageSource, 0, len(sources))
				for _, source := range sources {
					if sameLineagePathSegments(source.Path, pathHint) { narrowed = append(narrowed, source) }
				}
				if len(narrowed) > 0 { sources = narrowed }
			}
			for _, source := range sources {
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
			if err := addEdge(mapping.SourceInputIndex, mapping.SourceName, mapping.SourcePath); err != nil { return "", err }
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
	if _, err := visit(plan, outputName, nil, 1); err != nil { return ColumnLineageGraph{}, err }
	return graph, nil
}

func sameLineagePathSegments(left, right []string) bool {
	if len(left) != len(right) { return false }
	for i := range left { if left[i] != right[i] { return false } }
	return true
}

func sameLineageOutputColumns(left, right []string) bool {
	if len(left) != len(right) { return false }
	for i := range left { if left[i] != right[i] { return false } }
	return true
}

// lineageTransparentChild reports the single child of a snapshot wrapper: a
// marker node that re-presents the schema of the plan it captured, so a column
// traced through it keeps the same provenance on either side. The child must
// expose the identical schema and must re-index its inputs, because only then
// are the wrapped lineage indexes meaningless at the wrapper: a join copies
// source index 0/1 relative to its own two inputs, while the wrapper has one.
// A single-input child re-indexes nothing and stays a distinct plan node.
func lineageTransparentChild(node TablePlanNode) (TablePlanNode, bool) {
	if len(node.Children) != 1 { return TablePlanNode{}, false }
	child := node.Children[0]
	if len(child.Children) <= 1 { return TablePlanNode{}, false }
	if !sameLineageOutputColumns(node.OutputColumns, child.OutputColumns) { return TablePlanNode{}, false }
	return child, true
}

// lineageResolvedPlanNode walks transparent wrappers down to the node that
// finally produces the columns.
func lineageResolvedPlanNode(node TablePlanNode) TablePlanNode {
	for hops := 0; hops < 1024; hops++ {
		child, transparent := lineageTransparentChild(node)
		if !transparent { return node }
		node = child
	}
	return node
}

// lineageMappingResolvesInChildren reports whether a copied mapping still
// points at a column the immediate children expose. Identity operators reuse
// upstream mappings verbatim, so a mapping may name an input that only existed
// below the operator that copied it.
func lineageMappingResolvesInChildren(node TablePlanNode, mapping ColumnLineage) bool {
	if len(node.Children) == 0 { return true }
	inRange := func(index int) bool { return index >= 0 && index < len(node.Children) }
	if len(mapping.Sources) > 0 {
		for _, source := range mapping.Sources {
			if !inRange(source.InputIndex) { return false }
			if !containsPlanColumn(node.Children[source.InputIndex].OutputColumns, source.ColumnName) { return false }
		}
		return true
	}
	if !inRange(mapping.SourceInputIndex) { return false }
	columns := node.Children[mapping.SourceInputIndex].OutputColumns
	if len(mapping.SourceColumns) > 0 {
		for _, sourceColumn := range mapping.SourceColumns {
			if !containsPlanColumn(columns, sourceColumn) { return false }
		}
		return true
	}
	return containsPlanColumn(columns, mapping.SourceName)
}

// lineageMappingSourcePath returns the selector a copied mapping still names,
// even when the operator it was copied onto no longer exposes that column.
func lineageMappingSourcePath(mapping ColumnLineage) []string {
	return append([]string(nil), mapping.SourcePath...)
}

// lineageAliasInput finds the child column that carries the provenance a copied
// mapping names. It prefers an exact provenance match so a nested selector
// survives the hop, then falls back to the declared source column name.
func lineageAliasInput(node TablePlanNode, mapping ColumnLineage) (int, string, bool) {
	if mapping.SourceName != "" {
		for index := range node.Children {
			child := node.Children[index]
			for candidate := range child.ColumnLineage {
				entry := child.ColumnLineage[candidate]
				if entry.SourceName != mapping.SourceName { continue }
				if !sameLineagePathSegments(entry.SourcePath, mapping.SourcePath) { continue }
				if !containsPlanColumn(child.OutputColumns, entry.OutputName) { continue }
				return index, entry.OutputName, true
			}
		}
	}
	names := make([]string, 0, len(mapping.Sources)+len(mapping.SourceColumns))
	for _, source := range mapping.Sources { names = append(names, source.ColumnName) }
	names = append(names, mapping.SourceColumns...)
	for index := range node.Children {
		child := node.Children[index]
		for _, name := range names {
			if name == "" { continue }
			if containsPlanColumn(child.OutputColumns, name) { return index, name, true }
		}
	}
	return 0, "", false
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
