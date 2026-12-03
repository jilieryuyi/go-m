package runtime

import (
	"fmt"
	"strings"
)

type TableLineageRoot struct {
	OutputName string `json:"outputName"`
	NodeID string `json:"nodeId"`
}

type TableLineageGraph struct {
	Roots []TableLineageRoot `json:"roots"`
	Nodes []ColumnLineageGraphNode `json:"nodes"`
	Edges []ColumnLineageGraphEdge `json:"edges"`
}

type TableColumnDependency struct {
	OutputName string `json:"outputName"`
	SourceColumns []string `json:"sourceColumns,omitempty"`
	Unresolved bool `json:"unresolved,omitempty"`
}

// TableColumnImpact describes one output's concrete paths to requested source fields.
type TableColumnImpact struct {
	OutputName string `json:"outputName"`
	SourceName string `json:"sourceName"`
	Path []ColumnLineageGraphNode `json:"path"`
}

// TraceTableLineageGraph uses one shared traversal state for every output root.
// Common plan-node/column vertices are expanded once and shared by all roots.
func (t *Table) TraceTableLineageGraph() (TableLineageGraph, error) {
	return t.TraceTableLineageGraphWithOptions(DefaultLineageTraceOptions())
}

// TraceTableLineageGraphWithOptions builds a shared graph with explicit resource limits.
func (t *Table) TraceTableLineageGraphWithOptions(options LineageTraceOptions) (TableLineageGraph, error) {
	if t == nil { return TableLineageGraph{}, fmt.Errorf("cannot trace lineage on a nil table") }
	if options.MaxDepth <= 0 || options.MaxNodes <= 0 { return TableLineageGraph{}, fmt.Errorf("lineage trace limits must be positive") }
	plan := t.Plan()
	result := TableLineageGraph{}
	nodeIndexes := make(map[string]int)
	edgeIndexes := make(map[string]bool)
	var visit func(TablePlanNode, string, int) (string, error)
	visit = func(node TablePlanNode, column string, depth int) (string, error) {
		if depth > options.MaxDepth { return "", fmt.Errorf("lineage trace exceeded maximum depth %d", options.MaxDepth) }
		if !containsPlanColumn(node.OutputColumns, column) { return "", fmt.Errorf("column %q is absent from plan node %s (%s)", column, node.ID, node.Operation) }
		id := node.ID + "::" + column
		if _, exists := nodeIndexes[id]; exists { return id, nil }
		if len(result.Nodes) >= options.MaxNodes { return "", fmt.Errorf("lineage trace exceeded maximum node count %d", options.MaxNodes) }
		nodeIndexes[id] = len(result.Nodes)
		result.Nodes = append(result.Nodes, ColumnLineageGraphNode{ID:id, PlanNodeID:node.ID, Operation:node.Operation, Column:column})
		nodeIndex := nodeIndexes[id]

		var mapping *ColumnLineage
		for i := range node.ColumnLineage {
			if node.ColumnLineage[i].OutputName != column { continue }
			if mapping != nil { return "", fmt.Errorf("ambiguous lineage for column %q at plan node %s", column, node.ID) }
			mapping = &node.ColumnLineage[i]
		}
		if len(node.Children) == 0 {
			result.Nodes[nodeIndex].Terminal = true
			return id, nil
		}
		addEdge := func(inputIndex int, sourceColumn string, sourcePath []string) error {
			if inputIndex < 0 || inputIndex >= len(node.Children) { return fmt.Errorf("invalid source input %d for column %q at plan node %s", inputIndex, column, node.ID) }
			child := node.Children[inputIndex]
			if !containsPlanColumn(child.OutputColumns, sourceColumn) { return fmt.Errorf("source column %q is absent from input %d at plan node %s", sourceColumn, inputIndex, node.ID) }
			to, err := visit(child, sourceColumn, depth+1)
			if err != nil { return err }
			if len(sourcePath) > 0 && len(result.Nodes[nodeIndex].SourcePath) == 0 { result.Nodes[nodeIndex].SourcePath = append([]string(nil), sourcePath...) }
			key := id + "\x00" + to
			if !edgeIndexes[key] {
				edgeIndexes[key] = true
				result.Edges = append(result.Edges, ColumnLineageGraphEdge{From:id, To:to, SourceInputIndex:inputIndex})
			}
			return nil
		}
		if mapping != nil && len(mapping.SourceColumns) > 0 {
			for _, sourceColumn := range mapping.SourceColumns {
				if err := addEdge(mapping.SourceInputIndex, sourceColumn, nil); err != nil { return "", err }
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
			result.Nodes[nodeIndex].Unresolved = true
			return id, nil
		}
		if err := addEdge(childIndex, column, nil); err != nil { return "", err }
		return id, nil
	}
	for _, column := range t.columns {
		rootID, err := visit(plan, column.Name, 1)
		if err != nil { return TableLineageGraph{}, fmt.Errorf("trace column %q: %w", column.Name, err) }
		result.Roots = append(result.Roots, TableLineageRoot{OutputName:column.Name, NodeID:rootID})
	}
	return result, nil
}

func (g TableLineageGraph) Validate() error {
	nodes := make(map[string]bool, len(g.Nodes))
	for _, node := range g.Nodes { nodes[node.ID] = true }
	roots := make(map[string]bool, len(g.Roots))
	for _, root := range g.Roots {
		if root.OutputName == "" || root.NodeID == "" { return fmt.Errorf("table lineage graph contains an empty root") }
		if roots[root.OutputName] { return fmt.Errorf("table lineage graph contains duplicate output %q", root.OutputName) }
		if !nodes[root.NodeID] { return fmt.Errorf("table lineage root %q references unknown node %q", root.OutputName, root.NodeID) }
		roots[root.OutputName] = true
	}
	return (ColumnLineageGraph{Nodes:g.Nodes, Edges:g.Edges}).Validate()
}

// DependencyMatrix returns output-to-terminal-source dependencies in schema order.
func (g TableLineageGraph) DependencyMatrix() []TableColumnDependency {
	byID := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	adj := make(map[string][]string, len(g.Nodes))
	for _, node := range g.Nodes { byID[node.ID] = node }
	for _, edge := range g.Edges { adj[edge.From] = append(adj[edge.From], edge.To) }
	result := make([]TableColumnDependency, 0, len(g.Roots))
	for _, root := range g.Roots {
		row := TableColumnDependency{OutputName:root.OutputName}
		seenSources, visited := map[string]bool{}, map[string]bool{}
		queue := []string{root.NodeID}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if visited[id] {
				continue
			}
			visited[id] = true
			node, ok := byID[id]
			if !ok {
				continue
			}
			if node.Unresolved {
				row.Unresolved = true
			}
			// Preserve deterministic graph discovery order. The graph is built
			// from plan/schema order, so sorting here would discard that order.
			if node.Terminal && !seenSources[node.Column] {
				seenSources[node.Column] = true
				row.SourceColumns = append(row.SourceColumns, node.Column)
			}
			queue = append(queue, adj[id]...)
		}
		result = append(result, row)
	}
	return result
}

