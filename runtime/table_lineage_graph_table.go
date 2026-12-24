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
	MaxDepth int
	MaxStates int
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
	var visit func(TablePlanNode, string, int, []string) (string, error)
	visit = func(node TablePlanNode, column string, depth int, requestedPath []string) (string, error) {
		if depth > options.MaxDepth { return "", fmt.Errorf("lineage trace exceeded maximum depth %d", options.MaxDepth) }
		// A materialization snapshot re-presents the plan it wrapped: one child
		// with the identical output schema and the wrapped lineage copied
		// verbatim. Hop through it so the copied source indexes are resolved
		// against the node that actually produced them.
		if target, transparent := lineageTransparentChild(node); transparent { return visit(target, column, depth+1, requestedPath) }
		if !containsPlanColumn(node.OutputColumns, column) { return "", fmt.Errorf("column %q is absent from plan node %s (%s)", column, node.ID, node.Operation) }
		id := node.ID + "::" + column
		// The same nested-table column may be traversed through different
		// expanded field selectors. Keep those path-specific vertices distinct
		// so one selected field cannot suppress another field's source edges.
		if len(requestedPath) > 0 { id += "::path::" + fmt.Sprintf("%q", requestedPath) }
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
		// A rejected dependency is recorded on the node rather than returned:
		// identity operators copy upstream mappings verbatim, so one column may
		// name a source its input no longer exposes while every other column of
		// the same node still resolves. Failing the whole trace would discard
		// the provenance that survives.
		markUnresolved := func() {
			if result.Nodes[nodeIndex].Unresolved { return }
			result.Nodes[nodeIndex].Unresolved = true
		}
		addEdge := func(inputIndex int, sourceColumn string, sourcePath, childPath []string) error {
			if inputIndex < 0 || inputIndex >= len(node.Children) { markUnresolved(); return nil }
			child := node.Children[inputIndex]
			if !containsPlanColumn(child.OutputColumns, sourceColumn) { markUnresolved(); return nil }
			// Resolve the input vertex identity before recursing so edges are
			// recorded top-down: a consumer is listed before its producers.
			to := lineageResolvedPlanNode(child).ID + "::" + sourceColumn
			if len(childPath) > 0 { to += "::path::" + fmt.Sprintf("%q", childPath) }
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
			if _, err := visit(child, sourceColumn, depth+1, childPath); err != nil { return err }
			return nil
		}
		if mapping != nil && len(mapping.Sources) == 0 && !lineageMappingResolvesInChildren(node, *mapping) {
			// Identity operators copy legacy single-source provenance verbatim,
			// so a mapping can name a source its input no longer exposes. Multi-
			// source mappings are handled branch by branch below.
			// Follow the input column that carries the same provenance.
			if inputIndex, sourceColumn, ok := lineageAliasInput(node, *mapping); ok {
				if err := addEdge(inputIndex, sourceColumn, lineageMappingSourcePath(*mapping), requestedPath); err != nil { return "", err }
				return id, nil
			}
		}
		if mapping != nil && len(mapping.Sources) > 0 {
			sources := mapping.Sources
			// A nested-table expansion arrives here with the selected nested
			// field path. Restrict the nested operator's multi-source mapping
			// to that field instead of attributing every field in the nested
			// table to each expanded output.
			for _, source := range sources {
				childPath := requestedPath
				if len(requestedPath) > 0 {
					if len(source.Path) < len(requestedPath) {
						continue
					}
					matches := true
					for i := range requestedPath {
						if source.Path[i] != requestedPath[i] { matches = false; break }
					}
					if !matches { continue }
					childPath = source.Path[len(requestedPath):]
				} else {
					childPath = source.Path
				}
				if err := addEdge(source.InputIndex, source.ColumnName, source.Path, childPath); err != nil { return "", err }
			}
			if len(requestedPath) > 0 {
				matched := false
				for _, source := range sources {
					if len(source.Path) < len(requestedPath) { continue }
					matched = true
					for i := range requestedPath { if source.Path[i] != requestedPath[i] { matched = false; break } }
					if matched { break }
				}
				if !matched { return "", fmt.Errorf("nested source path %q does not resolve column %q at plan node %s", strings.Join(requestedPath, "."), column, node.ID) }
			}
			return id, nil
		}
		if mapping != nil && len(mapping.SourceColumns) > 0 {
			for _, sourceColumn := range mapping.SourceColumns {
				if err := addEdge(mapping.SourceInputIndex, sourceColumn, nil, nil); err != nil { return "", err }
			}
			return id, nil
		}
		if mapping != nil {
			if err := addEdge(mapping.SourceInputIndex, mapping.SourceName, mapping.SourcePath, append(append([]string(nil), mapping.SourcePath...), requestedPath...)); err != nil { return "", err }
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
		if err := addEdge(childIndex, column, nil, nil); err != nil { return "", err }
		return id, nil
	}
	for _, column := range t.columns {
		rootID, err := visit(plan, column.Name, 1, nil)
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
	// JSON has no way to distinguish an empty slice from an absent one, so a
	// round trip would otherwise turn a built-but-empty reference list into nil
	// and make the decoded graph differ from the one that was encoded.
	for i := range result.Edges {
		if result.Edges[i].References == nil { result.Edges[i].References = []ColumnDependencyReference{} }
	}
	if err := result.Validate(); err != nil { return err }
	*g = result
	return nil
}

// Validate reports whether the graph is a complete, mutually consistent lineage
// result: every node is reachable from a declared root and each root names the
// column it was traced for. Index construction accepts the weaker structural
// contract because patches legitimately append orphan nodes and re-point roots.
func (g TableLineageGraph) Validate() error {
	adjacency, err := g.validateStructure()
	if err != nil { return err }
	if err := g.validateStoppingStates(); err != nil { return err }
	for _, root := range g.Roots {
		for _, node := range g.Nodes {
			if node.ID != root.NodeID { continue }
			if node.Column != root.OutputName {
				return fmt.Errorf("table lineage root %q points to column %q at node %q", root.OutputName, node.Column, root.NodeID)
			}
			break
		}
	}
	reachable := make(map[string]bool, len(g.Nodes))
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

// validateStructure checks referential and state integrity without requiring
// the graph to be complete. It returns the adjacency map it derived.
func validateTableLineageSourcePath(path []string, owner string) error {
	for index, segment := range path {
		if segment == "" {
			return fmt.Errorf("table lineage %s contains empty source-path segment at index %d", owner, index)
		}
	}
	return nil
}

func (g TableLineageGraph) validateStructure() (map[string][]string, error) {
	nodes := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if err := validateTableLineageSourcePath(node.SourcePath, fmt.Sprintf("node %q", node.ID)); err != nil {
			return nil, err
		}
		if node.ID == "" {
			return nil, fmt.Errorf("table lineage graph contains a node with an empty ID")
		}
		if _, exists := nodes[node.ID]; exists {
			return nil, fmt.Errorf("table lineage graph contains duplicate node %q", node.ID)
		}
		nodes[node.ID] = node
	}
	roots := make(map[string]bool, len(g.Roots))
	adjacency := make(map[string][]string, len(g.Edges))
	for _, root := range g.Roots {
		if root.OutputName == "" || root.NodeID == "" {
			return nil, fmt.Errorf("table lineage graph contains an empty root")
		}
		if roots[root.OutputName] {
			return nil, fmt.Errorf("table lineage graph contains duplicate output %q", root.OutputName)
		}
		if _, exists := nodes[root.NodeID]; !exists {
			return nil, fmt.Errorf("table lineage root %q references unknown node %q", root.OutputName, root.NodeID)
		}
		roots[root.OutputName] = true
	}
	for _, edge := range g.Edges {
		if err := validateTableLineageSourcePath(edge.SourcePath, fmt.Sprintf("edge %q -> %q", edge.From, edge.To)); err != nil {
			return nil, err
		}
		if edge.SourceInputIndex < 0 {
			return nil, fmt.Errorf("table lineage edge %q -> %q has negative source input index %d", edge.From, edge.To, edge.SourceInputIndex)
		}
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
	}
	if err := (ColumnLineageGraph{Nodes:g.Nodes, Edges:g.Edges}).Validate(); err != nil {
		return nil, err
	}
	return adjacency, nil
}

// validateStoppingStates enforces terminal-state invariants. An unresolved
// node may still have outgoing edges: those edges describe dependencies that
// were resolved successfully while at least one sibling dependency was stale.
// Edge referential integrity is checked separately by validateStructure.
func (g TableLineageGraph) validateStoppingStates() error {
	outgoing := make(map[string]int, len(g.Nodes))
	for _, edge := range g.Edges { outgoing[edge.From]++ }
	for _, node := range g.Nodes {
		if node.Terminal && node.Unresolved {
			return fmt.Errorf("table lineage graph node %q cannot be both terminal and unresolved", node.ID)
		}
		if node.Terminal && outgoing[node.ID] > 0 {
			return fmt.Errorf("table lineage graph terminal node %q has outgoing dependencies", node.ID)
		}
	}
	return nil
}

// DependencyMatrix returns output-to-terminal-source dependencies in schema order.
func (g TableLineageGraph) DependencyMatrix() []TableColumnDependency {
	return g.dependencyMatrixForRoots(g.Roots)
}

// dependencyMatrixForRoots computes summaries for a selected, ordered subset
// of roots. It shares graph lookup construction while allowing callers that
// maintain immutable indexes to refresh only affected output rows.
func (g TableLineageGraph) dependencyMatrixForRoots(roots []TableLineageRoot) []TableColumnDependency {
	byID := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	adj := make(map[string][]ColumnLineageGraphEdge, len(g.Nodes))
	for _, node := range g.Nodes {
		byID[node.ID] = node
	}
	for _, edge := range g.Edges {
		adj[edge.From] = append(adj[edge.From], edge)
	}
	return buildTableColumnDependencyRows(roots, byID, adj)
}

// buildTableColumnDependencyRows computes selected output summaries against
// prebuilt node and forward-adjacency indexes.
type tableColumnDependencyState struct {
	nodeIndex uint32
	pathID uint32
}

type tableColumnDependencyVisitKey struct {
	nodeIndex uint32
	pathID uint32
}

type tableColumnDependencyIndexedEdge struct {
	to uint32
	sourcePath []string
}

type tableColumnDependencyGraphIndex struct {
	nodes []ColumnLineageGraphNode
	adjacency [][]tableColumnDependencyIndexedEdge
	indexByID map[string]uint32
	sourceColumnIDs []uint32
}

const invalidTableColumnDependencyNodeIndex = ^uint32(0)

// indexTableColumnDependencies converts string-keyed graph lookups into a
// batch-local dense index. Traversal states and adjacency then use integers;
// original node IDs remain on node records for emitted references.
func indexTableColumnDependencies(
	byID map[string]ColumnLineageGraphNode,
	adj map[string][]ColumnLineageGraphEdge,
) tableColumnDependencyGraphIndex {
	index := tableColumnDependencyGraphIndex{
		nodes: make([]ColumnLineageGraphNode, 0, len(byID)),
		adjacency: make([][]tableColumnDependencyIndexedEdge, 0, len(byID)),
		indexByID: make(map[string]uint32, len(byID)),
		sourceColumnIDs: make([]uint32, 0, len(byID)),
	}
	sourceColumnIndex := make(map[string]uint32)
	for id, node := range byID {
		nodeIndex := uint32(len(index.nodes))
		index.indexByID[id] = nodeIndex
		index.nodes = append(index.nodes, node)
		index.adjacency = append(index.adjacency, nil)
		columnID, exists := sourceColumnIndex[node.Column]
		if !exists {
			columnID = uint32(len(sourceColumnIndex))
			sourceColumnIndex[node.Column] = columnID
		}
		index.sourceColumnIDs = append(index.sourceColumnIDs, columnID)
	}
	for fromID, edges := range adj {
		fromIndex, ok := index.indexByID[fromID]
		if !ok {
			continue
		}
		indexed := make([]tableColumnDependencyIndexedEdge, 0, len(edges))
		for _, edge := range edges {
			toIndex, exists := index.indexByID[edge.To]
			if !exists {
				toIndex = invalidTableColumnDependencyNodeIndex
			}
			indexed = append(indexed, tableColumnDependencyIndexedEdge{
				to: toIndex, sourcePath: edge.SourcePath,
			})
		}
		index.adjacency[fromIndex] = indexed
	}
	return index
}

type tableColumnDependencyPathNode struct {
	parent uint32
	segment string
}

type tableColumnDependencyPathKey struct {
	parent uint32
	segment string
}

// tableColumnDependencyWorkspace reuses traversal buffers and per-root sets
// across a batch of output roots. Path sequences are interned as parent-linked
// nodes, so queue states and visited keys carry compact integer IDs rather
// than allocating formatted path strings.
type tableColumnDependencyReferenceKey struct {
	planNodeID string
	columnName string
	pathID uint32
}

type tableColumnDependencyWorkspace struct {
	queue []tableColumnDependencyState
	visited map[tableColumnDependencyVisitKey]uint64
	seenSources map[uint32]uint64
	seenReferences map[tableColumnDependencyReferenceKey]uint64
	pathNodes []tableColumnDependencyPathNode
	pathIndex map[tableColumnDependencyPathKey]uint32
	generation uint64
}

// reset starts an isolated root traversal. Generation stamps avoid clearing
// the maps on every root; path nodes and their interning index are shared by
// every root in this call.
func (w *tableColumnDependencyWorkspace) reset() {
	w.queue = w.queue[:0]
	w.generation++
	if w.generation == 0 {
		clear(w.visited)
		clear(w.seenSources)
		clear(w.seenReferences)
		w.generation = 1
	}
}

// appendPath interns each segment and returns the ID of the resulting path.
// ID zero represents the empty path.
func (w *tableColumnDependencyWorkspace) appendPath(parent uint32, segments []string) uint32 {
	if len(w.pathNodes) == 0 {
		// Reserve ID zero for the empty path.
		w.pathNodes = append(w.pathNodes, tableColumnDependencyPathNode{})
	}
	for _, segment := range segments {
		key := tableColumnDependencyPathKey{parent: parent, segment: segment}
		if id, ok := w.pathIndex[key]; ok {
			parent = id
			continue
		}
		id := uint32(len(w.pathNodes))
		w.pathNodes = append(w.pathNodes, tableColumnDependencyPathNode{
			parent: parent,
			segment: segment,
		})
		w.pathIndex[key] = id
		parent = id
	}
	return parent
}

// materializePath reconstructs an interned path only when a terminal source
// reference is emitted.
func (w *tableColumnDependencyWorkspace) materializePath(pathID uint32) []string {
	if pathID == 0 {
		return nil
	}
	path := make([]string, 0)
	for pathID != 0 {
		node := w.pathNodes[pathID]
		path = append(path, node.segment)
		pathID = node.parent
	}
	for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
		path[left], path[right] = path[right], path[left]
	}
	return path
}

