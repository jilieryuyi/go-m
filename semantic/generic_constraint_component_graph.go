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
		s.componentGraphAdjacency = nil
		s.componentGraphPosition = nil
		s.componentGraphComponentOf = nil
		s.componentGraphEdgeSet = nil
		s.componentGraphEdgeRefCount = nil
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
	s.componentGraphComponentOf = componentOf
	edgeSet := make(map[[2]int]struct{})
	edgeRefCount := make(map[[2]int]int)
	adjacency := make([][]int, len(components))
	indegree := make([]int, len(components))
	for _, relation := range s.relations {
		from, fromOK := componentOf[relation.Sub]
		to, toOK := componentOf[relation.Super]
		if !fromOK || !toOK || from == to {
			continue
		}
		edge := [2]int{from, to}
		edgeRefCount[edge]++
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
	s.componentGraphEdgeSet = edgeSet
	s.componentGraphEdgeRefCount = edgeRefCount
	s.componentGraphAdjacency = adjacency
	s.componentGraphPosition = genericComponentTopologicalPositions(graph.TopologicalOrder, len(graph.Components))
	s.componentGraphVersion = s.relationVersion
	s.componentGraphCached = true
	return graph
}

// cloneGenericConstraintComponentGraph prevents callers from mutating cached
// slices through the public graph-inspection API.
// updateCachedComponentGraphForAddedRelation incrementally updates a warm
// condensation DAG after a new variable-level relation is inserted. It keeps
// the cache when the endpoints already belong to known SCCs and the new edge
// does not merge components. A cycle-forming edge or a newly introduced vertex
// falls back to the normal full rebuild on the next read.
func (s *GenericConstraintSet) updateCachedComponentGraphForAddedRelation(sub, super string) {
	if s == nil || !s.componentGraphCached || s.componentGraphVersion+1 != s.relationVersion {
		return
	}
	graph := &s.componentGraphCache
	if len(s.componentGraphAdjacency) != len(graph.Components) {
		s.componentGraphAdjacency = genericComponentAdjacency(len(graph.Components), graph.Edges)
	}
	componentOf := s.componentGraphComponentOf
	if len(componentOf) == 0 {
		componentOf = genericComponentIndexByName(graph.Components)
		s.componentGraphComponentOf = componentOf
	}
	from, fromOK := componentOf[sub]
	to, toOK := componentOf[super]
	if !fromOK || !toOK {
		s.invalidateComponentGraphCache()
		return
	}
	if from == to {
		s.componentGraphVersion = s.relationVersion
		return
	}
	edge := [2]int{from, to}
	if _, exists := s.componentGraphEdgeSet[edge]; exists {
		// Another variable-level relation already represents this DAG edge.
		s.componentGraphEdgeRefCount[edge]++
		s.componentGraphVersion = s.relationVersion
		return
	}
	// If the new edge respects the cached topological order, it cannot
	// create a cycle and the existing order remains valid. This common case
	// needs no adjacency reconstruction or graph traversal.
	position := s.componentGraphPosition
	if len(position) != len(graph.Components) {
		position = genericComponentTopologicalPositions(graph.TopologicalOrder, len(graph.Components))
		s.componentGraphPosition = position
	}
	if position[from] < position[to] {
		graph.Edges = append(graph.Edges, edge)
		s.componentGraphEdgeSet[edge] = struct{}{}
		s.componentGraphEdgeRefCount[edge] = 1
		s.componentGraphAdjacency[from] = append(s.componentGraphAdjacency[from], to)
		sort.Ints(s.componentGraphAdjacency[from])
		sort.Slice(graph.Edges, func(i, j int) bool {
			if graph.Edges[i][0] != graph.Edges[j][0] {
				return graph.Edges[i][0] < graph.Edges[j][0]
			}
			return graph.Edges[i][1] < graph.Edges[j][1]
		})
		s.componentGraphVersion = s.relationVersion
		return
	}

	// A backward edge may still be acyclic. Search only in that case; finding
	// from from the target proves that the new edge would merge SCCs.
	adjacency := s.componentGraphAdjacency
	low, high := position[to], position[from]
	intervalSize := high - low + 1
	seen := make([]bool, intervalSize)
	stack := make([]int, 1, intervalSize)
	stack[0] = to
	seen[position[to]-low] = true
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == from {
			s.invalidateComponentGraphCache()
			return
		}
		for _, next := range adjacency[current] {
			// Any path from to to from must remain inside the old
			// topological interval [low, high].
			nextPosition := position[next]
			if nextPosition < low || nextPosition > high || seen[nextPosition-low] {
				continue
			}
			seen[nextPosition-low] = true
			stack = append(stack, next)
		}
	}

	graph.Edges = append(graph.Edges, edge)
	s.componentGraphEdgeSet[edge] = struct{}{}
	s.componentGraphEdgeRefCount[edge] = 1
	s.componentGraphAdjacency[from] = append(s.componentGraphAdjacency[from], to)
	sort.Ints(s.componentGraphAdjacency[from])
	sort.Slice(graph.Edges, func(i, j int) bool {
		if graph.Edges[i][0] != graph.Edges[j][0] {
			return graph.Edges[i][0] < graph.Edges[j][0]
		}
		return graph.Edges[i][1] < graph.Edges[j][1]
	})
	order, ok := genericComponentLocalTopologicalOrder(
		graph.TopologicalOrder, s.componentGraphAdjacency, position, low, high,
	)
	if !ok {
		s.invalidateComponentGraphCache()
		return
	}
	copy(graph.TopologicalOrder[low:high+1], order)
	for index := low; index <= high; index++ {
		s.componentGraphPosition[graph.TopologicalOrder[index]] = index
	}
	s.componentGraphVersion = s.relationVersion
}

