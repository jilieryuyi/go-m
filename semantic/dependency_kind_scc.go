package semantic

import (
	"sort"

	"github.com/jilieryuyi/go-m/ast"
)

// StronglyConnectedComponentsByKind computes SCCs using only occurrence edges
// whose dependency kind intersects kinds. Unlike Components, which represents
// the union graph, this partition is specific to the requested edge classes.
// The returned slices are detached; AST member pointers remain shared.
func (g *DependencyGraph) StronglyConnectedComponentsByKind(kinds MemberDependencyKind) [][]*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 || kinds == 0 {
		return nil
	}

	nodes := make([]*ast.SectionMember, 0, len(g.Nodes))
	for member, node := range g.Nodes {
		if member != nil && node != nil {
			nodes = append(nodes, member)
		}
	}
	sort.Slice(nodes, func(i, j int) bool {
		return dependencyMemberLess(g, nodes[i], nodes[j])
	})

	index := 0
	indices := make(map[*ast.SectionMember]int, len(nodes))
	lowlink := make(map[*ast.SectionMember]int, len(nodes))
	onStack := make(map[*ast.SectionMember]bool, len(nodes))
	stack := make([]*ast.SectionMember, 0, len(nodes))
	components := make([][]*ast.SectionMember, 0)

	var visit func(*ast.SectionMember)
	visit = func(member *ast.SectionMember) {
		index++
		indices[member], lowlink[member] = index, index
		stack = append(stack, member)
		onStack[member] = true

		node := g.Nodes[member]
		if node != nil {
			for _, edge := range node.Edges {
				dependency := edge.To
				if edge.Kind&kinds == 0 || dependency == nil || g.Nodes[dependency] == nil {
					continue
				}
				if _, visited := indices[dependency]; !visited {
					visit(dependency)
					if lowlink[dependency] < lowlink[member] {
						lowlink[member] = lowlink[dependency]
					}
				} else if onStack[dependency] && indices[dependency] < lowlink[member] {
					lowlink[member] = indices[dependency]
				}
			}
		}

		if lowlink[member] != indices[member] {
			return
		}
		component := make([]*ast.SectionMember, 0, 1)
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			component = append(component, last)
			if last == member {
				break
			}
		}
		sort.Slice(component, func(i, j int) bool {
			return dependencyMemberLess(g, component[i], component[j])
		})
		components = append(components, component)
	}

	for _, member := range nodes {
		if _, visited := indices[member]; !visited {
			visit(member)
		}
	}
	sort.Slice(components, func(i, j int) bool {
		return dependencyMemberLess(g, components[i][0], components[j][0])
	})
	return components
}

// CyclicComponentsByKind returns only cyclic SCCs in the selected dependency
// subgraph. A singleton is cyclic only when it has a matching self-reference.
func (g *DependencyGraph) CyclicComponentsByKind(kinds MemberDependencyKind) [][]*ast.SectionMember {
	if g == nil || kinds == 0 {
		return nil
	}
	components := g.StronglyConnectedComponentsByKind(kinds)
	cycles := make([][]*ast.SectionMember, 0)
	for _, component := range components {
		if len(component) > 1 {
			cycles = append(cycles, component)
			continue
		}
		if len(component) != 1 {
			continue
		}
		member := component[0]
		node := g.Nodes[member]
		for _, edge := range node.Edges {
			if edge.To == member && edge.Kind&kinds != 0 {
				cycles = append(cycles, component)
				break
			}
		}
	}
	return cycles
}

func dependencyMemberLess(graph *DependencyGraph, left, right *ast.SectionMember) bool {
	leftOffset := left.GetSpan().Start.Offset
	rightOffset := right.GetSpan().Start.Offset
	if leftOffset != rightOffset {
		return leftOffset < rightOffset
	}
	leftIdentity, leftOK := graph.memberIdentities[left]
	rightIdentity, rightOK := graph.memberIdentities[right]
	if leftOK != rightOK {
		return leftOK
	}
	if leftOK {
		if leftIdentity.Section != rightIdentity.Section {
			return leftIdentity.Section < rightIdentity.Section
		}
		if leftIdentity.Member != rightIdentity.Member {
			return leftIdentity.Member < rightIdentity.Member
		}
	}
	leftName, rightName := "", ""
	if left.Name != nil {
		leftName = left.Name.Name
	}
	if right.Name != nil {
		rightName = right.Name.Name
	}
	return leftName < rightName
}