func buildTableColumnDependencyRows(
	roots []TableLineageRoot,
	byID map[string]ColumnLineageGraphNode,
	adj map[string][]ColumnLineageGraphEdge,
) []TableColumnDependency {
	return buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
}

// buildTableColumnDependencyRowsWithWorkspace computes a batch of output rows
// while reusing queue capacity, path nodes, and generation-stamped maps. The
// traversal remains path-aware: distinct source paths through a shared DAG
// node must remain distinct in SourceReferences.
func buildTableColumnDependencyRowsWithWorkspace(
	roots []TableLineageRoot,
	byID map[string]ColumnLineageGraphNode,
	adj map[string][]ColumnLineageGraphEdge,
	workspace *tableColumnDependencyWorkspace,
) []TableColumnDependency {
	graph := indexTableColumnDependencies(byID, adj)
	return buildTableColumnDependencyRowsWithGraphIndex(roots, graph, workspace)
}

// buildTableColumnDependencyRowsWithGraphIndex traverses a caller-owned,
// immutable graph index. Callers may reuse the index across root batches as
// long as the underlying graph snapshot does not change.
func buildTableColumnDependencyRowsWithGraphIndex(
	roots []TableLineageRoot,
	graph tableColumnDependencyGraphIndex,
	workspace *tableColumnDependencyWorkspace,
) []TableColumnDependency {
	// The result is a per-output matrix: callers compare it with a freshly
	// rebuilt index, so an empty selection must be an empty slice rather than a
	// nil slice that would only be distinguishable by reflection.
	rows := appendTableColumnDependencyRowsWithGraphIndex(nil, roots, graph, workspace)
	if rows == nil {
		return []TableColumnDependency{}
	}
	return rows
}