type genericComponentPositionHeap struct {
	components []int
	positions []int
}

func (h genericComponentPositionHeap) Len() int { return len(h.components) }
func (h genericComponentPositionHeap) Less(i, j int) bool {
	return h.positions[h.components[i]] < h.positions[h.components[j]]
}
func (h genericComponentPositionHeap) Swap(i, j int) {
	h.components[i], h.components[j] = h.components[j], h.components[i]
}
func (h *genericComponentPositionHeap) Push(value any) {
	h.components = append(h.components, value.(int))
}
func (h *genericComponentPositionHeap) Pop() any {
	old := h.components
	last := len(old)-1
	value := old[last]
	h.components = old[:last]
	return value
}

// genericComponentLocalTopologicalOrder repairs only the affected interval.
// Nodes outside the interval cannot participate in a newly introduced
// ordering violation because the previous order was topological.
func genericComponentLocalTopologicalOrder(
	oldOrder []int, adjacency [][]int, positions []int, low, high int,
) ([]int, bool) {
	intervalSize := high - low + 1
	indegree := make([]int, intervalSize)
	for source := low; source <= high; source++ {
		component := oldOrder[source]
		for _, next := range adjacency[component] {
			nextPosition := positions[next]
			if nextPosition >= low && nextPosition <= high {
				indegree[nextPosition-low]++
			}
		}
	}
	ready := &genericComponentPositionHeap{
		components: make([]int, 0, intervalSize),
		positions: positions,
	}
	heap.Init(ready)
	for index := low; index <= high; index++ {
		component := oldOrder[index]
		if indegree[index-low] == 0 {
			heap.Push(ready, component)
		}
	}
	order := make([]int, 0, intervalSize)
	for ready.Len() > 0 {
		current := heap.Pop(ready).(int)
		order = append(order, current)
		for _, next := range adjacency[current] {
			nextPosition := positions[next]
			if nextPosition < low || nextPosition > high {
				continue
			}
			indegree[nextPosition-low]--
			if indegree[nextPosition-low] == 0 {
				heap.Push(ready, next)
			}
		}
	}
	return order, len(order) == high-low+1
}

func genericComponentIndexByName(components [][]string) map[string]int {
	index := make(map[string]int)
	for componentIndex, component := range components {
		for _, name := range component {
			index[name] = componentIndex
		}
	}
	return index
}

func genericComponentAdjacency(componentCount int, edges [][2]int) [][]int {
	adjacency := make([][]int, componentCount)
	for _, edge := range edges {
		if edge[0] >= 0 && edge[0] < componentCount && edge[1] >= 0 && edge[1] < componentCount {
			adjacency[edge[0]] = append(adjacency[edge[0]], edge[1])
		}
	}
	return adjacency
}

func genericComponentTopologicalPositions(order []int, componentCount int) []int {
	positions := make([]int, componentCount)
	for position, component := range order {
		if component >= 0 && component < componentCount {
			positions[component] = position
		}
	}
	return positions
}

func genericComponentTopologicalOrder(componentCount int, edges [][2]int) []int {
	adjacency := make([][]int, componentCount)
	indegree := make([]int, componentCount)
	for _, edge := range edges {
		adjacency[edge[0]] = append(adjacency[edge[0]], edge[1])
		indegree[edge[1]]++
	}
	ready := &genericComponentIndexHeap{}
	heap.Init(ready)
	for index, degree := range indegree {
		if degree == 0 {
			heap.Push(ready, index)
		}
	}
	order := make([]int, 0, componentCount)
	for ready.Len() > 0 {
		current := heap.Pop(ready).(int)
		order = append(order, current)
		for _, next := range adjacency[current] {
			indegree[next]--
			if indegree[next] == 0 {
				heap.Push(ready, next)
			}
		}
	}
	return order
}

func (s *GenericConstraintSet) invalidateComponentGraphCache() {
	if s == nil {
		return
	}
	s.componentGraphCached = false
	s.componentGraphCache = GenericConstraintComponentGraph{}
	s.componentGraphAdjacency = nil
	s.componentGraphPosition = nil
	s.componentGraphComponentOf = nil
	s.componentGraphEdgeSet = nil
	s.componentGraphEdgeRefCount = nil
}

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
