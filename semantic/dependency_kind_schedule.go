package semantic

import (
	"container/heap"
	"sort"

	"github.com/jilieryuyi/go-m/ast"
)

// DependencyOrderByKind returns SCCs in dependency-first order for the
// subgraph selected by kinds. Unlike DependencyOrder, it does not include
// cross-kind edges that are outside the requested analysis. Every valid graph
// member appears exactly once, including isolated members.
func (g *DependencyGraph) DependencyOrderByKind(kinds MemberDependencyKind) [][]*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 || kinds == 0 {
		return nil
	}
	components := g.StronglyConnectedComponentsByKind(kinds)
	componentOf := make(map[*ast.SectionMember]int, len(g.Nodes))
	for index, component := range components {
		for _, member := range component {
			componentOf[member] = index
		}
	}

	outgoing := make([][]int, len(components))
	indegree := make([]int, len(components))
	seenArcs := make(map[[2]int]struct{})
	for consumer, node := range g.Nodes {
		if consumer == nil || node == nil {
			continue
		}
		consumerComponent, exists := componentOf[consumer]
		if !exists {
			continue
		}
		for _, edge := range node.Edges {
			if edge.Kind&kinds == 0 || edge.To == nil {
				continue
			}
			dependencyComponent, exists := componentOf[edge.To]
			if !exists || dependencyComponent == consumerComponent {
				continue
			}
			arc := [2]int{dependencyComponent, consumerComponent}
			if _, duplicate := seenArcs[arc]; duplicate {
				continue
			}
			seenArcs[arc] = struct{}{}
			outgoing[dependencyComponent] = append(outgoing[dependencyComponent], consumerComponent)
			indegree[consumerComponent]++
		}
	}

	offsets := make([]int, len(components))
	for index, component := range components {
		offsets[index] = int(^uint(0) >> 1)
		if len(component) != 0 {
			offsets[index] = component[0].GetSpan().Start.Offset
		}
	}
	ready := &dependencyComponentQueue{offsets: offsets}
	for index, degree := range indegree {
		if degree == 0 {
			heap.Push(ready, index)
		}
	}
	order := make([][]*ast.SectionMember, 0, len(components))
	for ready.Len() != 0 {
		current := heap.Pop(ready).(int)
		order = append(order, append([]*ast.SectionMember(nil), components[current]...))
		for _, dependent := range outgoing[current] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				heap.Push(ready, dependent)
			}
		}
	}
	if len(order) != len(components) {
		// The SCC condensation graph must be acyclic. This defensive fallback
		// keeps the API total if a manually assembled graph is inconsistent.
		return cloneDependencyOrder(components)
	}
	for _, component := range order {
		sort.Slice(component, func(i, j int) bool {
			return dependencyMemberLess(g, component[i], component[j])
		})
	}
	return order
}