// appendTableColumnDependencyRowsWithGraphIndex appends one row per root to dst.
// Callers processing successive root batches can reuse dst's backing array while
// retaining the immutable graph index and mutable, non-concurrent workspace.
func appendTableColumnDependencyRowsWithGraphIndex(
	dst []TableColumnDependency,
	roots []TableLineageRoot,
	graph tableColumnDependencyGraphIndex,
	workspace *tableColumnDependencyWorkspace,
) []TableColumnDependency {
	if workspace == nil {
		workspace = &tableColumnDependencyWorkspace{}
	}
	if workspace.visited == nil {
		workspace.visited = make(map[tableColumnDependencyVisitKey]uint64)
	}
	if workspace.seenSources == nil {
		workspace.seenSources = make(map[uint32]uint64)
	}
	if workspace.seenReferences == nil {
		workspace.seenReferences = make(map[tableColumnDependencyReferenceKey]uint64)
	}
	if workspace.pathIndex == nil {
		workspace.pathIndex = make(map[tableColumnDependencyPathKey]uint32)
	}
	workspace.pathNodes = workspace.pathNodes[:0]
	clear(workspace.pathIndex)

	result := dst
	for _, root := range roots {
		workspace.reset()
		row := TableColumnDependency{OutputName: root.OutputName}
		rootIndex, ok := graph.indexByID[root.NodeID]
		if !ok {
			rootIndex = invalidTableColumnDependencyNodeIndex
		}
		workspace.queue = append(workspace.queue, tableColumnDependencyState{nodeIndex: rootIndex})
		for head := 0; head < len(workspace.queue); head++ {
			current := workspace.queue[head]
			stateKey := tableColumnDependencyVisitKey{
				nodeIndex: current.nodeIndex,
				pathID: current.pathID,
			}
			if workspace.visited[stateKey] == workspace.generation {
				continue
			}
			workspace.visited[stateKey] = workspace.generation
			if current.nodeIndex == invalidTableColumnDependencyNodeIndex ||
				uint64(current.nodeIndex) >= uint64(len(graph.nodes)) {
				continue
			}
			node := graph.nodes[current.nodeIndex]
			if node.Unresolved {
				row.Unresolved = true
			}
			if node.Terminal {
				sourceColumnID := graph.sourceColumnIDs[current.nodeIndex]
				if workspace.seenSources[sourceColumnID] != workspace.generation {
					workspace.seenSources[sourceColumnID] = workspace.generation
					row.SourceColumns = append(row.SourceColumns, node.Column)
				}
				sourcePathID := current.pathID
				if sourcePathID == 0 && len(node.SourcePath) > 0 {
					sourcePathID = workspace.appendPath(0, node.SourcePath)
				}
				path := workspace.materializePath(sourcePathID)
				source := TableColumnDependencySource{
					NodeID: node.ID, PlanNodeID: node.PlanNodeID,
					Operation: node.Operation, ColumnName: node.Column,
					Path: path,
				}
				identity := tableColumnDependencyReferenceKey{
					planNodeID: source.PlanNodeID,
					columnName: source.ColumnName,
					pathID: sourcePathID,
				}
				if workspace.seenReferences[identity] != workspace.generation {
					workspace.seenReferences[identity] = workspace.generation
					row.SourceReferences = append(row.SourceReferences, source)
				}
			}
			for _, edge := range graph.adjacency[current.nodeIndex] {
				nextPathID := workspace.appendPath(current.pathID, edge.sourcePath)
				workspace.queue = append(workspace.queue, tableColumnDependencyState{
					nodeIndex: edge.to,
					pathID: nextPathID,
				})
			}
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
	if t == nil {
		return nil, fmt.Errorf("cannot trace impact on a nil table")
	}
	graph, err := t.TraceTableLineageGraph()
	if err != nil {
		return nil, err
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		return nil, err
	}

	// Select terminal identities in stable graph order, then ask the path-aware
	// traversal for every distinct route to each source. De-duplicating only by
	// source identity would discard alternate routes through shared DAG nodes.
	seen := make(map[string]bool)
	var result []TableColumnImpact
	for _, node := range graph.Nodes {
		if !node.Terminal || !matches(node) {
			continue
		}
		// Keep same-named terminal columns from different source plan nodes
		// distinct; the name-only API intentionally reports all of them.
		key := identity(node) + "\x00" + node.PlanNodeID
		if seen[key] {
			continue
		}
		seen[key] = true
		paths, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
			PlanNodeID: node.PlanNodeID,
			SourceName: node.Column,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, paths...)
	}
	return result, nil
}

// TraceColumnImpactPaths returns every distinct simple route from each output
// root to the requested exact source. Unlike the compatibility report API, it
// does not collapse two routes that reach the same terminal source node.
// MaxPaths defaults to 10000 to bound path explosion in highly shared graphs.
func (t *Table) TraceColumnImpactPaths(query TableColumnImpactQuery) ([]TableColumnImpact, error) {
	if t == nil {
		return nil, fmt.Errorf("cannot trace impact on a nil table")
	}
	index, err := t.LineageGraphIndex()
	if err != nil {
		return nil, err
	}
	return index.TraceColumnImpactPaths(query)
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
 index,err:=NewTableLineageGraphIndex(g)
 if err!=nil { return nil,err }
 return index.OutputsDependingOnSource(planNodeID,sourceName),nil
}
// ExplainWithLineage appends a field dependency summary to the regular plan explanation.
func (t *Table) ExplainWithLineage() (string, error) {
	if t == nil { return "", fmt.Errorf("cannot explain lineage for a nil table") }
	graph, err := t.TraceTableLineageGraph(); if err != nil { return "", err }
	rootIDs := make(map[string]string, len(graph.Roots))
	for _, root := range graph.Roots { rootIDs[root.OutputName] = root.NodeID }
	var b strings.Builder
	b.WriteString(t.Explain()); b.WriteString("\nField lineage:")
	for _, row := range graph.DependencyMatrix() {
		b.WriteString("\n  "); b.WriteString(row.OutputName); b.WriteString(" <- ")
		// A root that is also its own terminal source is an identity, so it
		// reads better as a plain column than as a qualified self-reference.
		if len(row.SourceReferences) > 0 && !tableLineageRowIsSelfIdentity(row, rootIDs[row.OutputName]) {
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

// tableLineageRowIsSelfIdentity reports whether every recorded dependency of a
// row terminates at the row's own root node.
func tableLineageRowIsSelfIdentity(row TableColumnDependency, rootNodeID string) bool {
	if rootNodeID == "" { return false }
	for _, source := range row.SourceReferences {
		if source.NodeID != rootNodeID { return false }
	}
	return true
}
