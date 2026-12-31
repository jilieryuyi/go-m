package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Validate checks graph identity and edge integrity. It does not attempt to
// infer or repair missing dependencies.
func (g ColumnLineageGraph) Validate() error {
	nodes := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if node.ID == "" || node.PlanNodeID == "" || node.Column == "" {
			return fmt.Errorf("lineage graph contains a node with an empty identity")
		}
		if _, exists := nodes[node.ID]; exists {
			return fmt.Errorf("lineage graph contains duplicate node %q", node.ID)
		}
		nodes[node.ID] = node
	}
	edges := make(map[string]bool, len(g.Edges))
	for _, edge := range g.Edges {
		if edge.SourceInputIndex < 0 {
			return fmt.Errorf("lineage edge %q -> %q has negative source input index %d", edge.From, edge.To, edge.SourceInputIndex)
		}
		if _, ok := nodes[edge.From]; !ok {
			return fmt.Errorf("lineage edge references unknown source node %q", edge.From)
		}
		if _, ok := nodes[edge.To]; !ok {
			return fmt.Errorf("lineage edge references unknown target node %q", edge.To)
		}
		if edge.From == edge.To {
			return fmt.Errorf("lineage graph contains self edge %q", edge.From)
		}
		// Parallel edges are meaningful when the same plan vertex is reached
		// through distinct operator inputs or nested source paths.
		key := fmt.Sprintf("%s\x00%s\x00%d\x00%q", edge.From, edge.To, edge.SourceInputIndex, edge.SourcePath)
		if edges[key] {
			return fmt.Errorf("lineage graph contains duplicate edge %q -> %q for input %d", edge.From, edge.To, edge.SourceInputIndex)
		}
		edges[key] = true
	}
	// Kahn's algorithm detects cycles without recursive stack growth. This
	// validation also handles externally supplied graphs with very deep chains.
	adjacency := make(map[string][]string, len(nodes))
	indegree := make(map[string]int, len(nodes))
	for id := range nodes { indegree[id] = 0 }
	for _, edge := range g.Edges {
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
		indegree[edge.To]++
	}
	queue := make([]string, 0, len(nodes))
	for id, degree := range indegree {
		if degree == 0 { queue = append(queue, id) }
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		visited++
		for _, next := range adjacency[id] {
			indegree[next]--
			if indegree[next] == 0 { queue = append(queue, next) }
		}
	}
	if visited != len(nodes) {
		return fmt.Errorf("lineage graph contains a cycle")
	}
	return nil
}

// MarshalJSON validates the detached graph before encoding it.
func (g ColumnLineageGraph) MarshalJSON() ([]byte, error) {
	type plain ColumnLineageGraph
	if err := g.Validate(); err != nil { return nil, err }
	return json.Marshal(plain(g))
}

// UnmarshalJSON decodes and validates a graph before exposing it.
func (g *ColumnLineageGraph) UnmarshalJSON(data []byte) error {
	if g == nil { return fmt.Errorf("cannot unmarshal lineage graph into nil receiver") }
	type plain ColumnLineageGraph
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil { return err }
	result := ColumnLineageGraph(decoded)
	if err := result.Validate(); err != nil { return err }
	*g = result
	return nil
}

// lineageAdjacency builds ordered adjacency indexes once so repeated graph
// traversals are O(V+E), rather than rescanning every edge for each node.
func (g ColumnLineageGraph) lineageAdjacency() (map[string][]string, map[string][]string, map[string]ColumnLineageGraphNode) {
	forward := make(map[string][]string, len(g.Nodes))
	reverse := make(map[string][]string, len(g.Nodes))
	byID := make(map[string]ColumnLineageGraphNode, len(g.Nodes))
	for _, node := range g.Nodes {
		byID[node.ID] = node
	}
	for _, edge := range g.Edges {
		forward[edge.From] = append(forward[edge.From], edge.To)
		reverse[edge.To] = append(reverse[edge.To], edge.From)
	}
	return forward, reverse, byID
}

// Upstream returns the transitive dependencies reachable from nodeID. The
// starting node is excluded; result order follows graph node order.
func (g ColumnLineageGraph) Upstream(nodeID string) []ColumnLineageGraphNode {
	forward, _, _ := g.lineageAdjacency()
	reachable := make(map[string]bool)
	visited := map[string]bool{nodeID: true}
	queue := []string{nodeID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range forward[current] {
			if visited[next] {
				continue
			}
			visited[next] = true
			reachable[next] = true
			queue = append(queue, next)
		}
	}
	return g.nodesInOrder(reachable)
}

// Downstream returns all transitive outputs that depend on nodeID. The start
// node is excluded and graph node order is preserved.
func (g ColumnLineageGraph) Downstream(nodeID string) []ColumnLineageGraphNode {
	_, reverse, _ := g.lineageAdjacency()
	reachable := make(map[string]bool)
	visited := map[string]bool{nodeID: true}
	queue := []string{nodeID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, previous := range reverse[current] {
			if visited[previous] {
				continue
			}
			visited[previous] = true
			reachable[previous] = true
			queue = append(queue, previous)
		}
	}
	return g.nodesInOrder(reachable)
}

func (g ColumnLineageGraph) nodesInOrder(ids map[string]bool) []ColumnLineageGraphNode {
	result := make([]ColumnLineageGraphNode, 0, len(ids))
	for _, node := range g.Nodes {
		if ids[node.ID] {
			result = append(result, node)
		}
	}
	return result
}

// FindPath returns the first deterministic shortest dependency path from
// fromID to toID, including both endpoints. Edges are traversed output-to-input.
func (g ColumnLineageGraph) FindPath(fromID, toID string) ([]ColumnLineageGraphNode, bool) {
	forward, _, byID := g.lineageAdjacency()
	if _, ok := byID[fromID]; !ok {
		return nil, false
	}
	if _, ok := byID[toID]; !ok {
		return nil, false
	}
	if fromID == toID {
		return []ColumnLineageGraphNode{byID[fromID]}, true
	}
	previous := make(map[string]string, len(byID))
	visited := map[string]bool{fromID: true}
	queue := []string{fromID}
	found := false
	for len(queue) > 0 && !found {
		current := queue[0]
		queue = queue[1:]
		for _, next := range forward[current] {
			if visited[next] {
				continue
			}
			visited[next] = true
			previous[next] = current
			if next == toID {
				found = true
				break
			}
			queue = append(queue, next)
		}
	}
	if !found {
		return nil, false
	}
	ids := []string{toID}
	for current := toID; current != fromID; {
		current = previous[current]
		ids = append(ids, current)
	}
	result := make([]ColumnLineageGraphNode, len(ids))
	for i, id := range ids {
		result[len(ids)-1-i] = byID[id]
	}
	return result, true
}

// TraceAffectedColumns returns output columns whose recorded dependency graph
// reaches a terminal source column with sourceName. Results follow table schema
// order; unresolved dependencies are never treated as source matches.
func (t *Table) TraceAffectedColumns(sourceName string) ([]string, error) {
	return t.TraceAffectedColumnsBySources([]string{sourceName})
}

// TraceAffectedColumnsBySources returns output columns depending on at least
// one named terminal source column. Source names are de-duplicated; output order
// follows the table schema. Dependencies are read from recorded lineage only.
func (t *Table) TraceAffectedColumnsBySources(sourceNames []string) ([]string, error) {
	if t == nil { return nil, fmt.Errorf("cannot trace impact on a nil table") }
	if len(sourceNames) == 0 { return nil, fmt.Errorf("at least one source column name is required") }
	sources := make(map[string]struct{}, len(sourceNames))
	for _, name := range sourceNames {
		if name == "" { return nil, fmt.Errorf("source column name must not be empty") }
		sources[name] = struct{}{}
	}
	graphs, err := t.TraceTableLineage()
	if err != nil { return nil, err }
	affected := make([]string, 0)
	for _, graph := range graphs {
		for _, node := range graph.Nodes {
			if !node.Terminal { continue }
			if _, found := sources[node.Column]; found {
				affected = append(affected, graph.OutputName)
				break
			}
		}
	}
	return affected, nil
}


// TableLineageGraphIndex is an immutable, reusable index over a detached table
// lineage graph. Construction validates and deep-copies the graph; callers
// cannot mutate the index through the input graph or returned values.
// TableLineageGraphChangeSet describes an atomic patch against one indexed
// graph snapshot. Node and edge identities are stable IDs and edge keys.
// A non-nil Roots replaces the complete output-root set; nil leaves it intact.
type TableLineageGraphChangeSet struct {
	AddedNodes []ColumnLineageGraphNode
	UpdatedNodes []ColumnLineageGraphNode
	RemovedNodeIDs []string
	AddedEdges []ColumnLineageGraphEdge
	RemovedEdges []ColumnLineageGraphEdge
	Roots *[]TableLineageRoot
}

type TableLineageGraphIndex struct {
 graph TableLineageGraph
 nodes map[string]ColumnLineageGraphNode
 forward map[string][]ColumnLineageGraphEdge
 reverse map[string][]ColumnLineageGraphEdge
 roots map[string]string
 positions map[string]int
 topological []int
 topologicalRanks []int
 terminalPositions []int
 dependencyMatrix []TableColumnDependency
 outputRefs map[string][]string
 // stableSlots maps immutable node identities to append-only slot IDs. Empty
 // entries in slotIDs are tombstones and are never reused within a lineage.
 stableSlots map[string]int
 slotIDs []string
 slotToDense []int
 denseToSlot []int
 forwardBySlot map[int][]ColumnLineageGraphEdge
 reverseBySlot map[int][]ColumnLineageGraphEdge
 initialized bool
}

// NewTableLineageGraphIndex validates and indexes a table lineage graph. Only
// referential integrity is required: incremental patches leave nodes briefly
// unrooted and re-point roots at columns other than the one they name, both of
// which are legal intermediate states for a query structure.
func NewTableLineageGraphIndex(graph TableLineageGraph) (*TableLineageGraphIndex, error) {
 if _, err := graph.validateStructure(); err != nil { return nil, err }
 snapshot := cloneTableLineageGraph(graph)
 index := &TableLineageGraphIndex{
  graph:snapshot,
  nodes:make(map[string]ColumnLineageGraphNode,len(snapshot.Nodes)),
  forward:make(map[string][]ColumnLineageGraphEdge,len(snapshot.Nodes)),
  reverse:make(map[string][]ColumnLineageGraphEdge,len(snapshot.Nodes)),
  roots:make(map[string]string,len(snapshot.Roots)),
  positions:make(map[string]int,len(snapshot.Nodes)),
  topological:make([]int,0,len(snapshot.Nodes)),
  terminalPositions:make([]int,0),
  stableSlots:make(map[string]int,len(snapshot.Nodes)),
  slotIDs:make([]string,0,len(snapshot.Nodes)),
  slotToDense:make([]int,0,len(snapshot.Nodes)),
  denseToSlot:make([]int,0,len(snapshot.Nodes)),
  forwardBySlot:make(map[int][]ColumnLineageGraphEdge,len(snapshot.Nodes)),
  reverseBySlot:make(map[int][]ColumnLineageGraphEdge,len(snapshot.Nodes)),
 }
 for position, node := range snapshot.Nodes {
  index.nodes[node.ID] = node
  index.positions[node.ID] = position
  index.stableSlots[node.ID] = position
  index.slotIDs = append(index.slotIDs,node.ID)
  index.slotToDense = append(index.slotToDense,position)
  index.denseToSlot = append(index.denseToSlot,position)
  if node.Terminal { index.terminalPositions = append(index.terminalPositions, position) }
 }
 for _, edge := range snapshot.Edges {
  index.forward[edge.From] = append(index.forward[edge.From], edge)
  index.reverse[edge.To] = append(index.reverse[edge.To], edge)
 }
 // Cache a deterministic topological order for shared-root reachability.
 indegree := make([]int, len(snapshot.Nodes))
 for _, edge := range snapshot.Edges {
  if target, ok := index.positions[edge.To]; ok { indegree[target]++ }
 }
 topoQueue := make([]int, 0, len(snapshot.Nodes))
 for position, degree := range indegree {
  if degree == 0 { topoQueue = append(topoQueue, position) }
 }
 for head := 0; head < len(topoQueue); head++ {
  position := topoQueue[head]
  index.topological = append(index.topological, position)
  nodeID := snapshot.Nodes[position].ID
  for _, edge := range index.forward[nodeID] {
   next, ok := index.positions[edge.To]
   if !ok { continue }
   indegree[next]--
   if indegree[next] == 0 { topoQueue = append(topoQueue, next) }
  }
 }
 if len(index.topological) != len(snapshot.Nodes) {
  return nil, fmt.Errorf("lineage graph topological index is incomplete")
 }
 index.topologicalRanks = buildTableLineageTopologicalRanks(index.topological, len(snapshot.Nodes))
 for _, root := range snapshot.Roots { index.roots[root.OutputName] = root.NodeID }
 index.dependencyMatrix = snapshot.DependencyMatrix()
 index.outputRefs = buildTableLineageOutputReferences(snapshot.Roots, index.forward)
 rebuildLineageStableSlotAdjacency(index)
 index.initialized = true
 return index,nil
}