// TraceColumnImpactReport returns one deterministic output/source/path row for
// every requested source field that is reachable from an output root.
func (t *Table) TraceColumnImpactReport(sourceNames []string) ([]TableColumnImpact, error) {
	if len(sourceNames) == 0 { return nil, fmt.Errorf("at least one source column name is required") }
	wanted := make(map[string]bool, len(sourceNames))
	for _, name := range sourceNames { if name == "" { return nil, fmt.Errorf("source column name must not be empty") }; wanted[name] = true }
	graph, err := t.TraceTableLineageGraph()
	if err != nil { return nil, err }
	byID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	adj := make(map[string][]string, len(graph.Nodes))
	for _, node := range graph.Nodes { byID[node.ID] = node }
	for _, edge := range graph.Edges { adj[edge.From] = append(adj[edge.From], edge.To) }
	var result []TableColumnImpact
	for _, root := range graph.Roots {
		type state struct { id string; path []string }
		queue := []state{{id:root.NodeID, path:[]string{root.NodeID}}}
		visited := make(map[string]bool)
		for len(queue) > 0 {
			current := queue[0]; queue = queue[1:]
			if visited[current.id] { continue }; visited[current.id] = true
			node, ok := byID[current.id]; if !ok { continue }
			if node.Terminal && wanted[node.Column] {
				path := make([]ColumnLineageGraphNode, 0, len(current.path))
				for _, id := range current.path { path = append(path, byID[id]) }
				result = append(result, TableColumnImpact{OutputName:root.OutputName, SourceName:node.Column, Path:path})
			}
			for _, next := range adj[current.id] {
				nextPath := append(append([]string(nil), current.path...), next)
				queue = append(queue, state{id:next, path:nextPath})
			}
		}
	}
	return result, nil
}

// ExplainWithLineage appends a field dependency summary to the regular plan explanation.
func (t *Table) ExplainWithLineage() (string, error) {
	if t == nil { return "", fmt.Errorf("cannot explain lineage for a nil table") }
	graph, err := t.TraceTableLineageGraph(); if err != nil { return "", err }
	var b strings.Builder
	b.WriteString(t.Explain()); b.WriteString("\nField lineage:")
	for _, row := range graph.DependencyMatrix() {
		b.WriteString("\n  "); b.WriteString(row.OutputName); b.WriteString(" <- ")
		if len(row.SourceColumns) == 0 { b.WriteString("(no resolved source)") } else { b.WriteString(strings.Join(row.SourceColumns, ", ")) }
		if row.Unresolved { b.WriteString(" [unresolved dependencies]") }
	}
	return b.String(), nil
}
