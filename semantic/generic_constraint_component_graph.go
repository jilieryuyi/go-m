package semantic

import (
	"container/heap"
	"sort"
)

// GenericConstraintComponentGraph is the condensation DAG of a subtype
// relation graph. Edge pairs contain component indexes into Components.
// TopologicalOrder lists those indexes in dependency order: for every edge
// from -> to, from appears before to.
type GenericConstraintComponentGraph struct {
	Components      [][]string
	Edges           [][2]int
	TopologicalOrder []int
}

// RelationComponentGraph condenses each strongly connected component into a
// single vertex and returns the resulting deterministic DAG. The graph is
// detached from the constraint set.
func (s *GenericConstraintSet) RelationComponentGraph() GenericConstraintComponentGraph {
	return cloneGenericConstraintComponentGraph(s.relationComponentGraph())
}

// relationComponentGraph returns the immutable internal snapshot for the
// current relation version. Only relation mutations invalidate this cache;
// adding lower/upper evidence does not affect graph topology.
func (s *GenericConstraintSet) relationComponentGraph() GenericConstraintComponentGraph {
	if s == nil {
		return GenericConstraintComponentGraph{}
	}
	if s.componentGraphCached && s.componentGraphVersion == s.relationVersion {
		return s.componentGraphCache
	}
	components := s.RelationComponents()
	graph := GenericConstraintComponentGraph{Components: components}
	if len(components) == 0 {
		s.componentGraphCache = graph
		s.componentGraphVersion = s.relationVersion
		s.componentGraphCached = true
		return graph
	}
	componentOf := make(map[string]int)
	for index, component := range components {
		for _, name := range component {
			componentOf[name] = index
		}
	}
	edgeSet := make(map[[2]int]struct{})
	adjacency := make([][]int, len(components))
	indegree := make([]int, len(components))
	for _, relation := range s.relations {
		from, fromOK := componentOf[relation.Sub]
		to, toOK := componentOf[relation.Super]
		if !fromOK || !toOK || from == to {
			continue
		}
		edge := [2]int{from, to}
		if _, exists := edgeSet[edge]; exists {
			continue
		}
		edgeSet[edge] = struct{}{}
		graph.Edges = append(graph.Edges, edge)
		adjacency[from] = append(adjacency[from], to)
		indegree[to]++
	}
	sort.Slice(graph.Edges, func(i, j int) bool {
		if graph.Edges[i][0] != graph.Edges[j][0] {
			return graph.Edges[i][0] < graph.Edges[j][0]
		}
		return graph.Edges[i][1] < graph.Edges[j][1]
	})
	for index := range adjacency {
		sort.Ints(adjacency[index])
	}

	ready := &genericComponentIndexHeap{}
	heap.Init(ready)
	for index, degree := range indegree {
		if degree == 0 {
			heap.Push(ready, index)
		}
	}
	for ready.Len() > 0 {
		current := heap.Pop(ready).(int)
		graph.TopologicalOrder = append(graph.TopologicalOrder, current)
		for _, next := range adjacency[current] {
			indegree[next]--
			if indegree[next] == 0 {
				heap.Push(ready, next)
			}
		}
	}
	s.componentGraphCache = graph
	s.componentGraphVersion = s.relationVersion
	s.componentGraphCached = true
	return graph
}

// cloneGenericConstraintComponentGraph prevents callers from mutating cached
// slices through the public graph-inspection API.
func cloneGenericConstraintComponentGraph(source GenericConstraintComponentGraph) GenericConstraintComponentGraph {
	clone := GenericConstraintComponentGraph{
		Components: make([][]string, len(source.Components)),
		Edges: append([][2]int(nil), source.Edges...),
		TopologicalOrder: append([]int(nil), source.TopologicalOrder...),
	}
	for index, component := range source.Components {
		clone.Components[index] = append([]string(nil), component...)
	}
	return clone
}

type genericComponentIndexHeap []int

func (h genericComponentIndexHeap) Len() int           { return len(h) }
func (h genericComponentIndexHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h genericComponentIndexHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *genericComponentIndexHeap) Push(value any) {
	*h = append(*h, value.(int))
}
func (h *genericComponentIndexHeap) Pop() any {
	old := *h
	last := len(old) - 1
	value := old[last]
	*h = old[:last]
	return value
}