// ApplyChanges creates a new immutable graph index by applying a validated
// change set to this snapshot. The receiver and its backing data are untouched.
// Removing a node also removes its incident edges and any roots that reference it.
// Derived indexes are rebuilt and validated before the new snapshot is returned.
func (i *TableLineageGraphIndex) ApplyChanges(changes TableLineageGraphChangeSet) (*TableLineageGraphIndex, error) {
	if i == nil || !i.initialized {
		return nil, fmt.Errorf("table lineage graph index must be created with NewTableLineageGraphIndex")
	}
	graph := cloneTableLineageGraph(i.graph)

	removedNodes := make(map[string]struct{}, len(changes.RemovedNodeIDs))
	for _, id := range changes.RemovedNodeIDs {
		if id == "" { return nil, fmt.Errorf("removed node ID must not be empty") }
		if _, exists := removedNodes[id]; exists { return nil, fmt.Errorf("duplicate removed node ID %q", id) }
		removedNodes[id] = struct{}{}
	}
	nodePositions := make(map[string]int, len(graph.Nodes))
	for pos, node := range graph.Nodes { nodePositions[node.ID] = pos }
	for _, id := range changes.RemovedNodeIDs {
		if _, exists := nodePositions[id]; !exists { return nil, fmt.Errorf("cannot remove unknown node %q", id) }
	}

	updated := make(map[string]ColumnLineageGraphNode, len(changes.UpdatedNodes))
	for _, node := range changes.UpdatedNodes {
		if node.ID == "" { return nil, fmt.Errorf("updated node ID must not be empty") }
		if _, exists := updated[node.ID]; exists { return nil, fmt.Errorf("duplicate updated node ID %q", node.ID) }
		if _, exists := nodePositions[node.ID]; !exists { return nil, fmt.Errorf("cannot update unknown node %q", node.ID) }
		if _, removing := removedNodes[node.ID]; removing { return nil, fmt.Errorf("cannot update removed node %q", node.ID) }
		updated[node.ID] = cloneColumnLineageGraphNode(node)
	}
	added := make(map[string]struct{}, len(changes.AddedNodes))
	for _, node := range changes.AddedNodes {
		if node.ID == "" { return nil, fmt.Errorf("added node ID must not be empty") }
		if _, exists := nodePositions[node.ID]; exists { return nil, fmt.Errorf("cannot add existing node %q", node.ID) }
		if _, exists := added[node.ID]; exists { return nil, fmt.Errorf("duplicate added node ID %q", node.ID) }
		added[node.ID] = struct{}{}
	}
	nodes := make([]ColumnLineageGraphNode, 0, len(graph.Nodes)+len(changes.AddedNodes))
	for _, node := range graph.Nodes {
		if _, removing := removedNodes[node.ID]; removing { continue }
		if replacement, exists := updated[node.ID]; exists { node = replacement }
		nodes = append(nodes, cloneColumnLineageGraphNode(node))
	}
	for _, node := range changes.AddedNodes { nodes = append(nodes, cloneColumnLineageGraphNode(node)) }

	removedEdges := make(map[string]struct{}, len(changes.RemovedEdges))
	for _, edge := range changes.RemovedEdges {
		key := tableLineageEdgeKey(edge)
		if _, exists := removedEdges[key]; exists { return nil, fmt.Errorf("duplicate removed edge %q -> %q", edge.From, edge.To) }
		removedEdges[key] = struct{}{}
	}
	edgeKeys := make(map[string]struct{}, len(graph.Edges)+len(changes.AddedEdges))
	edges := make([]ColumnLineageGraphEdge, 0, len(graph.Edges)+len(changes.AddedEdges))
	for _, edge := range graph.Edges {
		key := tableLineageEdgeKey(edge)
		edgeKeys[key] = struct{}{}
		if _, removing := removedEdges[key]; removing { continue }
		if _, fromRemoved := removedNodes[edge.From]; fromRemoved { continue }
		if _, toRemoved := removedNodes[edge.To]; toRemoved { continue }
		edges = append(edges, cloneColumnLineageGraphEdge(edge))
	}
	for _, edge := range changes.RemovedEdges {
		key := tableLineageEdgeKey(edge)
		if _, exists := edgeKeys[key]; !exists { return nil, fmt.Errorf("cannot remove unknown edge key %q", key) }
	}
	for _, edge := range changes.AddedEdges {
		key := tableLineageEdgeKey(edge)
		if _, exists := edgeKeys[key]; exists {
			if _, explicitlyRemoved := removedEdges[key]; !explicitlyRemoved {
				return nil, fmt.Errorf("cannot add existing edge %q -> %q", edge.From, edge.To)
			}
		}
		if _, exists := removedEdges[key]; exists { return nil, fmt.Errorf("cannot remove and add the same edge in one change set") }
		edgeKeys[key] = struct{}{}
		edges = append(edges, cloneColumnLineageGraphEdge(edge))
	}

	roots := append([]TableLineageRoot(nil), graph.Roots...)
	if changes.Roots != nil { roots = append([]TableLineageRoot(nil), (*changes.Roots)...)}
	if len(removedNodes) > 0 {
		filtered := roots[:0]
		for _, root := range roots {
			if _, removed := removedNodes[root.NodeID]; !removed { filtered = append(filtered, root) }
		}
		roots = filtered
	}
	candidate := TableLineageGraph{Roots: roots, Nodes: nodes, Edges: edges}
	// Metadata-only node patches do not change graph connectivity. Validate the
	// complete candidate, then reuse immutable adjacency/topology/root indexes.
	// Compose node deletion with edge-only copy-on-write maintenance. First
	// publish an intermediate snapshot containing only the vertex deletion,
// then apply the explicit edge delta against that snapshot. Both stages are
	// private immutable values; the caller sees only the fully validated result.
	if len(changes.RemovedNodeIDs) > 0 && len(changes.AddedNodes) == 0 &&
		len(changes.UpdatedNodes) == 0 && len(changes.AddedEdges)+len(changes.RemovedEdges) > 0 &&
		changes.Roots == nil {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		removedGraph := cloneTableLineageGraph(i.graph)
		removedSet := make(map[string]struct{}, len(changes.RemovedNodeIDs))
		for _, id := range changes.RemovedNodeIDs { removedSet[id] = struct{}{} }
		filteredNodes := make([]ColumnLineageGraphNode, 0, len(removedGraph.Nodes)-len(removedSet))
		for _, node := range removedGraph.Nodes {
			if _, drop := removedSet[node.ID]; !drop { filteredNodes = append(filteredNodes, node) }
		}
		filteredEdges := make([]ColumnLineageGraphEdge, 0, len(removedGraph.Edges))
		for _, edge := range removedGraph.Edges {
			_, fromRemoved := removedSet[edge.From]
			_, toRemoved := removedSet[edge.To]
			if !fromRemoved && !toRemoved { filteredEdges = append(filteredEdges, edge) }
		}
		removedGraph.Nodes = filteredNodes
		removedGraph.Edges = filteredEdges
		filteredRoots := make([]TableLineageRoot, 0, len(removedGraph.Roots))
		for _, root := range removedGraph.Roots {
			if _, drop := removedSet[root.NodeID]; !drop { filteredRoots = append(filteredRoots, root) }
		}
		removedGraph.Roots = filteredRoots
		intermediate, err := i.reindexRemovedNodes(removedGraph, changes.RemovedNodeIDs)
		if err != nil { return nil, err }
		return intermediate.reindexEdges(candidate, changes).canonicalTopology(), nil
	}
	if len(changes.RemovedNodeIDs) > 0 && len(changes.AddedNodes) == 0 &&
		len(changes.UpdatedNodes) == 0 && len(changes.AddedEdges) == 0 &&
		len(changes.RemovedEdges) == 0 {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		if next, ok := i.reindexRemovedIsolatedTailNodes(candidate, changes.RemovedNodeIDs); ok {
			return next, nil
		}
		// Any other node deletion still needs fresh dense positions and derived
		// indexes, but its adjacency changes are limited to buckets incident to
		// the removed nodes. Preserve unaffected immutable buckets by sharing them.
		if changes.Roots == nil {
			return i.reindexRemovedNodes(candidate, changes.RemovedNodeIDs)
		}
	}
	if len(changes.AddedNodes) > 0 && len(changes.RemovedNodeIDs) == 0 &&
		len(changes.UpdatedNodes) == 0 && len(changes.RemovedEdges) == 0 {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		// First extend the stable node-position space without connectivity,
		// then compose the existing edge-only copy-on-write patcher.
		nodeOnly := TableLineageGraph{
			Roots: append([]TableLineageRoot(nil), candidate.Roots...),
			Nodes: cloneTableLineageGraph(candidate).Nodes,
			Edges: cloneTableLineageGraph(i.graph).Edges,
		}
		if _, err := nodeOnly.validateStructure(); err != nil { return nil, err }
		appended := i.reindexAppendedNodes(nodeOnly, changes.AddedNodes)
		if len(changes.AddedEdges) == 0 {
			return appended, nil
		}
		return appended.reindexEdges(candidate, changes), nil
	}
	if len(changes.AddedNodes) == 0 && len(changes.RemovedNodeIDs) == 0 &&
		len(changes.AddedEdges) == 0 && len(changes.RemovedEdges) == 0 &&
		len(changes.UpdatedNodes) == 0 && changes.Roots != nil {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		return i.reindexRoots(candidate), nil
	}
	if len(changes.AddedNodes) == 0 && len(changes.RemovedNodeIDs) == 0 &&
		len(changes.AddedEdges) == 0 && len(changes.RemovedEdges) == 0 &&
		changes.Roots == nil {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		return i.reindexNodeMetadata(candidate), nil
	}
	if len(changes.AddedNodes) == 0 && len(changes.RemovedNodeIDs) == 0 &&
		(len(changes.AddedEdges) > 0 || len(changes.RemovedEdges) > 0) &&
		changes.Roots == nil && len(changes.UpdatedNodes) == 0 {
		if _, err := candidate.validateStructure(); err != nil { return nil, err }
		return i.reindexEdges(candidate, changes), nil
	}
	rebuilt, err := NewTableLineageGraphIndex(candidate)
	if err != nil { return nil, err }
	i.inheritStableSlots(rebuilt, candidate)
	return rebuilt, nil
}

// reindexRemovedIsolatedTailNodes removes a contiguous suffix of isolated
// append-only slots without renumbering any surviving node. Other deletions
// retain the validated full-rebuild fallback because dense graph positions are
// currently shared by topology, adjacency, and dependency traversal indexes.
func (i *TableLineageGraphIndex) reindexRemovedIsolatedTailNodes(graph TableLineageGraph, removedIDs []string) (*TableLineageGraphIndex, bool) {
	first := len(i.graph.Nodes)
	removed := make(map[string]struct{}, len(removedIDs))
	for _, id := range removedIDs {
		position, exists := i.positions[id]
		if !exists { return nil, false }
		if position < first { first = position }
		removed[id] = struct{}{}
	}
	if first == len(i.graph.Nodes) { return nil, false }
	if len(i.graph.Nodes)-first != len(removed) { return nil, false }
	for position := first; position < len(i.graph.Nodes); position++ {
		if _, exists := removed[i.graph.Nodes[position].ID]; !exists { return nil, false }
	}
	for _, edge := range i.graph.Edges {
		if _, from := removed[edge.From]; from { return nil, false }
		if _, to := removed[edge.To]; to { return nil, false }
	}
	// The append-only tail is also the tail of the cached topological order.
	if len(i.topological) != len(i.graph.Nodes) { return nil, false }
	for _, position := range i.topological[len(i.topological)-(len(i.graph.Nodes)-first):] {
		if position < first { return nil, false }
	}
	snapshot := cloneTableLineageGraph(graph)
	nodes := make(map[string]ColumnLineageGraphNode, len(i.nodes)-len(removed))
	for id, node := range i.nodes {
		if _, drop := removed[id]; !drop { nodes[id] = node }
	}
	positions := make(map[string]int, len(i.positions)-len(removed))
	for id, position := range i.positions {
		if _, drop := removed[id]; !drop { positions[id] = position }
	}
	forward := make(map[string][]ColumnLineageGraphEdge, len(i.forward))
	for id, edges := range i.forward { forward[id] = edges }
	reverse := make(map[string][]ColumnLineageGraphEdge, len(i.reverse))
	for id, edges := range i.reverse { reverse[id] = edges }
	topological := append([]int(nil), i.topological[:0]...)
	for _, position := range i.topological {
		if position < first { topological = append(topological, position) }
	}
	ranks := buildTableLineageTopologicalRanks(topological, len(snapshot.Nodes))
	terminalPositions := make([]int, 0, len(i.terminalPositions))
	for _, position := range i.terminalPositions {
		if position < first { terminalPositions = append(terminalPositions, position) }
	}
	roots := make(map[string]string, len(snapshot.Roots))
	for _, root := range snapshot.Roots { roots[root.OutputName] = root.NodeID }
	next := &TableLineageGraphIndex{
		graph: snapshot, nodes: nodes, forward: forward, reverse: reverse,
		roots: roots, positions: positions, topological: topological,
		topologicalRanks: ranks, terminalPositions: terminalPositions,
		dependencyMatrix: snapshot.DependencyMatrix(),
		stableSlots: cloneLineageStableSlots(i.stableSlots),
		slotIDs: append([]string(nil), i.slotIDs...),
		initialized: true,
	}
	i.inheritStableSlots(next, graph)
	return next, true
}

// reindexAppendedNodes extends the stable position space for disconnected
// nodes. Existing node positions, adjacency buckets, and topological ranks do
// not move; newly appended nodes are isolated and can be appended to the order.
// Edge-bearing node additions use the fully validated rebuild path.
func (i *TableLineageGraphIndex) reindexAppendedNodes(graph TableLineageGraph, added []ColumnLineageGraphNode) *TableLineageGraphIndex {
	snapshot := cloneTableLineageGraph(graph)
	nodes := make(map[string]ColumnLineageGraphNode, len(i.nodes)+len(added))
	for id, node := range i.nodes { nodes[id] = node }
	positions := make(map[string]int, len(i.positions)+len(added))
	for id, position := range i.positions { positions[id] = position }
	forward := make(map[string][]ColumnLineageGraphEdge, len(i.forward))
	for id, edges := range i.forward { forward[id] = edges }
	reverse := make(map[string][]ColumnLineageGraphEdge, len(i.reverse))
	for id, edges := range i.reverse { reverse[id] = edges }

	stableSlots := cloneLineageStableSlots(i.stableSlots)
	slotIDs := append([]string(nil), i.slotIDs...)
	topological := append([]int(nil), i.topological...)
	ranks := append([]int(nil), i.topologicalRanks...)
	terminalPositions := append([]int(nil), i.terminalPositions...)
	for _, node := range added {
		position := len(positions)
		detached := cloneColumnLineageGraphNode(node)
		nodes[node.ID] = detached
		positions[node.ID] = position
		stableSlots[node.ID] = len(slotIDs)
		slotIDs = append(slotIDs, node.ID)
		topological = append(topological, position)
		ranks = append(ranks, len(topological)-1)
		if node.Terminal { terminalPositions = append(terminalPositions, position) }
	}
	roots := make(map[string]string, len(snapshot.Roots))
	for _, root := range snapshot.Roots { roots[root.OutputName] = root.NodeID }
	next := &TableLineageGraphIndex{
		graph: snapshot,
		nodes: nodes,
		forward: forward,
		reverse: reverse,
		roots: roots,
		positions: positions,
		topological: topological,
		topologicalRanks: ranks,
		terminalPositions: terminalPositions,
		dependencyMatrix: snapshot.DependencyMatrix(),
		stableSlots: stableSlots, slotIDs: slotIDs,
		initialized: true,
	}
	rebuildLineageSlotDenseMaps(next)
	rebuildLineageStableSlotAdjacency(next)
	return next
}

