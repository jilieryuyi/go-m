package runtime

import (
	"encoding/json"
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

// TableColumnDependencySource identifies a terminal source field without
// collapsing same-named columns from different input tables.
type TableColumnDependencySource struct {
	NodeID string `json:"nodeId"`
	PlanNodeID string `json:"planNodeId"`
	Operation string `json:"operation"`
	ColumnName string `json:"columnName"`
	Path []string `json:"path,omitempty"`
}

type TableColumnDependency struct {
	OutputName string `json:"outputName"`
	// SourceColumns is the legacy name-only view. It intentionally remains
	// deduplicated by column name; use SourceReferences for unambiguous identity.
	SourceColumns []string `json:"sourceColumns,omitempty"`
	SourceReferences []TableColumnDependencySource `json:"sourceReferences,omitempty"`
	Unresolved bool `json:"unresolved,omitempty"`
}

// TableColumnImpact describes one output's concrete paths to requested source fields.
type TableColumnImpact struct {
	OutputName string `json:"outputName"`
	SourceName string `json:"sourceName"`
	SourcePlanNodeID string `json:"sourcePlanNodeId,omitempty"`
	SourceOperation string `json:"sourceOperation,omitempty"`
	Path []ColumnLineageGraphNode `json:"path"`
	InputPath []int `json:"inputPath,omitempty"`
	SourcePath []string `json:"sourcePath,omitempty"`
	EdgePath []ColumnLineageGraphEdge `json:"edgePath,omitempty"`
}

// TableColumnImpactQuery selects one exact terminal source and optionally
// constrains the operator input indexes and nested field path along its route.
type TableColumnImpactQuery struct {
	PlanNodeID string
	SourceName string
	InputPath []int
	SourcePath []string
	MaxPaths int
}

// LineageGraphIndex builds a validated reusable index for this table's current
// lineage snapshot. The returned index is detached from subsequent table changes.
func (t *Table) LineageGraphIndex() (*TableLineageGraphIndex, error) {
 if t == nil { return nil, fmt.Errorf("cannot index lineage on a nil table") }
 graph,err:=t.TraceTableLineageGraph()
 if err!=nil { return nil,err }
 return NewTableLineageGraphIndex(graph)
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
			key := fmt.Sprintf("%s\x00%s\x00%d\x00%q", id, to, inputIndex, sourcePath)
			references := make([]ColumnDependencyReference, 0)
			if mapping != nil {
				for _, reference := range mapping.References {
					if reference.Column == sourceColumn { references = append(references, reference) }
				}
			}
			if !edgeIndexes[key] {
				edgeIndexes[key] = true
				result.Edges = append(result.Edges, ColumnLineageGraphEdge{
					From:id, To:to, SourceInputIndex:inputIndex,
					SourcePath:append([]string(nil), sourcePath...), References:references,
				})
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

// MarshalJSON validates the table graph before serialization.
func (g TableLineageGraph) MarshalJSON() ([]byte, error) {
	type plain TableLineageGraph
	if err := g.Validate(); err != nil { return nil, err }
	return json.Marshal(plain(g))
}

// UnmarshalJSON validates graph identities and reachability before exposing data.
func (g *TableLineageGraph) UnmarshalJSON(data []byte) error {
	if g == nil { return fmt.Errorf("cannot unmarshal table lineage graph into nil receiver") }
	type plain TableLineageGraph
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil { return err }
	result := TableLineageGraph(decoded)
	if err := result.Validate(); err != nil { return err }
	*g = result
	return nil
}

func (g TableLineageGraph) Validate() error {
	nodes := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if node.ID == "" {
			return fmt.Errorf("table lineage graph contains a node with an empty ID")
		}
		if _, exists := nodes[node.ID]; exists {
			return fmt.Errorf("table lineage graph contains duplicate node %q", node.ID)
		}
		nodes[node.ID] = node
	}
	roots := make(map[string]bool, len(g.Roots))
	reachable := make(map[string]bool, len(g.Nodes))
	adjacency := make(map[string][]string, len(g.Edges))
	for _, root := range g.Roots {
		if root.OutputName == "" || root.NodeID == "" {
			return fmt.Errorf("table lineage graph contains an empty root")
		}
		if roots[root.OutputName] {
			return fmt.Errorf("table lineage graph contains duplicate output %q", root.OutputName)
		}
		node, exists := nodes[root.NodeID]
		if !exists {
			return fmt.Errorf("table lineage root %q references unknown node %q", root.OutputName, root.NodeID)
		}
		if node.Column != root.OutputName {
			return fmt.Errorf("table lineage root %q points to column %q at node %q", root.OutputName, node.Column, root.NodeID)
		}
		roots[root.OutputName] = true
	}
	for _, edge := range g.Edges {
		if edge.SourceInputIndex < 0 {
			return fmt.Errorf("table lineage edge %q -> %q has negative source input index %d", edge.From, edge.To, edge.SourceInputIndex)
		}
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
	}
	if err := (ColumnLineageGraph{Nodes:g.Nodes, Edges:g.Edges}).Validate(); err != nil {
		return err
	}
	queue := make([]string, 0, len(g.Roots))
	for _, root := range g.Roots {
		if !reachable[root.NodeID] {
			reachable[root.NodeID] = true
			queue = append(queue, root.NodeID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range adjacency[id] {
			if !reachable[next] {
				reachable[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, node := range g.Nodes {
		if !reachable[node.ID] {
			return fmt.Errorf("table lineage graph contains unreachable node %q", node.ID)
		}
	}
	return nil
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
		seenSources, seenReferences, visited := map[string]bool{}, map[string]bool{}, map[string]bool{}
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
			if node.Terminal {
				if !seenSources[node.Column] {
					seenSources[node.Column] = true
					row.SourceColumns = append(row.SourceColumns, node.Column)
				}
				identity := node.PlanNodeID + "::" + node.Column
				if !seenReferences[identity] {
					row.SourceReferences = append(row.SourceReferences, TableColumnDependencySource{
						NodeID: node.ID, PlanNodeID: node.PlanNodeID,
						Operation: node.Operation, ColumnName: node.Column,
						Path: append([]string(nil), node.SourcePath...),
					})
				}
			}
			queue = append(queue, adj[id]...)
		}
		result = append(result, row)
	}
	return result
}

// TraceColumnImpactReport returns one deterministic output/source/path row for
// every requested source field name reachable from an output root. When the
// same name exists in multiple input tables, use TraceColumnImpactReportBySource
// to select a specific source plan node.
func (t *Table) TraceColumnImpactReport(sourceNames []string) ([]TableColumnImpact, error) {
	if len(sourceNames) == 0 { return nil, fmt.Errorf("at least one source column name is required") }
	wanted := make(map[string]bool, len(sourceNames))
	for _, name := range sourceNames { if name == "" { return nil, fmt.Errorf("source column name must not be empty") }; wanted[name] = true }
	return t.traceColumnImpactReport(func(node ColumnLineageGraphNode) bool { return wanted[node.Column] }, func(node ColumnLineageGraphNode) string { return node.Column })
}

// TraceColumnImpactReportBySource reports outputs depending on one exact
// source field identity. PlanNodeID is the ID of the terminal source plan node,
// not the input index of an intermediate operator.
func (t *Table) TraceColumnImpactReportBySource(planNodeID, sourceName string) ([]TableColumnImpact, error) {
	if planNodeID == "" { return nil, fmt.Errorf("source plan node ID must not be empty") }
	if sourceName == "" { return nil, fmt.Errorf("source column name must not be empty") }
	return t.traceColumnImpactReport(
		func(node ColumnLineageGraphNode) bool { return node.PlanNodeID == planNodeID && node.Column == sourceName },
		func(node ColumnLineageGraphNode) string { return node.PlanNodeID + "::" + node.Column },
	)
}

func (t *Table) traceColumnImpactReport(matches func(ColumnLineageGraphNode) bool, identity func(ColumnLineageGraphNode) string) ([]TableColumnImpact, error) {
	if t == nil { return nil, fmt.Errorf("cannot trace impact on a nil table") }
	graph, err := t.TraceTableLineageGraph()
	if err != nil { return nil, err }
	byID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	adj := make(map[string][]string, len(graph.Nodes))
	for _, node := range graph.Nodes { byID[node.ID] = node }
	for _, edge := range graph.Edges { adj[edge.From] = append(adj[edge.From], edge.To) }
	var result []TableColumnImpact
	for _, root := range graph.Roots {
		type state struct { id string; path []string }
		queue := []state{{id: root.NodeID, path: []string{root.NodeID}}}
		visited := make(map[string]bool)
		matchedSources := make(map[string]bool)
		for len(queue) > 0 {
			current := queue[0]; queue = queue[1:]
			if visited[current.id] { continue }
			visited[current.id] = true
			node, ok := byID[current.id]; if !ok { continue }
			key := identity(node)
			if node.Terminal && matches(node) && !matchedSources[key] {
				matchedSources[key] = true
				path := make([]ColumnLineageGraphNode, 0, len(current.path))
				for _, id := range current.path { path = append(path, byID[id]) }
				result = append(result, TableColumnImpact{OutputName:root.OutputName, SourceName:node.Column, SourcePlanNodeID:node.PlanNodeID, SourceOperation:node.Operation, Path:path})
			}
			for _, next := range adj[current.id] {
				if !visited[next] { nextPath := append(append([]string(nil), current.path...), next); queue = append(queue, state{id:next, path:nextPath}) }
			}
		}
	}
	return result, nil
}

// TraceColumnImpactPaths returns every distinct simple route from each output
// root to the requested exact source. Unlike the compatibility report API, it
// does not collapse two routes that reach the same terminal source node.
// MaxPaths defaults to 10000 to bound path explosion in highly shared graphs.
func (t *Table) TraceColumnImpactPaths(query TableColumnImpactQuery) ([]TableColumnImpact, error) {
	if t == nil { return nil, fmt.Errorf("cannot trace impact on a nil table") }
	if query.PlanNodeID == "" { return nil, fmt.Errorf("source plan node ID must not be empty") }
	if query.SourceName == "" { return nil, fmt.Errorf("source column name must not be empty") }
	for _, inputIndex := range query.InputPath {
		if inputIndex < 0 { return nil, fmt.Errorf("input path contains negative input index %d", inputIndex) }
	}
	limit := query.MaxPaths
	if limit <= 0 { limit = 10000 }
	graph, err := t.TraceTableLineageGraph()
	if err != nil { return nil, err }
	byID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	adj := make(map[string][]ColumnLineageGraphEdge, len(graph.Nodes))
	for _, node := range graph.Nodes { byID[node.ID] = node }
	for _, edge := range graph.Edges { adj[edge.From] = append(adj[edge.From], edge) }
	var result []TableColumnImpact
	for _, root := range graph.Roots {
		nodePath := []ColumnLineageGraphNode{}
		edgePath := []ColumnLineageGraphEdge{}
		inputPath := []int{}
		sourcePath := []string{}
		inPath := make(map[string]bool)
		var walk func(string) error
		walk = func(id string) error {
			node, ok := byID[id]
			if !ok { return fmt.Errorf("lineage edge references missing node %q", id) }
			if inPath[id] { return nil }
			inPath[id] = true
			nodePath = append(nodePath, node)
			if node.Terminal && node.PlanNodeID == query.PlanNodeID && node.Column == query.SourceName {
				pathMatches := len(query.InputPath) == 0 || equalIntPath(inputPath, query.InputPath)
				if len(query.SourcePath) == 0 || equalStringPath(sourcePath, query.SourcePath) {
					if pathMatches {
						if len(result) >= limit { return fmt.Errorf("lineage impact path limit %d exceeded", limit) }
						result = append(result, TableColumnImpact{
							OutputName:root.OutputName, SourceName:node.Column,
							SourcePlanNodeID:node.PlanNodeID, SourceOperation:node.Operation,
							Path:append([]ColumnLineageGraphNode(nil), nodePath...),
							InputPath:append([]int(nil), inputPath...), SourcePath:append([]string(nil), sourcePath...),
							EdgePath:append([]ColumnLineageGraphEdge(nil), edgePath...),
						})
					}
				}
			}
			for _, edge := range adj[id] {
				if inPath[edge.To] { continue }
				edgePath = append(edgePath, edge)
				inputPath = append(inputPath, edge.SourceInputIndex)
				previousSourcePath := len(sourcePath)
				sourcePath = append(sourcePath, edge.SourcePath...)
				if err := walk(edge.To); err != nil { return err }
				sourcePath = sourcePath[:previousSourcePath]
				edgePath = edgePath[:len(edgePath)-1]
				inputPath = inputPath[:len(inputPath)-1]
			}
			nodePath = nodePath[:len(nodePath)-1]
			delete(inPath, id)
			return nil
		}
		if err := walk(root.NodeID); err != nil { return nil, err }
	}
	return result, nil
}

func equalIntPath(a, b []int) bool {
	if len(a) != len(b) { return false }
	for i := range a { if a[i] != b[i] { return false } }
	return true
}

func equalStringPath(a, b []string) bool {
	if len(a) != len(b) { return false }
	for i := range a { if a[i] != b[i] { return false } }
	return true
}

// OutputsDependingOnSource returns output column names that depend on the
// exact terminal source plan node and column. Output order follows graph roots.
func (g TableLineageGraph) OutputsDependingOnSource(planNodeID, sourceName string) ([]string, error) {
	if planNodeID == "" { return nil, fmt.Errorf("source plan node ID must not be empty") }
	if sourceName == "" { return nil, fmt.Errorf("source column name must not be empty") }
	byID := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	adj := make(map[string][]string, len(g.Nodes))
	for _, node := range g.Nodes { byID[node.ID] = node }
	for _, edge := range g.Edges { adj[edge.From] = append(adj[edge.From], edge.To) }
	var outputs []string
	for _, root := range g.Roots {
		queue := []string{root.NodeID}
		visited := make(map[string]bool)
		found := false
		for len(queue) > 0 && !found {
			id := queue[0]; queue = queue[1:]
			if visited[id] { continue }; visited[id] = true
			node, ok := byID[id]; if !ok { continue }
			if node.Terminal && node.PlanNodeID == planNodeID && node.Column == sourceName { found = true; break }
			queue = append(queue, adj[id]...)
		}
		if found { outputs = append(outputs, root.OutputName) }
	}
	return outputs, nil
}

// ExplainWithLineage appends a field dependency summary to the regular plan explanation.
func (t *Table) ExplainWithLineage() (string, error) {
	if t == nil { return "", fmt.Errorf("cannot explain lineage for a nil table") }
	graph, err := t.TraceTableLineageGraph(); if err != nil { return "", err }
	var b strings.Builder
	b.WriteString(t.Explain()); b.WriteString("\nField lineage:")
	for _, row := range graph.DependencyMatrix() {
		b.WriteString("\n  "); b.WriteString(row.OutputName); b.WriteString(" <- ")
		if len(row.SourceReferences) > 0 {
			for i, source := range row.SourceReferences {
				if i > 0 { b.WriteString(", ") }
				b.WriteString(source.Operation); b.WriteString("[")
				b.WriteString(source.PlanNodeID); b.WriteString("].")
				b.WriteString(source.ColumnName)
			}
		} else if len(row.SourceColumns) == 0 {
			b.WriteString("(no resolved source)")
		} else {
			b.WriteString(strings.Join(row.SourceColumns, ", "))
		}
		if row.Unresolved { b.WriteString(" [unresolved dependencies]") }
	}
	return b.String(), nil
}
