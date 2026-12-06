package semantic

import (
	"reflect"
	"sort"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func independentReachable(graph *DependencyGraph, kinds MemberDependencyKind, start MemberIdentity) map[MemberIdentity]struct{} {
	adjacency := make(map[MemberIdentity]map[MemberIdentity]struct{}, len(graph.Nodes))
	for member, node := range graph.Nodes {
		from, ok := graph.IdentityOf(member)
		if !ok { continue }
		if adjacency[from] == nil { adjacency[from] = make(map[MemberIdentity]struct{}) }
		for _, edge := range node.Edges {
			if edge.To == nil || edge.Kind&kinds == 0 { continue }
			to, ok := graph.IdentityOf(edge.To)
			if ok { adjacency[from][to] = struct{}{} }
		}
	}
	seen := map[MemberIdentity]struct{}{start: {}}
	queue := []MemberIdentity{start}
	for cursor := 0; cursor < len(queue); cursor++ {
		for next := range adjacency[queue[cursor]] {
			if _, exists := seen[next]; exists { continue }
			seen[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	return seen
}

func independentSCCPartition(graph *DependencyGraph, kinds MemberDependencyKind) [][]MemberIdentity {
	identities := make([]MemberIdentity, 0, len(graph.Nodes))
	for member := range graph.Nodes {
		if identity, ok := graph.IdentityOf(member); ok { identities = append(identities, identity) }
	}
	sortIdentities(identities)
	reach := make(map[MemberIdentity]map[MemberIdentity]struct{}, len(identities))
	for _, identity := range identities { reach[identity] = independentReachable(graph, kinds, identity) }
	assigned := make(map[MemberIdentity]struct{}, len(identities))
	components := make([][]MemberIdentity, 0)
	for _, identity := range identities {
		if _, exists := assigned[identity]; exists { continue }
		component := make([]MemberIdentity, 0)
		for _, candidate := range identities {
			if _, already := assigned[candidate]; already { continue }
			_, forward := reach[identity][candidate]
			_, backward := reach[candidate][identity]
			if forward && backward {
				assigned[candidate] = struct{}{}
				component = append(component, candidate)
			}
		}
		sortIdentities(component)
		components = append(components, component)
	}
	return components
}

func normalizedIdentityComponents(components [][]MemberIdentity) [][]MemberIdentity {
	result := make([][]MemberIdentity, len(components))
	for i, component := range components {
		result[i] = append([]MemberIdentity(nil), component...)
		sortIdentities(result[i])
	}
	sort.Slice(result, func(i, j int) bool {
		if len(result[i]) != len(result[j]) { return len(result[i]) < len(result[j]) }
		for k := range result[i] {
			if result[i][k] != result[j][k] { return result[i][k].String() < result[j][k].String() }
		}
		return false
	})
	return result
}

func TestIncrementalPlanComponentsMatchIndependentSCCOracle(t *testing.T) {
	cases := []struct {
		name, before, after string
	}{
		{"cycle created", "section Main; A = B; B = 1; C = A;", "section Main; A = B; B = A; C = A;"},
		{"cycle split", "section Main; A = B; B = A; C = A;", "section Main; A = B; B = 1; C = A;"},
		{"overlapping cycles", "section Main; A = B; B = A; C = D; D = C; E = 1;", "section Main; A = B; B = C; C = D; D = C; E = A;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oldProgram := parseDependencyProgram(t, tc.before)
			newProgram := parseDependencyProgram(t, tc.after)
			oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
			newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
			diff := CompareDependencyGraphs(oldGraph, newGraph)
			for _, kinds := range []MemberDependencyKind{MemberDependencyValue, MemberDependencyType, MemberDependencyValue | MemberDependencyType} {
				plan := diff.PlanIncrementalAnalysisByKind(oldGraph, newGraph, kinds)
				affected := identitySetFromMembers(newGraph, plan.AffectedMembers)
				want := make([][]MemberIdentity, 0)
				for _, component := range independentSCCPartition(newGraph, kinds) {
					intersects := false
					for _, identity := range component {
						if _, ok := affected[identity]; ok { intersects = true; break }
					}
					if intersects { want = append(want, component) }
				}
				if !reflect.DeepEqual(normalizedIdentityComponents(plan.Components), normalizedIdentityComponents(want)) {
					t.Fatalf("kinds %d SCC partition mismatch: got %#v, want %#v", kinds, normalizedIdentityComponents(plan.Components), normalizedIdentityComponents(want))
				}
				position := make(map[MemberIdentity]int)
				for index, component := range plan.Components {
					for _, identity := range component { position[identity] = index }
				}
				for member, node := range newGraph.Nodes {
					consumer, ok := newGraph.IdentityOf(member)
					if !ok { continue }
					for _, edge := range node.Edges {
						if edge.To == nil || edge.Kind&kinds == 0 { continue }
						dependency, ok := newGraph.IdentityOf(edge.To)
						if !ok { continue }
						consumerPosition, consumerScheduled := position[consumer]
						dependencyPosition, dependencyScheduled := position[dependency]
						if consumerScheduled && dependencyScheduled && dependencyPosition > consumerPosition {
							t.Fatalf("kinds %d schedule places dependency %s after consumer %s", kinds, dependency, consumer)
						}
					}
				}
			}
		})
	}
}

var _ = (*ast.SectionMember)(nil)
