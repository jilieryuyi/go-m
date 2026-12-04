package runtime

import (
	"encoding/json"
	"fmt"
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