// reindexEdges applies copy-on-write adjacency bucket updates for edge-only
// patches. Node positions and root lookup remain valid; topology and dependency
// summaries are refreshed against the candidate graph.
func (i *TableLineageGraphIndex) reindexEdges(graph TableLineageGraph, changes TableLineageGraphChangeSet) *TableLineageGraphIndex {
	snapshot := cloneTableLineageGraph(graph)
	forward := make(map[string][]ColumnLineageGraphEdge, len(i.forward))
	reverse := make(map[string][]ColumnLineageGraphEdge, len(i.reverse))
	for id, edges := range i.forward {
		forward[id] = edges
	}
	for id, edges := range i.reverse {
		reverse[id] = edges
	}

	type bucketChanges struct {
		removed map[string]struct{}
		added   []ColumnLineageGraphEdge
	}
	forwardChanges := make(map[string]*bucketChanges)
	reverseChanges := make(map[string]*bucketChanges)
	getChanges := func(changes map[string]*bucketChanges, id string) *bucketChanges {
		bucket := changes[id]
		if bucket == nil {
			bucket = &bucketChanges{}
			changes[id] = bucket
		}
		return bucket
	}
	for _, edge := range changes.RemovedEdges {
		key := tableLineageEdgeKey(edge)
		from := getChanges(forwardChanges, edge.From)
		if from.removed == nil {
			from.removed = make(map[string]struct{})
		}
		from.removed[key] = struct{}{}
		to := getChanges(reverseChanges, edge.To)
		if to.removed == nil {
			to.removed = make(map[string]struct{})
		}
		to.removed[key] = struct{}{}
	}
	for _, edge := range changes.AddedEdges {
		from := getChanges(forwardChanges, edge.From)
		from.added = append(from.added, edge)
		to := getChanges(reverseChanges, edge.To)
		to.added = append(to.added, edge)
	}
	for id, bucket := range forwardChanges {
		updated := applyLineageEdgeBucketChanges(i.forward[id], bucket.removed, bucket.added)
		if len(updated) == 0 {
			delete(forward, id)
		} else {
			forward[id] = updated
		}
	}
	for id, bucket := range reverseChanges {
		updated := applyLineageEdgeBucketChanges(i.reverse[id], bucket.removed, bucket.added)
		if len(updated) == 0 {
			delete(reverse, id)
		} else {
			reverse[id] = updated
		}
	}

	// Only roots that can reach a changed edge's source can observe the patch.
	// Discover those roots through the previous reverse index, then rebuild only
	// their dependency rows against the candidate forward adjacency.
	ancestors := make(map[string]struct{})
	queue := make([]string, 0, len(changes.AddedEdges)+len(changes.RemovedEdges))
	seed := func(id string) {
		if _, exists := ancestors[id]; exists {
			return
		}
		ancestors[id] = struct{}{}
		queue = append(queue, id)
	}
	for _, edge := range changes.RemovedEdges {
		seed(edge.From)
	}
	for _, edge := range changes.AddedEdges {
		seed(edge.From)
	}
	for head := 0; head < len(queue); head++ {
		for _, edge := range i.reverse[queue[head]] {
			seed(edge.From)
		}
	}
	affectedRoots := make([]TableLineageRoot, 0)
	affectedOutputs := make(map[string]struct{})
	for _, root := range snapshot.Roots {
		if _, affected := ancestors[root.NodeID]; affected {
			affectedRoots = append(affectedRoots, root)
			affectedOutputs[root.OutputName] = struct{}{}
		}
	}
	recomputed := buildTableColumnDependencyRows(affectedRoots, i.nodes, forward)
	recomputedByOutput := make(map[string]TableColumnDependency, len(recomputed))
	for _, row := range recomputed {
		recomputedByOutput[row.OutputName] = row
	}
	dependencies := make([]TableColumnDependency, 0, len(i.dependencyMatrix))
	for _, oldRow := range i.dependencyMatrix {
		if _, affected := affectedOutputs[oldRow.OutputName]; !affected {
			dependencies = append(dependencies, cloneTableColumnDependency(oldRow))
			continue
		}
		row, ok := recomputedByOutput[oldRow.OutputName]
		if !ok {
			dependencies = snapshot.DependencyMatrix()
			break
		}
		dependencies = append(dependencies, cloneTableColumnDependency(row))
	}

	topological := i.topological
	topologicalRanks := i.topologicalRanks
	// canReuseTableLineageTopologicalOrder keeps the immutable prior order when
	// every added edge already points forward in it. Edge removals leave the
	// prior order valid but no longer what a Kahn sweep of the patched graph
	// emits, so any removal falls back to the canonical rebuild; callers compare
	// the incremental order against that rebuild.
	if len(changes.RemovedEdges) > 0 || !canReuseTableLineageTopologicalOrder(i.topologicalRanks, changes.AddedEdges, i.positions) {
		topological = buildTableLineageTopologicalOrder(snapshot.Nodes, forward, i.positions)
		topologicalRanks = buildTableLineageTopologicalRanks(topological, len(snapshot.Nodes))
	}
	next := &TableLineageGraphIndex{
		graph: snapshot, nodes: i.nodes, forward: forward, reverse: reverse,
		roots: i.roots, positions: i.positions, topological: topological, topologicalRanks: topologicalRanks,
		terminalPositions: i.terminalPositions, dependencyMatrix: dependencies,
		outputRefs: buildTableLineageOutputReferences(snapshot.Roots, forward),
		stableSlots: cloneLineageStableSlots(i.stableSlots), slotIDs: append([]string(nil), i.slotIDs...),
		slotToDense: append([]int(nil), i.slotToDense...), denseToSlot: append([]int(nil), i.denseToSlot...),
		initialized: true,
	}
	rebuildLineageStableSlotAdjacency(next)
	return next
}

// canonicalTopology replaces the reuse-oriented topological order with the one
// a full Kahn sweep of the same snapshot emits. A composed patch (node deletion
// then edge delta) starts from an order filtered out of the previous graph, so
// it stays valid but no longer matches what NewTableLineageGraphIndex produces
// for the final graph; callers diff the incremental index against that rebuild.
func (i *TableLineageGraphIndex) canonicalTopology() *TableLineageGraphIndex {
	order := buildTableLineageTopologicalOrder(i.graph.Nodes, i.forward, i.positions)
	ranks := buildTableLineageTopologicalRanks(order, len(i.graph.Nodes))
	if reflect.DeepEqual(order, i.topological) {
		return i
	}
	next := *i
	next.topological = order
	next.topologicalRanks = ranks
	return &next
}

// applyLineageEdgeBucketChanges scans and allocates one adjacency bucket once,
// regardless of how many edges in that bucket are removed or added.
func applyLineageEdgeBucketChanges(existing []ColumnLineageGraphEdge, removed map[string]struct{}, added []ColumnLineageGraphEdge) []ColumnLineageGraphEdge {
	result := make([]ColumnLineageGraphEdge, 0, len(existing)+len(added))
	for _, edge := range existing {
		if _, drop := removed[tableLineageEdgeKey(edge)]; drop {
			continue
		}
		result = append(result, edge)
	}
	for _, edge := range added {
		result = append(result, cloneColumnLineageGraphEdge(edge))
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// canReuseTableLineageTopologicalOrder keeps the immutable prior order when
// every added edge already points forward in that order. Edge removals cannot
// invalidate a topological order; an insertion that points backward falls back
// to a full Kahn rebuild. This avoids O(V+E) sorting for order-preserving edits.
func canReuseTableLineageTopologicalOrder(ranks []int, added []ColumnLineageGraphEdge, positions map[string]int) bool {
	for _, edge := range added {
		from, fromOK := positions[edge.From]
		to, toOK := positions[edge.To]
		if !fromOK || !toOK || from >= len(ranks) || to >= len(ranks) || ranks[from] >= ranks[to] {
			return false
		}
	}
	return len(ranks) == len(positions)
}

// repairTableLineageTopologicalOrder incrementally repairs only the rank
// interval affected by backward-pointing insertions. It preserves relative
// order within the backward, unaffected, and forward partitions. A false result
// asks the caller to use the full Kahn rebuild as a conservative fallback.
func repairTableLineageTopologicalOrder(
	order, ranks []int,
	added []ColumnLineageGraphEdge,
	nodes []ColumnLineageGraphNode,
	forward, reverse map[string][]ColumnLineageGraphEdge,
	positions map[string]int,
) ([]int, []int, bool) {
	if len(order) != len(ranks) || len(order) != len(positions) || len(nodes) != len(order) {
		return nil, nil, false
	}

	// All scratch state is allocated once per batch. Epoch-mark arrays replace
	// per-edge hash sets, and the traversal/reorder buffers are reused across
	// edges. The returned topology owns private copies; the input snapshot is
	// never mutated.
	updatedOrder := append([]int(nil), order...)
	updatedRanks := append([]int(nil), ranks...)
	forwardMarks := make([]int, len(nodes))
	backwardMarks := make([]int, len(nodes))
	queue := make([]int, 0, len(nodes))
	reordered := make([]int, 0, len(nodes))
	epoch := 0

	for _, edge := range added {
		from, fromOK := positions[edge.From]
		to, toOK := positions[edge.To]
		if !fromOK || !toOK ||
			from < 0 || to < 0 ||
			from >= len(updatedRanks) || to >= len(updatedRanks) {
			return nil, nil, false
		}
		if updatedRanks[from] < 0 || updatedRanks[to] < 0 ||
			updatedRanks[from] >= len(updatedOrder) || updatedRanks[to] >= len(updatedOrder) {
			return nil, nil, false
		}
		if updatedRanks[from] < updatedRanks[to] {
			continue
		}

		epoch++
		lower, upper := updatedRanks[to], updatedRanks[from]

		queue = queue[:0]
		queue = append(queue, to)
		forwardMarks[to] = epoch
		for head := 0; head < len(queue); head++ {
			current := queue[head]
			for _, nextEdge := range forward[nodes[current].ID] {
				next, ok := positions[nextEdge.To]
				if !ok || updatedRanks[next] < lower || updatedRanks[next] > upper || forwardMarks[next] == epoch {
					continue
				}
				forwardMarks[next] = epoch
				queue = append(queue, next)
			}
		}

		queue = queue[:0]
		queue = append(queue, from)
		backwardMarks[from] = epoch
		if forwardMarks[from] == epoch {
			return nil, nil, false
		}
		for head := 0; head < len(queue); head++ {
			current := queue[head]
			for _, previousEdge := range reverse[nodes[current].ID] {
				previous, ok := positions[previousEdge.From]
				if !ok || updatedRanks[previous] < lower || updatedRanks[previous] > upper || backwardMarks[previous] == epoch {
					continue
				}
				if forwardMarks[previous] == epoch {
					return nil, nil, false
				}
				backwardMarks[previous] = epoch
				queue = append(queue, previous)
			}
		}


		reordered = reordered[:0]
		for _, node := range updatedOrder[lower : upper+1] {
			if backwardMarks[node] == epoch {
				reordered = append(reordered, node)
			}
		}
		for _, node := range updatedOrder[lower : upper+1] {
			if backwardMarks[node] == epoch || forwardMarks[node] == epoch {
				continue
			}
			reordered = append(reordered, node)
		}
		for _, node := range updatedOrder[lower : upper+1] {
			if forwardMarks[node] == epoch {
				reordered = append(reordered, node)
			}
		}
		if len(reordered) != upper-lower+1 {
			return nil, nil, false
		}
		copy(updatedOrder[lower:upper+1], reordered)
		for rank, node := range reordered {
			updatedRanks[node] = lower + rank
		}
	}
	return updatedOrder, updatedRanks, true
}

// buildTableLineageTopologicalRanks stores each node's position in the
// topological order, indexed by the stable node position used by adjacency.
func buildTableLineageTopologicalRanks(order []int, nodeCount int) []int {
	ranks := make([]int, nodeCount)
	for rank, nodePosition := range order {
		if nodePosition >= 0 && nodePosition < nodeCount {
			ranks[nodePosition] = rank
		}
	}
	return ranks
}

func buildTableLineageTopologicalOrder(nodes []ColumnLineageGraphNode, forward map[string][]ColumnLineageGraphEdge, positions map[string]int) []int {
	indegree := make([]int, len(nodes))
	for _, edges := range forward {
		for _, edge := range edges {
			if target, ok := positions[edge.To]; ok {
				indegree[target]++
			}
		}
	}
	queue := make([]int, 0, len(nodes))
	for position, degree := range indegree {
		if degree == 0 {
			queue = append(queue, position)
		}
	}
	order := make([]int, 0, len(nodes))
	for head := 0; head < len(queue); head++ {
		position := queue[head]
		order = append(order, position)
		for _, edge := range forward[nodes[position].ID] {
			next, ok := positions[edge.To]
			if !ok {
				continue
			}
			indegree[next]--
			if indegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	return order
}

// reindexRemovedNodes applies an arbitrary node deletion with copy-on-write
// adjacency buckets. Removing vertices cannot invalidate the relative order of
// surviving vertices in an existing topological order, so that order is
// filtered and remapped instead of being recomputed. Dependency summaries are
// rebuilt because every root that reached a removed vertex may have changed.
func (i *TableLineageGraphIndex) reindexRemovedNodes(graph TableLineageGraph, removedIDs []string) (*TableLineageGraphIndex, error) {
	snapshot := cloneTableLineageGraph(graph)
	removed := make(map[string]struct{}, len(removedIDs))
	for _, id := range removedIDs { removed[id] = struct{}{} }

	nodes := make(map[string]ColumnLineageGraphNode, len(snapshot.Nodes))
	positions := make(map[string]int, len(snapshot.Nodes))
	for position, node := range snapshot.Nodes {
		nodes[node.ID] = node
		positions[node.ID] = position
	}

	forward := make(map[string][]ColumnLineageGraphEdge, len(i.forward))
	for id, edges := range i.forward {
		if _, drop := removed[id]; drop { continue }
		changed := false
		for _, edge := range edges {
			if _, drop := removed[edge.To]; drop { changed = true; break }
		}
		if !changed {
			forward[id] = edges
			continue
		}
		filtered := make([]ColumnLineageGraphEdge, 0, len(edges))
		for _, edge := range edges {
			if _, drop := removed[edge.To]; !drop { filtered = append(filtered, edge) }
		}
		if len(filtered) > 0 { forward[id] = filtered }
	}

	reverse := make(map[string][]ColumnLineageGraphEdge, len(i.reverse))
	for id, edges := range i.reverse {
		if _, drop := removed[id]; drop { continue }
		changed := false
		for _, edge := range edges {
			if _, drop := removed[edge.From]; drop { changed = true; break }
		}
		if !changed {
			reverse[id] = edges
			continue
		}
		filtered := make([]ColumnLineageGraphEdge, 0, len(edges))
		for _, edge := range edges {
			if _, drop := removed[edge.From]; !drop { filtered = append(filtered, edge) }
		}
		if len(filtered) > 0 { reverse[id] = filtered }
	}

	topological := buildTableLineageTopologicalOrder(snapshot.Nodes, forward, positions)
	ranks := buildTableLineageTopologicalRanks(topological, len(snapshot.Nodes))
	terminalPositions := make([]int, 0)
	for position, node := range snapshot.Nodes {
		if node.Terminal { terminalPositions = append(terminalPositions, position) }
	}
	roots := make(map[string]string, len(snapshot.Roots))
	for _, root := range snapshot.Roots { roots[root.OutputName] = root.NodeID }

	// Only roots whose paths pass through a deleted node can have changed
	// dependency rows. Walk the old reverse adjacency to identify those roots,
	// then recompute only their rows against the new copy-on-write adjacency.
	ancestors := make(map[string]struct{}, len(removed))
	queue := make([]string, 0, len(removed))
	for id := range removed { ancestors[id] = struct{}{}; queue = append(queue, id) }
	for head := 0; head < len(queue); head++ {
		for _, edge := range i.reverse[queue[head]] {
			if _, seen := ancestors[edge.From]; seen { continue }
			ancestors[edge.From] = struct{}{}
			queue = append(queue, edge.From)
		}
	}
	affectedRoots := make([]TableLineageRoot, 0)
	affectedOutputs := make(map[string]struct{})
	for _, root := range snapshot.Roots {
		if _, affected := ancestors[root.NodeID]; affected {
			affectedRoots = append(affectedRoots, root)
			affectedOutputs[root.OutputName] = struct{}{}
		}
	}
	recomputed := buildTableColumnDependencyRows(affectedRoots, nodes, forward)
	recomputedByOutput := make(map[string]TableColumnDependency, len(recomputed))
	for _, row := range recomputed { recomputedByOutput[row.OutputName] = row }
	oldByOutput := make(map[string]TableColumnDependency, len(i.dependencyMatrix))
	for _, row := range i.dependencyMatrix { oldByOutput[row.OutputName] = row }
	dependencies := make([]TableColumnDependency, 0, len(snapshot.Roots))
	for _, root := range snapshot.Roots {
		if _, affected := affectedOutputs[root.OutputName]; affected {
			row, ok := recomputedByOutput[root.OutputName]
			if !ok { return nil, fmt.Errorf("missing recomputed dependency row for output %q", root.OutputName) }
			dependencies = append(dependencies, cloneTableColumnDependency(row))
			continue
		}
		if row, ok := oldByOutput[root.OutputName]; ok {
			dependencies = append(dependencies, cloneTableColumnDependency(row))
			continue
		}
		// Defensive recovery for snapshots created before dependency rows were
		// populated consistently: compute the missing row rather than publish
		// an incomplete dependency matrix.
		missing := buildTableColumnDependencyRows([]TableLineageRoot{root}, nodes, forward)
		if len(missing) != 1 { return nil, fmt.Errorf("missing dependency row for output %q", root.OutputName) }
		dependencies = append(dependencies, cloneTableColumnDependency(missing[0]))
	}

	stableSlots := cloneLineageStableSlots(i.stableSlots)
	slotIDs := append([]string(nil), i.slotIDs...)
	for id := range removed {
		if slot, exists := stableSlots[id]; exists {
			delete(stableSlots, id)
			if slot >= 0 && slot < len(slotIDs) { slotIDs[slot] = "" }
		}
	}
	next := &TableLineageGraphIndex{
		graph: snapshot,
		nodes: nodes,
		forward: forward,
		reverse: reverse,
		roots: roots,
		positions: positions,
		topological: topological,
		topologicalRanks: ranks,
		terminalPositions: terminalPositions,
		dependencyMatrix: dependencies,
		stableSlots: stableSlots,
		slotIDs: slotIDs,
		initialized: true,
	}
	rebuildLineageSlotDenseMaps(next)
	rebuildLineageStableSlotAdjacency(next)
	return next, nil
}

// reindexNodeMetadata reuses connectivity-derived structures from the previous
// immutable version. Node lookup and output dependency summaries are refreshed.
func (i *TableLineageGraphIndex) reindexNodeMetadata(graph TableLineageGraph) *TableLineageGraphIndex {
	snapshot := cloneTableLineageGraph(graph)
	nodes := make(map[string]ColumnLineageGraphNode, len(i.nodes))
	for id, node := range i.nodes { nodes[id] = node }
	for _, node := range snapshot.Nodes { nodes[node.ID] = node }
	terminalPositions := make([]int, 0, len(i.terminalPositions))
	for position, node := range snapshot.Nodes {
		if node.Terminal { terminalPositions = append(terminalPositions, position) }
	}

	// Resolve changed nodes through the precomputed shared-node output
	// reference index. Each changed node lookup is proportional to its affected
	// outputs, avoiding a fresh reverse-graph traversal for every patch.
	outputRefs := i.outputRefs
	if outputRefs == nil {
		outputRefs = buildTableLineageOutputReferences(i.graph.Roots, i.forward)
	}
	affectedOutputs := make(map[string]struct{})
	for _, node := range snapshot.Nodes {
		if previous, ok := i.nodes[node.ID]; ok && !reflect.DeepEqual(previous, node) {
			for _, output := range outputRefs[node.ID] { affectedOutputs[output] = struct{}{} }
		}
	}
	affectedRoots := make([]TableLineageRoot, 0, len(affectedOutputs))
	for _, root := range snapshot.Roots {
		if _, affected := affectedOutputs[root.OutputName]; affected {
			affectedRoots = append(affectedRoots, root)
		}
	}
	recomputed := buildTableColumnDependencyRows(affectedRoots, nodes, i.forward)
	recomputedByOutput := make(map[string]TableColumnDependency, len(recomputed))
	for _, row := range recomputed { recomputedByOutput[row.OutputName] = row }
	dependencies := make([]TableColumnDependency, 0, len(i.dependencyMatrix))
	for _, oldRow := range i.dependencyMatrix {
		if _, affected := affectedOutputs[oldRow.OutputName]; !affected {
			dependencies = append(dependencies, cloneTableColumnDependency(oldRow))
			continue
		}
		row, ok := recomputedByOutput[oldRow.OutputName]
		if !ok {
			// The output no longer participates in a dependency row (its root was
			// dropped by the patch); retain the previous row rather than emitting
			// a partial matrix.
			dependencies = append(dependencies, cloneTableColumnDependency(oldRow))
			continue
		}
		dependencies = append(dependencies, cloneTableColumnDependency(row))
	}
	return &TableLineageGraphIndex{
		graph: snapshot,
		nodes: nodes,
		forward: i.forward,
		reverse: i.reverse,
		roots: i.roots,
		positions: i.positions,
		topological: i.topological,
		topologicalRanks: i.topologicalRanks,
		terminalPositions: terminalPositions,
		dependencyMatrix: dependencies,
		outputRefs: outputRefs,
		stableSlots: cloneLineageStableSlots(i.stableSlots), slotIDs: append([]string(nil), i.slotIDs...),
		slotToDense: append([]int(nil), i.slotToDense...), denseToSlot: append([]int(nil), i.denseToSlot...),
		forwardBySlot: i.forwardBySlot, reverseBySlot: i.reverseBySlot,
		initialized: true,
	}
}

func cloneTableColumnDependency(row TableColumnDependency) TableColumnDependency {
	result := row
	result.SourceColumns = append([]string(nil), row.SourceColumns...)
	if row.SourceReferences != nil {
		result.SourceReferences = make([]TableColumnDependencySource, len(row.SourceReferences))
		for position, source := range row.SourceReferences {
			result.SourceReferences[position] = source
			result.SourceReferences[position].Path = append([]string(nil), source.Path...)
		}
	}
	return result
}

func cloneTableLineageGraph(graph TableLineageGraph) TableLineageGraph {
 result := TableLineageGraph{}
 // Preserve nil versus explicitly empty slices. Graph snapshots are immutable
 // values, and callers may rely on exact snapshot equality for no-op updates.
 if graph.Roots != nil {
  result.Roots = append([]TableLineageRoot{}, graph.Roots...)
 }
 if graph.Nodes != nil {
  result.Nodes = make([]ColumnLineageGraphNode, len(graph.Nodes))
 }
 if graph.Edges != nil {
  result.Edges = make([]ColumnLineageGraphEdge, len(graph.Edges))
 }
 for i,node := range graph.Nodes {
  result.Nodes[i] = node
  if node.SourcePath != nil {
   result.Nodes[i].SourcePath = append([]string{},node.SourcePath...)
  }
 }
 for i,edge := range graph.Edges {
  result.Edges[i] = edge
  if edge.SourcePath != nil {
   result.Edges[i].SourcePath = append([]string{},edge.SourcePath...)
  }
  if edge.References != nil {
   result.Edges[i].References = append([]ColumnDependencyReference{},edge.References...)
  }
 }
 return result
}

// Graph returns a detached copy of the indexed graph.
func (i *TableLineageGraphIndex) Graph() TableLineageGraph {
 if i == nil { return TableLineageGraph{} }
 return cloneTableLineageGraph(i.graph)
}


// StableSlot returns the append-only identity slot assigned to nodeID.
// Slots are lineage-local, survive graph rebuilds and are never reused after
// deletion. The boolean is false for unknown or deleted node IDs.
func (i *TableLineageGraphIndex) StableSlot(nodeID string) (int, bool) {
	if i == nil || !i.initialized { return 0, false }
	slot, ok := i.stableSlots[nodeID]
	return slot, ok
}

// StableSlotCount reports the number of slots ever allocated by this index,
// including tombstones. It is not the number of live graph nodes.
func (i *TableLineageGraphIndex) StableSlotCount() int {
	if i == nil || !i.initialized { return 0 }
	return len(i.slotIDs)
}

// StableSlotIDs returns a detached slot table. Empty strings identify deleted
// slots; callers must not interpret a slot as a dense graph position.
func (i *TableLineageGraphIndex) StableSlotIDs() []string {
	if i == nil || !i.initialized { return nil }
	return append([]string(nil), i.slotIDs...)
}

// cloneLineageStableSlots detaches the identity-to-slot map for a new snapshot.
func cloneLineageGraphEdges(edges []ColumnLineageGraphEdge) []ColumnLineageGraphEdge {
	if len(edges) == 0 { return nil }
	result := make([]ColumnLineageGraphEdge, len(edges))
	for position, edge := range edges { result[position] = cloneColumnLineageGraphEdge(edge) }
	return result
}

func cloneLineageStableSlots(slots map[string]int) map[string]int {
	result := make(map[string]int, len(slots))
	for id, slot := range slots { result[id] = slot }
	return result
}

// inheritStableSlots carries forward identity slots across a conservative
// dense-index rebuild. Deleted slots become tombstones; new identities append.
func (i *TableLineageGraphIndex) inheritStableSlots(next *TableLineageGraphIndex, graph TableLineageGraph) {
	next.stableSlots = cloneLineageStableSlots(i.stableSlots)
	next.slotIDs = append([]string(nil), i.slotIDs...)
	live := make(map[string]struct{}, len(graph.Nodes))
	for _, node := range graph.Nodes { live[node.ID] = struct{}{} }
	for id, slot := range next.stableSlots {
		if _, exists := live[id]; !exists {
			delete(next.stableSlots, id)
			next.slotIDs[slot] = ""
		}
	}
	for _, node := range graph.Nodes {
		if _, exists := next.stableSlots[node.ID]; exists { continue }
		next.stableSlots[node.ID] = len(next.slotIDs)
		next.slotIDs = append(next.slotIDs, node.ID)
	}
	rebuildLineageSlotDenseMaps(next)
	rebuildLineageStableSlotAdjacency(next)
}


func rebuildLineageSlotDenseMaps(index *TableLineageGraphIndex) {
	index.slotToDense = make([]int, len(index.slotIDs))
	for slot := range index.slotToDense { index.slotToDense[slot] = -1 }
	index.denseToSlot = make([]int, len(index.graph.Nodes))
	for dense, node := range index.graph.Nodes {
		slot, ok := index.stableSlots[node.ID]
		if !ok || slot < 0 || slot >= len(index.slotIDs) { continue }
		index.slotToDense[slot] = dense
		index.denseToSlot[dense] = slot
	}
}

func rebuildLineageStableSlotAdjacency(index *TableLineageGraphIndex) {
	index.forwardBySlot = make(map[int][]ColumnLineageGraphEdge, len(index.forward))
	index.reverseBySlot = make(map[int][]ColumnLineageGraphEdge, len(index.reverse))
	for nodeID, edges := range index.forward {
		slot, ok := index.stableSlots[nodeID]
		if ok { index.forwardBySlot[slot] = edges }
	}
	for nodeID, edges := range index.reverse {
		slot, ok := index.stableSlots[nodeID]
		if ok { index.reverseBySlot[slot] = edges }
	}
}

// ForwardEdgesBySlot returns detached outgoing edges for a stable node slot.
func (i *TableLineageGraphIndex) ForwardEdgesBySlot(slot int) ([]ColumnLineageGraphEdge, bool) {
	if i == nil || !i.initialized || slot < 0 || slot >= len(i.slotIDs) || i.slotIDs[slot] == "" { return nil, false }
	return cloneLineageGraphEdges(i.forwardBySlot[slot]), true
}

// ReverseEdgesBySlot returns detached incoming edges for a stable node slot.
func (i *TableLineageGraphIndex) ReverseEdgesBySlot(slot int) ([]ColumnLineageGraphEdge, bool) {
	if i == nil || !i.initialized || slot < 0 || slot >= len(i.slotIDs) || i.slotIDs[slot] == "" { return nil, false }
	return cloneLineageGraphEdges(i.reverseBySlot[slot]), true
}

// ValidateStableSlotAdjacency verifies that stable-slot buckets match the
// canonical node-ID adjacency indexes for every live node.
func (i *TableLineageGraphIndex) ValidateStableSlotAdjacency() error {
	if err := i.ValidateStableSlotMappings(); err != nil { return err }
	if len(i.forwardBySlot) != len(i.forward) || len(i.reverseBySlot) != len(i.reverse) {
		return fmt.Errorf("stable-slot adjacency dimensions do not match canonical adjacency")
	}
	for nodeID, edges := range i.forward {
		slot, ok := i.stableSlots[nodeID]
		if !ok || !reflect.DeepEqual(i.forwardBySlot[slot], edges) {
			return fmt.Errorf("stable-slot forward adjacency mismatch for node %q", nodeID)
		}
	}
	for nodeID, edges := range i.reverse {
		slot, ok := i.stableSlots[nodeID]
		if !ok || !reflect.DeepEqual(i.reverseBySlot[slot], edges) {
			return fmt.Errorf("stable-slot reverse adjacency mismatch for node %q", nodeID)
		}
	}
	return nil
}

func (i *TableLineageGraphIndex) DensePositionForSlot(slot int) (int, bool) {
	if i == nil || !i.initialized || slot < 0 || slot >= len(i.slotToDense) { return 0, false }
	dense := i.slotToDense[slot]
	return dense, dense >= 0 && dense < len(i.graph.Nodes)
}
func (i *TableLineageGraphIndex) StableSlotForDensePosition(dense int) (int, bool) {
	if i == nil || !i.initialized || dense < 0 || dense >= len(i.denseToSlot) { return 0, false }
	slot := i.denseToSlot[dense]
	return slot, slot >= 0 && slot < len(i.slotIDs) && i.slotIDs[slot] != ""
}
func (i *TableLineageGraphIndex) SlotToDense() []int {
	if i == nil || !i.initialized { return nil }
	return append([]int(nil), i.slotToDense...)
}
func (i *TableLineageGraphIndex) DenseToSlot() []int {
	if i == nil || !i.initialized { return nil }
	return append([]int(nil), i.denseToSlot...)
}
func (i *TableLineageGraphIndex) ValidateStableSlotMappings() error {
	if i == nil || !i.initialized { return fmt.Errorf("lineage index is not initialized") }
	if len(i.slotToDense) != len(i.slotIDs) || len(i.denseToSlot) != len(i.graph.Nodes) {
		return fmt.Errorf("stable slot mapping dimensions do not match graph snapshot")
	}
	seen := make(map[int]struct{}, len(i.graph.Nodes))
	for dense, node := range i.graph.Nodes {
		slot := i.denseToSlot[dense]
		if slot < 0 || slot >= len(i.slotIDs) || i.slotIDs[slot] != node.ID {
			return fmt.Errorf("dense position %d has invalid stable slot %d", dense, slot)
		}
		if mapped := i.slotToDense[slot]; mapped != dense {
			return fmt.Errorf("stable slot %d maps to dense position %d, want %d", slot, mapped, dense)
		}
		if _, duplicate := seen[slot]; duplicate { return fmt.Errorf("stable slot %d is mapped more than once", slot) }
		seen[slot] = struct{}{}
	}
	for slot, dense := range i.slotToDense {
		if dense == -1 {
			if i.slotIDs[slot] != "" { return fmt.Errorf("live slot %d has no dense position", slot) }
			continue
		}
		if dense < 0 || dense >= len(i.denseToSlot) || i.denseToSlot[dense] != slot {
			return fmt.Errorf("stable slot %d has invalid reverse mapping %d", slot, dense)
		}
	}
	return nil
}

// Node returns a detached node by its stable graph ID.
func (i *TableLineageGraphIndex) Node(id string) (ColumnLineageGraphNode,bool) {
 if i == nil { return ColumnLineageGraphNode{},false }
 node,ok := i.nodes[id]
 if !ok { return ColumnLineageGraphNode{},false }
 node.SourcePath = append([]string(nil),node.SourcePath...)
 return node,true
}

// lineageBFSResult is the shared scratch result for unweighted graph walks.
// walkLineageStates is the shared BFS kernel for queries whose state identity
// may include more than a graph node (for example, a node plus an interned path).
// The key function defines semantic de-duplication; payloads remain query-owned.
type lineageTraversalState[T any] struct {
	position int
	payload T
}

// Dense visited storage is worthwhile for broad traversals of large graphs.
// For small graphs or tight state budgets, a map avoids clearing and allocating
// a full graph-sized bitmap for a query that can visit only a small subset.
const lineageDenseVisitedMinNodes = 256
const lineageDenseVisitedMinCoverage = 8
const lineageWorkspaceMaxQueueCapacity = 65536
const lineageWorkspaceMaxDenseCapacity = 1 << 20

var lineageIndexWorkspacePool = sync.Pool{
	New: func() any {
		return &lineageTraversalWorkspace[int, int]{}
	},
}

func shouldUseDenseLineageVisited(nodeCount, maxStates int) bool {
	if nodeCount < lineageDenseVisitedMinNodes || maxStates < 1 {
		return false
	}
	return maxStates >= (nodeCount+lineageDenseVisitedMinCoverage-1)/lineageDenseVisitedMinCoverage
}

type lineageTraversalWorkspace[T any, K comparable] struct {
	queue           []lineageTraversalState[T]
	visited         map[K]struct{}
	denseVisited    []uint32
	denseGeneration uint32
	denseStateCount  int
	visitedCount     int
	maxVisitedCount  int
}

func (w *lineageTraversalWorkspace[T, K]) reset(maxStates int) {
	// Payload is generic and may retain large object graphs. Clear the live
	// queue before reusing its backing array so completed queries release them.
	clear(w.queue)
	if cap(w.queue) == 0 {
		w.queue = make([]lineageTraversalState[T], 0, min(maxStates, 256))
	} else {
		w.queue = w.queue[:0]
	}
	w.visitedCount = 0
	w.maxVisitedCount = 0
	if w.denseStateCount > 0 {
		if cap(w.denseVisited) < w.denseStateCount {
			w.denseVisited = make([]uint32, w.denseStateCount)
		} else {
			w.denseVisited = w.denseVisited[:w.denseStateCount]
		}
		w.advanceDenseGeneration()
		clear(w.visited)
		w.visited = nil
		return
	}
	w.denseStateCount = 0
	w.advanceDenseGeneration()
	if w.visited == nil {
		w.visited = make(map[K]struct{}, min(maxStates, 256))
	} else {
		clear(w.visited)
	}
}

func (w *lineageTraversalWorkspace[T, K]) advanceDenseGeneration() {
	w.denseGeneration++
	if w.denseGeneration == 0 {
		clear(w.denseVisited)
		w.denseGeneration = 1
	}
}

func (w *lineageTraversalWorkspace[T, K]) hasVisited(position int, key K) bool {
	if w.denseStateCount > 0 {
		return position >= 0 && position < len(w.denseVisited) && w.denseVisited[position] == w.denseGeneration
	}
	_, exists := w.visited[key]
	return exists
}

func (w *lineageTraversalWorkspace[T, K]) markVisited(position int, key K) {
	if w.denseStateCount > 0 {
		w.denseVisited[position] = w.denseGeneration
	} else {
		w.visited[key] = struct{}{}
	}
	w.visitedCount++
	if w.visitedCount > w.maxVisitedCount {
		w.maxVisitedCount = w.visitedCount
	}
}

type lineageStateEnqueuer[T any, K comparable] struct {
	ctx context.Context
	maxStates int
	stateKey func(int, T) K
	workspace *lineageTraversalWorkspace[T, K]
}

func (e *lineageStateEnqueuer[T, K]) enqueue(position int, payload T) error {
	if err := e.ctx.Err(); err != nil { return err }
	key := e.stateKey(position, payload)
	if e.workspace.hasVisited(position, key) { return nil }
	if e.workspace.visitedCount >= e.maxStates { return fmt.Errorf("lineage traversal exceeded maximum states (%d)", e.maxStates) }
	e.workspace.markVisited(position, key)
	e.workspace.queue = append(e.workspace.queue, lineageTraversalState[T]{position: position, payload: payload})
	return nil
}

// walkLineageStates is the shared BFS kernel for queries whose state identity
// may include more than a graph node (for example, a node plus an interned path).
// The key function defines semantic de-duplication; payloads remain query-owned.
// A caller may reuse workspace across roots in one query invocation.
func walkLineageStates[T any, K comparable](
	ctx context.Context,
	startPosition int,
	startPayload T,
	maxStates int,
	stateKey func(int, T) K,
	visit func(int, T) error,
	expand func(int, T, *lineageStateEnqueuer[T, K]) error,
	workspace *lineageTraversalWorkspace[T, K],
) error {
	if ctx == nil { return fmt.Errorf("lineage traversal context is nil") }
	if err := ctx.Err(); err != nil { return err }
	if maxStates < 1 { return fmt.Errorf("lineage traversal maximum states must be positive") }
	if workspace == nil { workspace = &lineageTraversalWorkspace[T, K]{} }
	workspace.reset(maxStates)
	// A workspace may be reused across many roots. Clear every queued payload
	// on all exit paths while retaining the backing array for the next root.
	defer func() {
		clear(workspace.queue)
		workspace.queue = workspace.queue[:0]
		clear(workspace.visited)
		workspace.advanceDenseGeneration()
		workspace.visitedCount = 0
	}()
	workspace.queue = append(workspace.queue, lineageTraversalState[T]{position: startPosition, payload: startPayload})
	workspace.markVisited(startPosition, stateKey(startPosition, startPayload))
	enqueuer := lineageStateEnqueuer[T, K]{ctx: ctx, maxStates: maxStates, stateKey: stateKey, workspace: workspace}
	for head := 0; head < len(workspace.queue); head++ {
		if err := ctx.Err(); err != nil { return err }
		current := workspace.queue[head]
		if visit != nil { if err := visit(current.position, current.payload); err != nil { return err } }
		if expand != nil { if err := expand(current.position, current.payload, &enqueuer); err != nil { return err } }
	}
	return nil
}

type lineageBFSResult struct {
	order    []int
	previous []int
}

// LineageTraversalOptions bounds indexed graph traversal. Zero limits are unlimited.
type LineageTraversalOptions struct {
	MaxDepth       int
	MaxStates      int
	TrackPrevious  bool
}

func validateLineageTraversal(ctx context.Context, options LineageTraversalOptions) error {
	if ctx == nil { return fmt.Errorf("lineage traversal context is nil") }
	if err := ctx.Err(); err != nil { return err }
	if options.MaxDepth < 0 || options.MaxStates < 0 { return fmt.Errorf("lineage traversal limits cannot be negative") }
	return nil
}

// breadthFirst performs deterministic, budgeted BFS over the indexed graph.
// The visitor is called when a node is first discovered; false stops the walk.
func (i *TableLineageGraphIndex) breadthFirst(
	ctx context.Context,
	startPosition int,
	reverse bool,
	options LineageTraversalOptions,
	visitor func(currentPosition, nextPosition int) bool,
) (lineageBFSResult, error) {
	maxStates := options.MaxStates
	if maxStates == 0 && i != nil {
		maxStates = len(i.slotIDs)
	}
	workspace := lineageIndexWorkspacePool.Get().(*lineageTraversalWorkspace[int, int])
	workspace.denseStateCount = 0
	if i != nil && shouldUseDenseLineageVisited(len(i.slotIDs), maxStates) {
		workspace.denseStateCount = len(i.slotIDs)
	}
	defer releaseLineageIndexWorkspace(workspace)
	return i.breadthFirstWithWorkspace(ctx, startPosition, reverse, options, visitor, workspace)
}

func releaseLineageIndexWorkspace(workspace *lineageTraversalWorkspace[int, int]) {
	if workspace == nil {
		return
	}
	if cap(workspace.queue) <= lineageWorkspaceMaxQueueCapacity &&
		cap(workspace.denseVisited) <= lineageWorkspaceMaxDenseCapacity &&
		workspace.maxVisitedCount <= lineageWorkspaceMaxQueueCapacity {
		lineageIndexWorkspacePool.Put(workspace)
	}
}

func (i *TableLineageGraphIndex) breadthFirstWithWorkspace(
	ctx context.Context,
	startPosition int,
	reverse bool,
	options LineageTraversalOptions,
	visitor func(currentPosition, nextPosition int) bool,
	workspace *lineageTraversalWorkspace[int, int],
) (lineageBFSResult, error) {
	if err := validateLineageTraversal(ctx, options); err != nil {
		return lineageBFSResult{}, err
	}
	if i == nil || startPosition < 0 || startPosition >= len(i.graph.Nodes) {
		return lineageBFSResult{}, fmt.Errorf("lineage traversal start position %d is out of range", startPosition)
	}
	startSlot, ok := i.StableSlotForDensePosition(startPosition)
	if !ok {
		return lineageBFSResult{}, fmt.Errorf("lineage traversal start position %d has no stable slot", startPosition)
	}
	if workspace == nil {
		return lineageBFSResult{}, fmt.Errorf("lineage traversal workspace must not be nil")
	}

	capacity := len(i.graph.Nodes)
	if options.MaxStates > 0 && options.MaxStates < capacity {
		capacity = options.MaxStates
	}
	if capacity < 1 { capacity = 1 }
	result := lineageBFSResult{order: make([]int, 1, capacity)}
	result.order[0] = startPosition
	if options.TrackPrevious {
		result.previous = make([]int, len(i.graph.Nodes))
		for position := range result.previous { result.previous[position] = -1 }
	}

	maxStates := options.MaxStates
	if maxStates == 0 { maxStates = len(i.slotIDs) }
	stopErr := fmt.Errorf("lineage traversal stopped by visitor")
	err := walkLineageStates(
		ctx,
		startSlot,
		0,
		maxStates,
		func(slot, _ int) int { return slot },
		nil,
		func(currentSlot, depth int, enqueue *lineageStateEnqueuer[int, int]) error {
			currentPosition, live := i.DensePositionForSlot(currentSlot)
			if !live { return fmt.Errorf("lineage traversal reached tombstone slot %d", currentSlot) }
			edges := i.forwardBySlot[currentSlot]
			if reverse { edges = i.reverseBySlot[currentSlot] }
			if options.MaxDepth > 0 && depth >= options.MaxDepth {
				for _, edge := range edges {
					if err := ctx.Err(); err != nil { return err }
					nextID := edge.To
					if reverse { nextID = edge.From }
					nextSlot, exists := i.stableSlots[nextID]
					if !exists { continue }
					if !workspace.hasVisited(nextSlot, nextSlot) {
						return fmt.Errorf("lineage traversal exceeded maximum depth (%d)", options.MaxDepth)
					}
				}
				return nil
			}
			for _, edge := range edges {
				if err := ctx.Err(); err != nil { return err }
				nextID := edge.To
				if reverse { nextID = edge.From }
				nextSlot, exists := i.stableSlots[nextID]
				if !exists || workspace.hasVisited(nextSlot, nextSlot) { continue }
				nextPosition, live := i.DensePositionForSlot(nextSlot)
				if !live { return fmt.Errorf("lineage adjacency points to inactive stable slot %d", nextSlot) }
				if err := enqueue.enqueue(nextSlot, depth+1); err != nil { return err }
				result.order = append(result.order, nextPosition)
				if options.TrackPrevious { result.previous[nextPosition] = currentPosition }
				if visitor != nil && !visitor(currentPosition, nextPosition) { return stopErr }
			}
			return nil
		},
		workspace,
	)
	if err == stopErr { return result, nil }
	if err != nil { return lineageBFSResult{}, err }
	return result, nil
}

func (i *TableLineageGraphIndex) traverseWithContext(ctx context.Context, start string, reverse bool, options LineageTraversalOptions) ([]ColumnLineageGraphNode, error) {
	if i == nil { return nil, nil }
	if err := validateLineageTraversal(ctx, options); err != nil { return nil, err }
	startPosition, ok := i.positions[start]
	if !ok {
		if ctx == nil { return nil, fmt.Errorf("lineage traversal context is nil") }
		if err := ctx.Err(); err != nil { return nil, err }
		return nil, nil
	}
	walk, err := i.breadthFirst(ctx, startPosition, reverse, options, nil)
	if err != nil { return nil, err }
	visited := make([]bool, len(i.graph.Nodes))
	for _, position := range walk.order { visited[position] = true }
	result := make([]ColumnLineageGraphNode, 0, len(walk.order)-1)
	for position, node := range i.graph.Nodes {
		if visited[position] && position != startPosition {
			copyNode := node
			copyNode.SourcePath = append([]string(nil), node.SourcePath...)
			result = append(result, copyNode)
		}
	}
	return result, nil
}

func (i *TableLineageGraphIndex) traverse(start string, reverse bool) []ColumnLineageGraphNode {
	result, _ := i.traverseWithContext(context.Background(), start, reverse, LineageTraversalOptions{})
	return result
}

// Upstream returns transitive input dependencies in graph node order.
func (i *TableLineageGraphIndex) Upstream(nodeID string) []ColumnLineageGraphNode {
 return i.traverse(nodeID,false)
}

// UpstreamWithContext returns transitive input dependencies with optional traversal limits.
func (i *TableLineageGraphIndex) UpstreamWithContext(ctx context.Context, nodeID string, options LineageTraversalOptions) ([]ColumnLineageGraphNode, error) {
	return i.traverseWithContext(ctx, nodeID, false, options)
}

// Downstream returns transitive outputs in graph node order.
func (i *TableLineageGraphIndex) Downstream(nodeID string) []ColumnLineageGraphNode {
 return i.traverse(nodeID,true)
}

// DownstreamWithContext returns transitive outputs with optional traversal limits.
func (i *TableLineageGraphIndex) DownstreamWithContext(ctx context.Context, nodeID string, options LineageTraversalOptions) ([]ColumnLineageGraphNode, error) {
	return i.traverseWithContext(ctx, nodeID, true, options)
}

// traverseManyWithContext computes the union of reachability from multiple
// roots. Each root receives the caller's traversal budget; one scratch workspace
// is reused sequentially for all roots in this batch.
func (i *TableLineageGraphIndex) traverseManyWithContext(
	ctx context.Context,
	nodeIDs []string,
	reverse bool,
	options LineageTraversalOptions,
) ([]ColumnLineageGraphNode, error) {
	if i == nil {
		return nil, fmt.Errorf("cannot traverse a nil lineage graph index")
	}
	if err := validateLineageTraversal(ctx, options); err != nil {
		return nil, err
	}
	starts := make([]int, 0, len(nodeIDs))
	startSet := make(map[int]struct{}, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		position, exists := i.positions[nodeID]
		if !exists {
			continue
		}
		if _, duplicate := startSet[position]; duplicate {
			continue
		}
		startSet[position] = struct{}{}
		starts = append(starts, position)
	}
	if len(starts) == 0 {
		return []ColumnLineageGraphNode{}, nil
	}

	maxStates := options.MaxStates
	if maxStates == 0 {
		maxStates = len(i.slotIDs)
	}
	workspace := lineageIndexWorkspacePool.Get().(*lineageTraversalWorkspace[int, int])
	workspace.denseStateCount = 0
	if shouldUseDenseLineageVisited(len(i.slotIDs), maxStates) {
		workspace.denseStateCount = len(i.slotIDs)
	}
	defer releaseLineageIndexWorkspace(workspace)

	reachable := make([]bool, len(i.graph.Nodes))
	for _, start := range starts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		walk, err := i.breadthFirstWithWorkspace(ctx, start, reverse, options, nil, workspace)
		if err != nil {
			return nil, err
		}
		for _, position := range walk.order {
			if _, isStart := startSet[position]; isStart {
				continue
			}
			reachable[position] = true
		}
	}
	result := make([]ColumnLineageGraphNode, 0)
	for position, node := range i.graph.Nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !reachable[position] {
			continue
		}
		copyNode := node
		copyNode.SourcePath = append([]string(nil), node.SourcePath...)
		result = append(result, copyNode)
	}
	return result, nil
}

// UpstreamMany returns the union of dependencies reachable from multiple
// starting nodes. All starting nodes are excluded from the result.
func (i *TableLineageGraphIndex) UpstreamMany(nodeIDs []string) []ColumnLineageGraphNode {
	result, _ := i.UpstreamManyWithContext(context.Background(), nodeIDs, LineageTraversalOptions{})
	return result
}

// UpstreamManyWithContext returns the union of upstream dependencies while
// reusing one traversal workspace for the entire batch. MaxStates and MaxDepth
// apply independently to each starting node.
func (i *TableLineageGraphIndex) UpstreamManyWithContext(ctx context.Context, nodeIDs []string, options LineageTraversalOptions) ([]ColumnLineageGraphNode, error) {
	return i.traverseManyWithContext(ctx, nodeIDs, false, options)
}

// DownstreamMany returns the union of outputs reachable from multiple starting
// nodes. All starting nodes are excluded from the result.
func (i *TableLineageGraphIndex) DownstreamMany(nodeIDs []string) []ColumnLineageGraphNode {
	result, _ := i.DownstreamManyWithContext(context.Background(), nodeIDs, LineageTraversalOptions{})
	return result
}

// DownstreamManyWithContext returns the union of downstream outputs while
// reusing one traversal workspace for the entire batch. MaxStates and MaxDepth
// apply independently to each starting node.
func (i *TableLineageGraphIndex) DownstreamManyWithContext(ctx context.Context, nodeIDs []string, options LineageTraversalOptions) ([]ColumnLineageGraphNode, error) {
	return i.traverseManyWithContext(ctx, nodeIDs, true, options)
}

// LineageMultiSourceResult describes nodes reached by a simultaneous multi-source BFS.
// SourceByNode records the first (nearest) start that reached each returned node;
// ties follow the caller's start order and the graph's adjacency order.
// DepthByNode records the shortest distance from that selected start.
type LineageMultiSourceResult struct {
	Nodes        []ColumnLineageGraphNode
	SourceByNode map[string]string
	DepthByNode  map[string]int
	// PreviousByNode records the predecessor on the selected shortest path.
	// Seed nodes are omitted from this map and terminate reconstructed paths.
	PreviousByNode map[string]string
}

// traverseMultiSourceWithContext performs one simultaneous BFS seeded by all
// distinct valid starts. MaxStates is a global unique-node budget for the batch.
func (i *TableLineageGraphIndex) traverseMultiSourceWithContext(
	ctx context.Context,
	nodeIDs []string,
	reverse bool,
	options LineageTraversalOptions,
) (LineageMultiSourceResult, error) {
	if i == nil {
		return LineageMultiSourceResult{}, fmt.Errorf("cannot traverse a nil lineage graph index")
	}
	if err := validateLineageTraversal(ctx, options); err != nil {
		return LineageMultiSourceResult{}, err
	}
	startSlots := make([]int, 0, len(nodeIDs))
	startPositions := make(map[int]struct{}, len(nodeIDs))
	startSlotSet := make(map[int]struct{}, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		if err := ctx.Err(); err != nil { return LineageMultiSourceResult{}, err }
		position, exists := i.positions[nodeID]
		if !exists { continue }
		slot, ok := i.StableSlotForDensePosition(position)
		if !ok { return LineageMultiSourceResult{}, fmt.Errorf("multi-source start node %q has no stable slot", nodeID) }
		if _, duplicate := startSlotSet[slot]; duplicate { continue }
		startSlotSet[slot] = struct{}{}
		startPositions[position] = struct{}{}
		startSlots = append(startSlots, slot)
	}
	if len(startSlots) == 0 {
		return LineageMultiSourceResult{
			Nodes: []ColumnLineageGraphNode{},
			SourceByNode: map[string]string{},
			DepthByNode: map[string]int{},
		}, nil
	}

	maxStates := options.MaxStates
	if maxStates == 0 { maxStates = len(i.slotIDs) }
	workspace := lineageIndexWorkspacePool.Get().(*lineageTraversalWorkspace[int, int])
	workspace.denseStateCount = 0
	if shouldUseDenseLineageVisited(len(i.slotIDs), maxStates) {
		workspace.denseStateCount = len(i.slotIDs)
	}
	defer releaseLineageIndexWorkspace(workspace)
	workspace.reset(maxStates)
	defer func() {
		clear(workspace.queue)
		workspace.queue = workspace.queue[:0]
		clear(workspace.visited)
		workspace.advanceDenseGeneration()
		workspace.visitedCount = 0
	}()

	if len(startSlots) > maxStates {
		return LineageMultiSourceResult{}, fmt.Errorf("lineage traversal exceeded maximum states (%d)", maxStates)
	}
	depths := make([]int, len(i.graph.Nodes))
	sources := make([]int, len(i.graph.Nodes))
	previous := make([]int, len(i.graph.Nodes))
	for position := range depths {
		depths[position] = -1
		sources[position] = -1
		previous[position] = -1
	}
	for _, slot := range startSlots {
		position, live := i.DensePositionForSlot(slot)
		if !live { return LineageMultiSourceResult{}, fmt.Errorf("multi-source start slot %d is inactive", slot) }
		workspace.markVisited(slot, slot)
		workspace.queue = append(workspace.queue, lineageTraversalState[int]{position: slot, payload: 0})
		depths[position] = 0
		sources[position] = position
	}

	for head := 0; head < len(workspace.queue); head++ {
		if err := ctx.Err(); err != nil { return LineageMultiSourceResult{}, err }
		current := workspace.queue[head]
		currentPosition, live := i.DensePositionForSlot(current.position)
		if !live { return LineageMultiSourceResult{}, fmt.Errorf("multi-source traversal reached inactive slot %d", current.position) }
		edges := i.forwardBySlot[current.position]
		if reverse { edges = i.reverseBySlot[current.position] }
		for _, edge := range edges {
			if err := ctx.Err(); err != nil { return LineageMultiSourceResult{}, err }
			nextID := edge.To
			if reverse { nextID = edge.From }
			nextSlot, exists := i.stableSlots[nextID]
			if !exists || workspace.hasVisited(nextSlot, nextSlot) { continue }
			if options.MaxDepth > 0 && current.payload >= options.MaxDepth {
				return LineageMultiSourceResult{}, fmt.Errorf("lineage traversal exceeded maximum depth (%d)", options.MaxDepth)
			}
			if workspace.visitedCount >= maxStates {
				return LineageMultiSourceResult{}, fmt.Errorf("lineage traversal exceeded maximum states (%d)", maxStates)
			}
			nextPosition, live := i.DensePositionForSlot(nextSlot)
			if !live { return LineageMultiSourceResult{}, fmt.Errorf("multi-source adjacency points to inactive slot %d", nextSlot) }
			nextDepth := current.payload + 1
			workspace.markVisited(nextSlot, nextSlot)
			workspace.queue = append(workspace.queue, lineageTraversalState[int]{position: nextSlot, payload: nextDepth})
			depths[nextPosition] = nextDepth
			sources[nextPosition] = sources[currentPosition]
			previous[nextPosition] = currentPosition
		}
	}

	result := LineageMultiSourceResult{
		Nodes: make([]ColumnLineageGraphNode, 0, workspace.visitedCount-len(startSlots)),
		SourceByNode: make(map[string]string, workspace.visitedCount-len(startSlots)),
		DepthByNode: make(map[string]int, workspace.visitedCount-len(startSlots)),
		PreviousByNode: make(map[string]string, workspace.visitedCount-len(startSlots)),
	}
	for position, node := range i.graph.Nodes {
		if err := ctx.Err(); err != nil { return LineageMultiSourceResult{}, err }
		if depths[position] < 0 { continue }
		if _, isStart := startPositions[position]; isStart { continue }
		copyNode := node
		copyNode.SourcePath = append([]string(nil), node.SourcePath...)
		result.Nodes = append(result.Nodes, copyNode)
		result.SourceByNode[node.ID] = i.graph.Nodes[sources[position]].ID
		result.DepthByNode[node.ID] = depths[position]
		if previous[position] >= 0 {
			result.PreviousByNode[node.ID] = i.graph.Nodes[previous[position]].ID
		}
	}
	return result, nil
}

// PathTo reconstructs the selected shortest path from its attributed seed to
// nodeID. The returned slice contains node IDs, including both endpoints.
// It returns false when nodeID was not reached or the detached witness is
// incomplete or inconsistent.
func (r LineageMultiSourceResult) PathTo(nodeID string) ([]string, bool) {
	path, found, _ := r.PathToWithContext(context.Background(), nodeID, 0)
	return path, found
}

// PathToWithContext reconstructs a detached path while honoring cancellation.
// maxNodes bounds the number of IDs materialized; zero uses the result's
// maximum possible witness length. A malformed predecessor cycle is rejected.
func (r LineageMultiSourceResult) PathToWithContext(ctx context.Context, nodeID string, maxNodes int) ([]string, bool, error) {
	if ctx == nil {
		return nil, false, fmt.Errorf("lineage path context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	source, reached := r.SourceByNode[nodeID]
	if !reached {
		return nil, false, nil
	}
	if source == "" {
		return nil, false, fmt.Errorf("lineage path witness for %q has an empty source", nodeID)
	}
	depth, hasDepth := r.DepthByNode[nodeID]
	if !hasDepth || depth < 1 {
		return nil, false, fmt.Errorf("lineage path witness for %q has an invalid depth", nodeID)
	}
	if maxNodes < 0 {
		return nil, false, fmt.Errorf("lineage path maximum node count must not be negative")
	}
	if maxNodes == 0 {
		maxNodes = len(r.PreviousByNode) + 1
	}
	reversed := make([]string, 0)
	seen := make(map[string]struct{})
	current := nodeID
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if len(reversed) >= maxNodes {
			return nil, false, fmt.Errorf("lineage path exceeded maximum node count (%d)", maxNodes)
		}
		if _, duplicate := seen[current]; duplicate {
			return nil, false, fmt.Errorf("lineage path witness contains a predecessor cycle at %q", current)
		}
		seen[current] = struct{}{}
		reversed = append(reversed, current)
		if current == source {
			break
		}
		previous, exists := r.PreviousByNode[current]
		if !exists || previous == "" {
			return nil, false, fmt.Errorf("lineage path witness for %q is missing predecessor for %q", nodeID, current)
		}
		currentDepth, hasCurrentDepth := r.DepthByNode[current]
		previousDepth, hasPreviousDepth := r.DepthByNode[previous]
		if !hasCurrentDepth || currentDepth < 1 {
			return nil, false, fmt.Errorf("lineage path witness for %q has invalid depth at %q", nodeID, current)
		}
		if previous != source {
			previousSource, hasPreviousSource := r.SourceByNode[previous]
			if !hasPreviousSource || previousSource != source || !hasPreviousDepth || previousDepth+1 != currentDepth {
				return nil, false, fmt.Errorf("lineage path witness for %q has inconsistent predecessor %q", nodeID, previous)
			}
		} else if currentDepth != 1 {
			return nil, false, fmt.Errorf("lineage path witness for %q does not terminate at depth one", nodeID)
		}
		current = previous
	}
	path := make([]string, len(reversed))
	for position := range reversed {
		path[len(reversed)-1-position] = reversed[position]
	}
	return path, true, nil
}

// PathToManyWithContext reconstructs paths for multiple reached nodes from one
// detached multi-source result. Duplicate targets are ignored, unknown targets
// are omitted, and no partial map is returned on cancellation or budget failure.
// maxTotalNodes bounds the aggregate number of node IDs materialized; zero is
// unlimited. Each returned path is independently allocated.
func (r LineageMultiSourceResult) PathToManyWithContext(
	ctx context.Context,
	nodeIDs []string,
	maxTotalNodes int,
) (map[string][]string, error) {
	if ctx == nil {
		return nil, fmt.Errorf("lineage path context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxTotalNodes < 0 {
		return nil, fmt.Errorf("lineage path total node limit must not be negative")
	}
	paths := make(map[string][]string, len(nodeIDs))
	totalNodes := 0
	for _, nodeID := range nodeIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, duplicate := paths[nodeID]; duplicate {
			continue
		}
		if _, reached := r.SourceByNode[nodeID]; !reached {
			continue
		}
		remaining := 0
		if maxTotalNodes > 0 {
			remaining = maxTotalNodes - totalNodes
			if remaining <= 0 {
				return nil, fmt.Errorf("lineage batch paths exceeded maximum total node count (%d)", maxTotalNodes)
			}
		}
		path, found, err := r.PathToWithContext(ctx, nodeID, remaining)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("lineage batch path for %q disappeared from detached result", nodeID)
		}
		totalNodes += len(path)
		paths[nodeID] = path
	}
	return paths, nil
}

// UpstreamMultiSourceWithContext performs one simultaneous BFS from multiple
// nodes and returns their union of upstream dependencies with nearest-start attribution.
func (i *TableLineageGraphIndex) UpstreamMultiSourceWithContext(ctx context.Context, nodeIDs []string, options LineageTraversalOptions) (LineageMultiSourceResult, error) {
	return i.traverseMultiSourceWithContext(ctx, nodeIDs, false, options)
}

// DownstreamMultiSourceWithContext performs one simultaneous BFS from multiple
// nodes and returns their union of downstream outputs with nearest-start attribution.
func (i *TableLineageGraphIndex) DownstreamMultiSourceWithContext(ctx context.Context, nodeIDs []string, options LineageTraversalOptions) (LineageMultiSourceResult, error) {
	return i.traverseMultiSourceWithContext(ctx, nodeIDs, true, options)
}

// FindPath returns the deterministic shortest output-to-input path.
func (i *TableLineageGraphIndex) FindPath(fromID, toID string) ([]ColumnLineageGraphNode, bool) {
	path, found, _ := i.FindPathWithContext(context.Background(), fromID, toID, LineageTraversalOptions{})
	return path, found
}

// FindPathWithContext returns the deterministic shortest path subject to context and traversal budgets.
func (i *TableLineageGraphIndex) FindPathWithContext(ctx context.Context, fromID, toID string, options LineageTraversalOptions) ([]ColumnLineageGraphNode, bool, error) {
	if i == nil { return nil, false, nil }
	if ctx == nil { return nil, false, fmt.Errorf("lineage traversal context is nil") }
	fromPosition, fromOK := i.positions[fromID]
	toPosition, toOK := i.positions[toID]
	if err := validateLineageTraversal(ctx, options); err != nil { return nil, false, err }
	if !fromOK || !toOK { return nil, false, nil }
	if fromPosition == toPosition {
		node := i.graph.Nodes[fromPosition]
		node.SourcePath = append([]string(nil), node.SourcePath...)
		return []ColumnLineageGraphNode{node}, true, nil
	}
	options.TrackPrevious = true
	walk, err := i.breadthFirst(ctx, fromPosition, false, options, func(_, nextPosition int) bool { return nextPosition != toPosition })
	if err != nil { return nil, false, err }
	found := false
	for _, position := range walk.order { if position == toPosition { found = true; break } }
	if !found { return nil, false, nil }
	positions := []int{toPosition}
	for current := toPosition; current != fromPosition; {
		current = walk.previous[current]
		if current < 0 { return nil, false, nil }
		positions = append(positions, current)
	}
	result := make([]ColumnLineageGraphNode, len(positions))
	for n, position := range positions {
		node := i.graph.Nodes[position]
		node.SourcePath = append([]string(nil), node.SourcePath...)
		result[len(positions)-1-n] = node
	}
	return result, true, nil
}

// TableLineageSourceImpact reports outputs affected by one exact terminal source.
type TableLineageSourceImpact struct {
	PlanNodeID string   `json:"planNodeId"`
	ColumnName string   `json:"columnName"`
	OutputNames []string `json:"outputNames"`
}

// OutputsDependingOnSources resolves many exact terminal source selectors in
// one graph pass per output root. Results preserve selector order and graph
// root order; selectors with no matching output return an empty OutputNames.
func (i *TableLineageGraphIndex) OutputsDependingOnSources(sources []TableColumnDependencySource) ([]TableLineageSourceImpact, error) {
	return i.OutputsDependingOnSourcesWithContext(context.Background(), sources)
}

// OutputsDependingOnSourcesWithContext resolves multiple exact source selectors
// while honoring caller cancellation during DAG propagation and result assembly.
func (i *TableLineageGraphIndex) OutputsDependingOnSourcesWithContext(
	ctx context.Context,
	sources []TableColumnDependencySource,
) ([]TableLineageSourceImpact, error) {
	if ctx == nil {
		return nil, fmt.Errorf("lineage source query context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
 if i == nil {
  return nil, fmt.Errorf("cannot query sources on a nil lineage graph index")
 }
 type sourceKey struct {
  planNodeID string
  columnName string
 }
 indexBySource := make(map[sourceKey]int, len(sources))
 result := make([]TableLineageSourceImpact, 0, len(sources))
 for _, source := range sources {
  if err := ctx.Err(); err != nil { return nil, err }
  if source.PlanNodeID == "" || source.ColumnName == "" {
   return nil, fmt.Errorf("source plan node ID and column name must not be empty")
  }
  key := sourceKey{planNodeID: source.PlanNodeID, columnName: source.ColumnName}
  if _, exists := indexBySource[key]; exists { continue }
  indexBySource[key] = len(result)
  result = append(result, TableLineageSourceImpact{
   PlanNodeID: source.PlanNodeID,
   ColumnName: source.ColumnName,
   OutputNames: []string{},
  })
 }
 if len(result) == 0 || len(i.graph.Roots) == 0 { return result, nil }

 // Propagate output-root membership once through the DAG. The dense bitset
 // keeps shared subgraphs from being traversed independently for every root.
 nodeCount := len(i.graph.Nodes)
 rootCount := len(i.graph.Roots)
 wordsPerNode := (rootCount + 63) / 64
 const maxRootMembershipWords = 8 * 1024 * 1024 // cap temporary storage at 64 MiB
 if wordsPerNode > 0 && nodeCount > maxRootMembershipWords/wordsPerNode {
  for _, root := range i.graph.Roots {
 if err := ctx.Err(); err != nil { return nil, err }
 rootPosition, exists := i.positions[root.NodeID]
 if !exists { continue }
 appendMatch := func(position int) {
  node := i.graph.Nodes[position]
  if !node.Terminal { return }
  if resultIndex, found := indexBySource[sourceKey{planNodeID: node.PlanNodeID, columnName: node.Column}]; found {
   result[resultIndex].OutputNames = append(result[resultIndex].OutputNames, root.OutputName)
  }
 }
 appendMatch(rootPosition)
 _, err := i.breadthFirst(ctx, rootPosition, false, LineageTraversalOptions{}, func(_, nextPosition int) bool {
  appendMatch(nextPosition)
  return true
 })
 if err != nil { return nil, err }
}
return result, nil
}

memberships := make([]uint64, nodeCount*wordsPerNode)
 for rootIndex, root := range i.graph.Roots {
  if err := ctx.Err(); err != nil { return nil, err }
  position, ok := i.positions[root.NodeID]
  if !ok { continue }
  memberships[position*wordsPerNode+rootIndex/64] |= uint64(1) << uint(rootIndex%64)
 }
 for _, position := range i.topological {
  if err := ctx.Err(); err != nil { return nil, err }
  sourceOffset := position * wordsPerNode
  node := i.graph.Nodes[position]
  for _, edge := range i.forward[node.ID] {
   target, ok := i.positions[edge.To]
   if !ok { continue }
   targetOffset := target * wordsPerNode
   for word := 0; word < wordsPerNode; word++ {
    if err := ctx.Err(); err != nil { return nil, err }
    memberships[targetOffset+word] |= memberships[sourceOffset+word]
   }
  }
 }
 terminalPositions := make([]int, 0, len(i.terminalPositions))
 for _, position := range i.terminalPositions {
  if err := ctx.Err(); err != nil { return nil, err }
  node := i.graph.Nodes[position]
  if _, found := indexBySource[sourceKey{planNodeID: node.PlanNodeID, columnName: node.Column}]; found {
   terminalPositions = append(terminalPositions, position)
  }
 }
 // Keep the public contract's selector order and output-root order. Multiple
 // distinct terminal graph nodes with the same source identity remain visible
 // as separate lineage matches, as in the previous per-root traversal.
 for rootIndex, root := range i.graph.Roots {
  if err := ctx.Err(); err != nil { return nil, err }
  wordIndex := rootIndex / 64
  mask := uint64(1) << uint(rootIndex%64)
  for _, position := range terminalPositions {
   if err := ctx.Err(); err != nil { return nil, err }
   if memberships[position*wordsPerNode+wordIndex]&mask == 0 { continue }
   node := i.graph.Nodes[position]
   resultIndex := indexBySource[sourceKey{planNodeID: node.PlanNodeID, columnName: node.Column}]
   result[resultIndex].OutputNames = append(result[resultIndex].OutputNames, root.OutputName)
  }
 }
 return result, nil
}

 // TableLineageOutputSources reports exact terminal source identities for one output.
 type TableLineageOutputSources struct {
  OutputName string `json:"outputName"`
  Sources []TableColumnDependencySource `json:"sources"`
 }

// lineageSourcePathKey encodes path segments without ambiguous boundaries.
func lineageSourcePathKey(path []string) string {
	var builder strings.Builder
	for _, part := range path {
		builder.WriteString(strconv.Itoa(len(part)))
		builder.WriteByte(':')
		builder.WriteString(part)
	}
	return builder.String()
}

// SourcesDependingOnOutputs resolves terminal sources for selected output roots.
// It uses conservative default traversal limits; callers needing different limits
// can use SourcesDependingOnOutputsWithOptions.
func (i *TableLineageGraphIndex) SourcesDependingOnOutputs(outputNames []string) ([]TableLineageOutputSources, error) {
	return i.SourcesDependingOnOutputsWithOptions(outputNames, DefaultTableLineageOutputSourcesOptions())
}

// OutputsDependingOnSource returns output names that reach an exact terminal
// source identity. Output order follows the graph's root order.
func (i *TableLineageGraphIndex) OutputsDependingOnSource(planNodeID, sourceName string) []string {
	if i == nil || planNodeID == "" || sourceName == "" {
		return nil
	}
	results, err := i.OutputsDependingOnSources([]TableColumnDependencySource{{
		PlanNodeID: planNodeID, ColumnName: sourceName,
	}})
	if err != nil || len(results) == 0 {
		return nil
	}
	return results[0].OutputNames
}

// TraceColumnImpactPaths returns every distinct simple route from each output
// root to the requested exact source. The reusable index avoids rebuilding
// graph adjacency for repeated impact queries. MaxPaths defaults to 10000.
func (i *TableLineageGraphIndex) TraceColumnImpactPaths(query TableColumnImpactQuery) ([]TableColumnImpact, error) {
	return i.TraceColumnImpactPathsWithContext(context.Background(), query)
}

// TraceColumnImpactPathsWithContext enumerates concrete source routes with cancellation and resource budgets.
func (i *TableLineageGraphIndex) TraceColumnImpactPathsWithContext(ctx context.Context, query TableColumnImpactQuery) ([]TableColumnImpact, error) {
	if err := validateLineageTraversal(ctx, LineageTraversalOptions{MaxDepth: query.MaxDepth, MaxStates: query.MaxStates}); err != nil { return nil, err }
	if query.MaxPaths < 0 {
		return nil, fmt.Errorf("lineage impact path limit cannot be negative")
	}
	if i == nil {
		return nil, fmt.Errorf("cannot trace impact on a nil lineage graph index")
	}
	if query.PlanNodeID == "" {
		return nil, fmt.Errorf("source plan node ID must not be empty")
	}
	if query.SourceName == "" {
		return nil, fmt.Errorf("source column name must not be empty")
	}
	for _, inputIndex := range query.InputPath {
		if inputIndex < 0 {
			return nil, fmt.Errorf("input path contains negative input index %d", inputIndex)
		}
	}
	limit := query.MaxPaths
	if limit <= 0 {
		limit = 10000
	}
	type frame struct {
		id                  string
		nextEdge            int
		entered             bool
		hasIncoming         bool
		sourcePathLenBefore int
	}
	var result []TableColumnImpact
	states := 0
	for _, root := range i.graph.Roots {
		nodePath := make([]ColumnLineageGraphNode, 0)
		edgePath := make([]ColumnLineageGraphEdge, 0)
		inputPath := make([]int, 0)
		sourcePath := make([]string, 0)
		stack := []frame{{id: root.NodeID}}
		for len(stack) > 0 {
			if err := ctx.Err(); err != nil { return nil, err }
			current := &stack[len(stack)-1]
			if !current.entered {
				states++
				if query.MaxStates > 0 && states > query.MaxStates { return nil, fmt.Errorf("lineage impact traversal exceeded maximum states (%d)", query.MaxStates) }
				if query.MaxDepth > 0 && len(stack)-1 > query.MaxDepth { return nil, fmt.Errorf("lineage impact traversal exceeded maximum depth (%d)", query.MaxDepth) }
				node, ok := i.nodes[current.id]
				if !ok {
					return nil, fmt.Errorf("lineage edge references missing node %q", current.id)
				}
				nodePath = append(nodePath, node)
				current.entered = true
				if node.Terminal && node.PlanNodeID == query.PlanNodeID && node.Column == query.SourceName &&
					(len(query.InputPath) == 0 || equalIntPath(inputPath, query.InputPath)) &&
					(len(query.SourcePath) == 0 || equalStringPath(sourcePath, query.SourcePath)) {
					if len(result) >= limit {
						return nil, fmt.Errorf("lineage impact path limit %d exceeded", limit)
					}
					edgeCopies := make([]ColumnLineageGraphEdge, len(edgePath))
					for n, edge := range edgePath {
						edgeCopies[n] = edge
						edgeCopies[n].SourcePath = append([]string(nil), edge.SourcePath...)
						edgeCopies[n].References = append([]ColumnDependencyReference(nil), edge.References...)
					}
					result = append(result, TableColumnImpact{
						OutputName: root.OutputName,
						SourceName: node.Column,
						SourcePlanNodeID: node.PlanNodeID,
						SourceOperation: node.Operation,
						Path: cloneColumnLineageGraphNodes(nodePath),
						InputPath: append([]int(nil), inputPath...),
						SourcePath: append([]string(nil), sourcePath...),
						EdgePath: edgeCopies,
					})
				}
			}
			edges := i.forward[current.id]
			if current.nextEdge < len(edges) {
				edge := edges[current.nextEdge]
				current.nextEdge++
				edgePath = append(edgePath, edge)
				inputPath = append(inputPath, edge.SourceInputIndex)
				previousSourcePath := len(sourcePath)
				sourcePath = append(sourcePath, edge.SourcePath...)
				stack = append(stack, frame{
					id: edge.To,
					hasIncoming: true,
					sourcePathLenBefore: previousSourcePath,
				})
				continue
			}
			finished := *current
			stack = stack[:len(stack)-1]
			nodePath = nodePath[:len(nodePath)-1]
			if finished.hasIncoming {
				sourcePath = sourcePath[:finished.sourcePathLenBefore]
				inputPath = inputPath[:len(inputPath)-1]
				edgePath = edgePath[:len(edgePath)-1]
			}
		}
	}
	return result, nil
}


// cloneColumnLineageGraphNodes detaches nested source paths from an indexed
// graph snapshot when a query result crosses the public API boundary.
func cloneColumnLineageGraphNode(node ColumnLineageGraphNode) ColumnLineageGraphNode {
	node.SourcePath = append([]string(nil), node.SourcePath...)
	return node
}

func cloneColumnLineageGraphNodes(nodes []ColumnLineageGraphNode) []ColumnLineageGraphNode {
	if len(nodes) == 0 {
		return nil
	}
	result := make([]ColumnLineageGraphNode, len(nodes))
	for position, node := range nodes {
		result[position] = cloneColumnLineageGraphNode(node)
	}
	return result
}

func cloneColumnLineageGraphEdge(edge ColumnLineageGraphEdge) ColumnLineageGraphEdge {
	edge.SourcePath = append([]string(nil), edge.SourcePath...)
	edge.References = append([]ColumnDependencyReference(nil), edge.References...)
	return edge
}

// TableLineageOutputChange summarizes dependency changes for one output column.
type TableLineageSourceChange struct {
	Before TableColumnDependencySource `json:"before"`
	After TableColumnDependencySource `json:"after"`
}

type TableLineageOutputChange struct {
	OutputName string `json:"outputName"`
	ChangeKind string `json:"changeKind"`
	BeforeRootID string `json:"beforeRootId,omitempty"`
	AfterRootID string `json:"afterRootId,omitempty"`
	AddedSources []TableColumnDependencySource `json:"addedSources,omitempty"`
	RemovedSources []TableColumnDependencySource `json:"removedSources,omitempty"`
	ChangedSources []TableLineageSourceChange `json:"changedSources,omitempty"`
	BeforeUnresolved bool `json:"beforeUnresolved,omitempty"`
	AfterUnresolved bool `json:"afterUnresolved,omitempty"`
}

// lineageDependencyIdentity distinguishes same-named fields from different
// inputs and includes nested source paths in the identity.
func lineageDependencyIdentity(source TableColumnDependencySource) string {
	return fmt.Sprintf("%s\x00%s\x00%q", source.PlanNodeID, source.ColumnName, source.Path)
}

// cloneTableColumnDependencySource detaches the nested selector path so diff
// results remain stable when callers mutate either input graph.
func cloneTableColumnDependencySource(source TableColumnDependencySource) TableColumnDependencySource {
	source.Path = append([]string(nil), source.Path...)
	return source
}

func diffOutputLineageRows(beforeRootsList, afterRootsList []TableLineageRoot, beforeRowsList, afterRowsList []TableColumnDependency) []TableLineageOutputChange {
	beforeRows := make(map[string]TableColumnDependency, len(beforeRowsList))
	afterRows := make(map[string]TableColumnDependency, len(afterRowsList))
	beforeRoots := make(map[string]string, len(beforeRootsList))
	afterRoots := make(map[string]string, len(afterRootsList))
	for _, root := range beforeRootsList { beforeRoots[root.OutputName] = root.NodeID }
	for _, root := range afterRootsList { afterRoots[root.OutputName] = root.NodeID }
	for _, row := range beforeRowsList { beforeRows[row.OutputName] = row }
	for _, row := range afterRowsList { afterRows[row.OutputName] = row }

	ordered := make([]string, 0, len(beforeRootsList)+len(afterRootsList))
	seen := make(map[string]bool)
	for _, root := range afterRootsList {
		if !seen[root.OutputName] { ordered = append(ordered, root.OutputName); seen[root.OutputName] = true }
	}
	for _, root := range beforeRootsList {
		if !seen[root.OutputName] { ordered = append(ordered, root.OutputName); seen[root.OutputName] = true }
	}

	var changes []TableLineageOutputChange
	for _, name := range ordered {
		oldRow, hadBefore := beforeRows[name]
		newRow, hasAfter := afterRows[name]
		change := TableLineageOutputChange{OutputName:name, BeforeRootID:beforeRoots[name], AfterRootID:afterRoots[name]}
		if hadBefore { change.BeforeUnresolved = oldRow.Unresolved }
		if hasAfter { change.AfterUnresolved = newRow.Unresolved }
		switch {
		case !hadBefore:
			change.ChangeKind = "added"
			for _, source := range newRow.SourceReferences { change.AddedSources = append(change.AddedSources, cloneTableColumnDependencySource(source)) }
		case !hasAfter:
			change.ChangeKind = "removed"
			for _, source := range oldRow.SourceReferences { change.RemovedSources = append(change.RemovedSources, cloneTableColumnDependencySource(source)) }
		default:
			oldSet := make(map[string]TableColumnDependencySource, len(oldRow.SourceReferences))
			newSet := make(map[string]TableColumnDependencySource, len(newRow.SourceReferences))
			for _, source := range oldRow.SourceReferences { oldSet[lineageDependencyIdentity(source)] = source }
			for _, source := range newRow.SourceReferences { newSet[lineageDependencyIdentity(source)] = source }
			// Iterate the graph's stable dependency order instead of ranging over
			// maps, so JSON output is deterministic across processes.
			for _, source := range newRow.SourceReferences {
				if old, exists := oldSet[lineageDependencyIdentity(source)]; !exists {
					change.AddedSources = append(change.AddedSources, cloneTableColumnDependencySource(source))
				} else if !reflect.DeepEqual(old, source) {
					change.ChangedSources = append(change.ChangedSources, TableLineageSourceChange{
						Before: cloneTableColumnDependencySource(old),
						After:  cloneTableColumnDependencySource(source),
					})
				}
			}
			for _, source := range oldRow.SourceReferences {
				if _, exists := newSet[lineageDependencyIdentity(source)]; !exists { change.RemovedSources = append(change.RemovedSources, cloneTableColumnDependencySource(source)) }
			}
			if len(change.AddedSources) > 0 || len(change.RemovedSources) > 0 || len(change.ChangedSources) > 0 ||
				change.BeforeRootID != change.AfterRootID || change.BeforeUnresolved != change.AfterUnresolved {
				change.ChangeKind = "changed"
			} else {
				continue
			}
		}
		changes = append(changes, change)
	}
	return changes
}

// TableLineageGraphDiff records structural changes between two graph snapshots.
type TableLineageGraphDiff struct {
 AddedNodes []ColumnLineageGraphNode `json:"addedNodes,omitempty"`
 RemovedNodes []ColumnLineageGraphNode `json:"removedNodes,omitempty"`
 ChangedNodes []ColumnLineageGraphNodeChange `json:"changedNodes,omitempty"`
 AddedEdges []ColumnLineageGraphEdge `json:"addedEdges,omitempty"`
 RemovedEdges []ColumnLineageGraphEdge `json:"removedEdges,omitempty"`
 ChangedEdges []ColumnLineageGraphEdgeChange `json:"changedEdges,omitempty"`
 OutputChanges []TableLineageOutputChange `json:"outputChanges,omitempty"`
 AffectedOutputs []string `json:"affectedOutputs,omitempty"`
}

// ColumnLineageGraphNodeChange contains the before and after node records.
type ColumnLineageGraphNodeChange struct {
 Before ColumnLineageGraphNode `json:"before"`
 After ColumnLineageGraphNode `json:"after"`
}

// ColumnLineageGraphEdgeChange contains before and after metadata for one stable edge identity.
type ColumnLineageGraphEdgeChange struct {
 Before ColumnLineageGraphEdge `json:"before"`
 After ColumnLineageGraphEdge `json:"after"`
}

// DiffTableLineageGraphs compares node identities and complete edge identities.
func DiffTableLineageGraphs(before, after TableLineageGraph) (TableLineageGraphDiff, error) {
	if err := before.Validate(); err != nil {
		return TableLineageGraphDiff{}, fmt.Errorf("invalid before graph: %w", err)
	}
	if err := after.Validate(); err != nil {
		return TableLineageGraphDiff{}, fmt.Errorf("invalid after graph: %w", err)
	}
	return diffValidatedTableLineageGraphs(before, after,
		before.DependencyMatrix(), after.DependencyMatrix()), nil
}

// DiffTableLineageGraphIndexes compares two immutable, validated graph snapshots.
// Reusing indexes avoids repeating graph validation and dependency-matrix traversal.
func DiffTableLineageGraphIndexes(before, after *TableLineageGraphIndex) (TableLineageGraphDiff, error) {
	if before == nil || after == nil {
		return TableLineageGraphDiff{}, fmt.Errorf("table lineage graph indexes must not be nil")
	}
	if !before.initialized || !after.initialized {
		return TableLineageGraphDiff{}, fmt.Errorf("table lineage graph indexes must be created with NewTableLineageGraphIndex")
	}
	return diffValidatedTableLineageGraphs(before.graph, after.graph,
		before.dependencyMatrix, after.dependencyMatrix), nil
}

func diffValidatedTableLineageGraphs(before, after TableLineageGraph, beforeRows, afterRows []TableColumnDependency) TableLineageGraphDiff {
	diff := TableLineageGraphDiff{OutputChanges: diffOutputLineageRows(before.Roots, after.Roots, beforeRows, afterRows)}
	beforeNodes := make(map[string]ColumnLineageGraphNode, len(before.Nodes))
	afterNodes := make(map[string]struct{}, len(after.Nodes))
	for _, node := range before.Nodes {
		beforeNodes[node.ID] = node
	}
	for _, node := range after.Nodes {
		afterNodes[node.ID] = struct{}{}
	}
	for _, node := range after.Nodes {
		old, ok := beforeNodes[node.ID]
		if !ok {
			diff.AddedNodes = append(diff.AddedNodes, cloneColumnLineageGraphNode(node))
			continue
		}
		if !reflect.DeepEqual(old, node) {
			diff.ChangedNodes = append(diff.ChangedNodes, ColumnLineageGraphNodeChange{
				Before: cloneColumnLineageGraphNode(old),
				After:  cloneColumnLineageGraphNode(node),
			})
		}
	}
	for _, node := range before.Nodes {
		if _, ok := afterNodes[node.ID]; !ok {
			diff.RemovedNodes = append(diff.RemovedNodes, cloneColumnLineageGraphNode(node))
		}
	}

	// Keep only keys in the after-side membership index. The graph slice remains
	// the source of iteration order, avoiding map iteration and a second full
	// edge-record map while preserving deterministic output.
	beforeEdges := make(map[string]ColumnLineageGraphEdge, len(before.Edges))
	afterEdgeKeys := make(map[string]struct{}, len(after.Edges))
	for _, edge := range before.Edges {
		beforeEdges[tableLineageEdgeKey(edge)] = edge
	}
	for _, edge := range after.Edges {
		key := tableLineageEdgeKey(edge)
		afterEdgeKeys[key] = struct{}{}
		old, ok := beforeEdges[key]
		if !ok {
			diff.AddedEdges = append(diff.AddedEdges, cloneColumnLineageGraphEdge(edge))
			continue
		}
		if !reflect.DeepEqual(old, edge) {
			diff.ChangedEdges = append(diff.ChangedEdges, ColumnLineageGraphEdgeChange{
				Before: cloneColumnLineageGraphEdge(old),
				After:  cloneColumnLineageGraphEdge(edge),
			})
		}
	}
	for _, edge := range before.Edges {
		if _, ok := afterEdgeKeys[tableLineageEdgeKey(edge)]; !ok {
			diff.RemovedEdges = append(diff.RemovedEdges, cloneColumnLineageGraphEdge(edge))
		}
	}
	// Preserve the established lexical edge ordering independently of input
	// slice order while keeping the scan itself free of map iteration.
	sort.Slice(diff.ChangedEdges, func(a, b int) bool {
		return tableLineageEdgeKey(diff.ChangedEdges[a].After) < tableLineageEdgeKey(diff.ChangedEdges[b].After)
	})
	sort.Slice(diff.AddedEdges, func(a, b int) bool {
		return tableLineageEdgeKey(diff.AddedEdges[a]) < tableLineageEdgeKey(diff.AddedEdges[b])
	})
	sort.Slice(diff.RemovedEdges, func(a, b int) bool {
		return tableLineageEdgeKey(diff.RemovedEdges[a]) < tableLineageEdgeKey(diff.RemovedEdges[b])
	})
	diff.AffectedOutputs = affectedTableLineageOutputs(before, after, diff)
	return diff
}

// affectedTableLineageOutputs returns roots whose reachable subgraph intersects
// a structural node or edge change. Root order is stable: after snapshot first,
// then removed roots from the before snapshot.
func affectedTableLineageOutputs(before, after TableLineageGraph, diff TableLineageGraphDiff) []string {
	changedNodes := make(map[string]struct{}, len(diff.AddedNodes)+len(diff.RemovedNodes)+len(diff.ChangedNodes))
	for _, node := range diff.AddedNodes { changedNodes[node.ID] = struct{}{} }
	for _, node := range diff.RemovedNodes { changedNodes[node.ID] = struct{}{} }
	for _, change := range diff.ChangedNodes { changedNodes[change.Before.ID] = struct{}{} }
	changedEdges := make(map[string]struct{}, 2*(len(diff.AddedEdges)+len(diff.RemovedEdges)+len(diff.ChangedEdges)))
	markEdge := func(edge ColumnLineageGraphEdge) { changedEdges[edge.From] = struct{}{} }
	for _, edge := range diff.AddedEdges { markEdge(edge) }
	for _, edge := range diff.RemovedEdges { markEdge(edge) }
	for _, change := range diff.ChangedEdges { markEdge(change.Before); markEdge(change.After) }
	if len(changedNodes) == 0 && len(changedEdges) == 0 { return nil }

	// Walk reverse dependencies from changed vertices once per snapshot. Every
	// reached vertex is an output-side ancestor of a changed region, so this is
	// O(V+E) per graph rather than a separate forward traversal for every root.
	affectedRoots := func(graph TableLineageGraph) map[string]bool {
		reverse := make(map[string][]string, len(graph.Nodes))
		for _, edge := range graph.Edges { reverse[edge.To] = append(reverse[edge.To], edge.From) }
		affected := make(map[string]bool, len(graph.Nodes))
		queue := make([]string, 0, len(changedNodes)+len(changedEdges))
		for id := range changedNodes { queue = append(queue, id) }
		for id := range changedEdges { queue = append(queue, id) }
		for head := 0; head < len(queue); head++ {
			id := queue[head]
			if affected[id] { continue }
			affected[id] = true
			for _, parent := range reverse[id] {
				if !affected[parent] { queue = append(queue, parent) }
			}
		}
		return affected
	}
	beforeAffected := affectedRoots(before)
	afterAffected := affectedRoots(after)
	result := make([]string, 0)
	seenRoots := make(map[string]bool)
	for _, root := range after.Roots {
		if afterAffected[root.NodeID] {
			result = append(result, root.OutputName)
			seenRoots[root.OutputName] = true
		}
	}
	for _, root := range before.Roots {
		if !seenRoots[root.OutputName] && beforeAffected[root.NodeID] {
			result = append(result, root.OutputName)
			seenRoots[root.OutputName] = true
		}
	}
	return result
}

func tableLineageEdgeKey(edge ColumnLineageGraphEdge) string {
 return fmt.Sprintf("%s\x00%s\x00%010d\x00%q",edge.From,edge.To,edge.SourceInputIndex,edge.SourcePath)
}
