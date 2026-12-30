package semantic

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseDependencyProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics: %v", diagnostics) }
	return program
}

func memberByName(t *testing.T, program *ast.Program, name string) *ast.SectionMember {
	t.Helper()
	for _, section := range program.Sections {
		for _, member := range section.Members {
			if member != nil && member.Name != nil && member.Name.Name == name { return member }
		}
	}
	t.Fatalf("member %q not found", name)
	return nil
}

func TestDependencyGraphBuildsDirectEdges(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + 1; B = 2; C = A;")
	resolution := Resolve(program)
	graph := BuildDependencyGraph(program, resolution)
	a, b, c := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C")
	if got := graph.Nodes[a].Dependencies; len(got) != 1 || got[0] != b { t.Fatalf("A dependencies = %#v; want B", got) }
	if got := graph.Nodes[c].Dependencies; len(got) != 1 || got[0] != a { t.Fatalf("C dependencies = %#v; want A", got) }
	if len(graph.CyclicComponents()) != 0 { t.Fatalf("unexpected cycles: %#v", graph.CyclicComponents()) }
}

func TestDependencyGraphFindsMutualCycleWithoutCallingItAnError(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cycles := graph.CyclicComponents()
	if len(cycles) != 1 || len(cycles[0]) != 3 { t.Fatalf("cycles = %#v; want one 3-member component", cycles) }
}

func TestDependencyGraphFindsSelfReference(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cycles := graph.CyclicComponents()
	if len(cycles) != 1 || len(cycles[0]) != 1 || cycles[0][0] != memberByName(t, program, "A") {
		t.Fatalf("cycles = %#v; want self-cycle", cycles)
	}
}

func TestDependencyGraphIncludesExplicitCrossSectionAccess(t *testing.T) {
	program := parseDependencyProgram(t, "section Source; Value = 1; section Consumer; Result = Source!Value;")
	graph := BuildDependencyGraph(program, Resolve(program))
	result, value := memberByName(t, program, "Result"), memberByName(t, program, "Value")
	if got := graph.Nodes[result].Dependencies; len(got) != 1 || got[0] != value { t.Fatalf("Result dependencies = %#v; want Source!Value", got) }
}

func TestDependencyGraphFollowsReferencesInsideLetInitializers(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = let local = B in local; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	if got := graph.Nodes[a].Dependencies; len(got) != 1 || got[0] != b { t.Fatalf("A dependencies = %#v; want B through let initializer", got) }
}

func TestDependencyGraphNilInputs(t *testing.T) {
	if got := BuildDependencyGraph(nil, nil); got == nil || len(got.Nodes) != 0 { t.Fatalf("nil graph = %#v", got) }
}


func TestDependencyGraphCanBeBuiltFromSemanticModel(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	model := BuildSemanticModel(program)
	resolution := Resolve(program)
	graph := BuildDependencyGraphFromModel(model, resolution)
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	if got := graph.Nodes[a].Dependencies; len(got) != 1 || got[0] != b {
		t.Fatalf("A dependencies = %#v; want B", got)
	}
	if got := BuildDependencyGraphFromModel(nil, resolution); got == nil || len(got.Nodes) != 0 {
		t.Fatalf("nil model graph = %#v", got)
	}
}


func TestDependencyGraphPreservesReferenceOccurrencesAndDeduplicatesAdjacency(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	node := graph.Nodes[a]
	if len(node.Dependencies) != 1 || node.Dependencies[0] != b {
		t.Fatalf("deduplicated dependencies = %#v; want one B edge", node.Dependencies)
	}
	if len(node.Edges) != 2 {
		t.Fatalf("reference occurrences = %d; want 2", len(node.Edges))
	}
	for index, edge := range node.Edges {
		if edge.To != b || edge.From == nil || edge.Explicit {
			t.Fatalf("edge %d = %#v; want ordinary reference to B", index, edge)
		}
	}
}

func TestDependencyGraphReverseClosureIsDeterministicAndDetached(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b, c, d := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C"), memberByName(t, program, "D")

	dependents := graph.DependentsOf(b)
	if len(dependents) != 1 || dependents[0] != a {
		t.Fatalf("direct dependents of B = %#v; want A", dependents)
	}
	dependents[0] = d
	if got := graph.DependentsOf(b); len(got) != 1 || got[0] != a {
		t.Fatalf("mutating returned dependents changed graph index: %#v", got)
	}

	affected := graph.AffectedByChanges(c, c, nil)
	want := []*ast.SectionMember{a, b, c, d}
	if len(affected) != len(want) {
		t.Fatalf("affected closure length = %d; want %d", len(affected), len(want))
	}
	for index := range want {
		if affected[index] != want[index] {
			t.Fatalf("affected[%d] = %v; want %v", index, affected[index].Name.Name, want[index].Name.Name)
		}
	}
}

func TestDependencyGraphExplicitEdgesRetainOccurrenceKind(t *testing.T) {
	program := parseDependencyProgram(t, "section Source; Value = 1; section Consumer; Result = Source!Value;")
	graph := BuildDependencyGraph(program, Resolve(program))
	result := memberByName(t, program, "Result")
	edges := graph.Nodes[result].Edges
	if len(edges) != 1 || !edges[0].Explicit || edges[0].To != memberByName(t, program, "Value") || edges[0].From != result.Value {
		t.Fatalf("explicit dependency edges = %#v", edges)
	}
}

func TestDependencyGraphDependencyOrderGroupsCyclesAndPlacesDependenciesFirst(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A; C = B; D = 1; E = C;")
	graph := BuildDependencyGraph(program, Resolve(program))
	order := graph.DependencyOrder()
	position := make(map[*ast.SectionMember]int)
	for index, component := range order {
		for _, member := range component {
			position[member] = index
		}
	}
	a, b, c, d, e := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C"), memberByName(t, program, "D"), memberByName(t, program, "E")
	if position[a] != position[b] {
		t.Fatalf("mutually recursive A and B split across components: %d, %d", position[a], position[b])
	}
	for _, pair := range [][2]*ast.SectionMember{{b, c}, {c, e}} {
		if position[pair[0]] >= position[pair[1]] {
			t.Fatalf("dependency %s is not before consumer %s", pair[0].Name.Name, pair[1].Name.Name)
		}
	}
	if _, exists := position[d]; !exists {
		t.Fatal("isolated member D is missing from dependency order")
	}
	second := graph.DependencyOrder()
	if len(second) != len(order) {
		t.Fatalf("repeated order has %d components; want %d", len(second), len(order))
	}
	for index := range order {
		if len(second[index]) != len(order[index]) {
			t.Fatalf("component %d changed size between calls", index)
		}
		for memberIndex := range order[index] {
			if second[index][memberIndex] != order[index][memberIndex] {
				t.Fatalf("component %d is not deterministic", index)
			}
		}
	}
}

func TestDependencyGraphDependencyOrderCoversEveryMemberOnceAndReturnsDetachedGroups(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A; C = B; D = D; E = C + D; F = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	order := graph.DependencyOrder()
	position := make(map[*ast.SectionMember]int)
	for componentIndex, component := range order {
		for _, member := range component {
			if previous, exists := position[member]; exists {
				t.Fatalf("member %s appears in components %d and %d", member.Name.Name, previous, componentIndex)
			}
			position[member] = componentIndex
		}
	}
	if len(position) != len(graph.Nodes) {
		t.Fatalf("dependency order contains %d members; graph has %d", len(position), len(graph.Nodes))
	}
	for consumer, node := range graph.Nodes {
		for _, dependency := range node.Dependencies {
			if position[dependency] > position[consumer] {
				t.Fatalf("dependency %s scheduled after consumer %s", dependency.Name.Name, consumer.Name.Name)
			}
		}
	}
	if len(order) == 0 || len(order[0]) == 0 {
		t.Fatal("dependency order unexpectedly empty")
	}
	order[0][0] = nil
	second := graph.DependencyOrder()
	for _, component := range second {
		for _, member := range component {
			if member == nil {
				t.Fatal("mutating returned component changed graph scheduling state")
			}
		}
	}
}

func TestDependencyGraphDependencyOrderNilGraph(t *testing.T) {
	var graph *DependencyGraph
	if got := graph.DependencyOrder(); got != nil {
		t.Fatalf("nil graph dependency order = %#v; want nil", got)
	}
}

func BenchmarkDependencyGraphDependencyOrder(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			var source strings.Builder
			source.WriteString("section Main; ")
			for index := 0; index < size; index++ {
				if index+1 < size {
					fmt.Fprintf(&source, "M%d = M%d + 1; ", index, index+1)
				} else {
					fmt.Fprintf(&source, "M%d = 1; ", index)
				}
			}
			program, diagnostics := parser.Parse(source.String())
			if len(diagnostics) != 0 {
				b.Fatalf("parse benchmark program: %v", diagnostics)
			}
			graph := BuildDependencyGraph(program, Resolve(program))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = graph.DependencyOrder()
			}
		})
	}
}


func TestDependencyGraphForwardAndReverseAdjacencyAreExactMirrors(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		A = B + C + B;
		B = D;
		C = D;
		D = 1;
		E = A + C;`)
	graph := BuildDependencyGraph(program, Resolve(program))

	// Compare edge multiplicities rather than only membership: the adjacency
	// representation is deduplicated even when an expression references a
	// declaration multiple times.
	for consumer, node := range graph.Nodes {
		seen := make(map[*ast.SectionMember]bool, len(node.Dependencies))
		for _, dependency := range node.Dependencies {
			if dependency == nil {
				t.Fatalf("consumer %s has a nil forward dependency", consumer.Name.Name)
			}
			if seen[dependency] {
				t.Fatalf("consumer %s repeats dependency %s in adjacency", consumer.Name.Name, dependency.Name.Name)
			}
			seen[dependency] = true
			count := 0
			for _, dependent := range graph.DependentsOf(dependency) {
				if dependent == consumer {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("edge %s -> %s occurs %d times in reverse adjacency; want exactly once", consumer.Name.Name, dependency.Name.Name, count)
			}
		}
	}

	for dependency := range graph.Nodes {
		dependents := graph.DependentsOf(dependency)
		for index, consumer := range dependents {
			if consumer == nil {
				t.Fatalf("dependency %s has nil reverse consumer", dependency.Name.Name)
			}
			if index > 0 && dependents[index-1].GetSpan().Start.Offset > consumer.GetSpan().Start.Offset {
				t.Fatalf("reverse consumers of %s are not in source order", dependency.Name.Name)
			}
			node := graph.Nodes[consumer]
			found := false
			for _, forward := range node.Dependencies {
				if forward == dependency {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("reverse edge %s <- %s has no matching forward edge", dependency.Name.Name, consumer.Name.Name)
			}
		}
	}
}

func TestDependencyGraphManualAdjacencyFallbackMatchesIndexedClosure(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = A;")
	built := BuildDependencyGraph(program, Resolve(program))
	a, b, c, d := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C"), memberByName(t, program, "D")

	manual := &DependencyGraph{Nodes: built.Nodes, Components: built.Components}
	for _, member := range []*ast.SectionMember{a, b, c, d} {
		indexed := built.DependentsOf(member)
		fallback := manual.DependentsOf(member)
		if len(indexed) != len(fallback) {
			t.Fatalf("%s fallback dependents = %#v; indexed = %#v", member.Name.Name, fallback, indexed)
		}
		for index := range indexed {
			if indexed[index] != fallback[index] {
				t.Fatalf("%s fallback dependent[%d] = %s; indexed = %s", member.Name.Name, index, fallback[index].Name.Name, indexed[index].Name.Name)
			}
		}
	}
	indexedClosure := built.AffectedByChanges(c)
	fallbackClosure := manual.AffectedByChanges(c)
	if len(indexedClosure) != len(fallbackClosure) {
		t.Fatalf("fallback closure length = %d; indexed = %d", len(fallbackClosure), len(indexedClosure))
	}
	for index := range indexedClosure {
		if indexedClosure[index] != fallbackClosure[index] {
			t.Fatalf("fallback closure[%d] = %s; indexed = %s", index, fallbackClosure[index].Name.Name, indexedClosure[index].Name.Name)
		}
	}
}


func TestDependencyOrderUsesDetachedPrecomputedSchedule(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + C; B = 1; C = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if graph == nil || graph.dependencyOrder == nil {
		t.Fatal("built graph did not precompute its dependency schedule")
	}
	first := graph.DependencyOrder()
	if len(first) != 3 {
		t.Fatalf("schedule has %d components; want 3", len(first))
	}
	first[0][0] = nil
	first[1] = nil
	second := graph.DependencyOrder()
	if len(second) != 3 || len(second[0]) != 1 || second[0][0] == nil || len(second[1]) != 1 || second[1][0] == nil {
		t.Fatalf("caller mutation corrupted cached schedule: %#v", second)
	}
}

func TestDependencyOrderManualGraphRetainsOnDemandFallback(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	members := program.Sections[0].Members
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			members[0]: {Member: members[0], Dependencies: []*ast.SectionMember{members[1]}},
			members[1]: {Member: members[1]},
		},
	}
	first := graph.DependencyOrder()
	second := graph.DependencyOrder()
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("manual graph schedules = %#v and %#v; want two components", first, second)
	}
	if first[0][0] != members[1] || second[0][0] != members[1] {
		t.Fatalf("manual graph fallback lost dependency-first order: %#v", first)
	}
}

func TestDependencyGraphIdentityCountMatchesDetachedMemberLookup(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; A = 3;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cases := []struct {
		identity MemberIdentity
		want int
	}{
		{MemberIdentity{Section: "Main", Member: "A"}, 2},
		{MemberIdentity{Section: "Main", Member: "B"}, 1},
		{MemberIdentity{Section: "Main", Member: "Missing"}, 0},
	}
	for _, test := range cases {
		got := graph.IdentityCount(test.identity)
		if got != test.want {
			t.Errorf("IdentityCount(%v) = %d; want %d", test.identity, got, test.want)
		}
		if members := graph.MembersWithIdentity(test.identity); len(members) != got {
			t.Errorf("MembersWithIdentity(%v) returned %d; IdentityCount returned %d", test.identity, len(members), got)
		}
	}
	var nilGraph *DependencyGraph
	if got := nilGraph.IdentityCount(MemberIdentity{Section: "Main", Member: "A"}); got != 0 {
		t.Fatalf("nil graph IdentityCount = %d; want 0", got)
	}
}


func TestDependencyGraphCloneSnapshotDetachesGraphOwnedCollections(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	graph := BuildDependencyGraph(program, Resolve(program))
	clone := graph.CloneSnapshot()
	if clone == nil { t.Fatal("clone is nil") }
	if len(clone.Nodes) != len(graph.Nodes) { t.Fatalf("clone nodes=%d, original=%d", len(clone.Nodes), len(graph.Nodes)) }

	var member *ast.SectionMember
	for candidate := range graph.Nodes { member = candidate; break }
	originalNode, cloneNode := graph.Nodes[member], clone.Nodes[member]
	if cloneNode == originalNode { t.Fatal("node pointer was shared") }
	if len(originalNode.Dependencies) > 0 {
		cloneNode.Dependencies[0] = nil
		if graph.Nodes[member].Dependencies[0] == nil { t.Fatal("dependency slice aliases original") }
	}
	if len(clone.dependencyOrder) > 0 && len(clone.dependencyOrder[0]) > 0 {
		original := graph.dependencyOrder[0][0]
		clone.dependencyOrder[0][0] = nil
		if graph.dependencyOrder[0][0] != original { t.Fatal("schedule slice aliases original") }
	}
	clone.Components = append(clone.Components, []*ast.SectionMember{nil})
	if len(clone.Components) == len(graph.Components) {
		t.Fatal("component outer slice aliases original")
	}
	for dependency, dependents := range clone.reverseDependencies {
		if len(dependents) == 0 { continue }
		original := graph.reverseDependencies[dependency][0]
		dependents[0] = nil
		if graph.reverseDependencies[dependency][0] != original { t.Fatal("reverse index slice aliases original") }
		break
	}
	for identity, members := range clone.identityMembers {
		if len(members) == 0 { continue }
		original := graph.identityMembers[identity][0]
		members[0] = nil
		if graph.identityMembers[identity][0] != original { t.Fatal("identity index slice aliases original") }
		break
	}
	if got := clone.DependencyOrder(); len(got) != len(graph.DependencyOrder()) {
		t.Fatalf("clone schedule length=%d, original=%d", len(got), len(graph.DependencyOrder()))
	}
}

func TestDependencyGraphCloneSnapshotNilAndManualGraph(t *testing.T) {
	var graph *DependencyGraph
	if graph.CloneSnapshot() != nil { t.Fatal("nil graph clone should be nil") }
	manual := &DependencyGraph{Nodes: map[*ast.SectionMember]*DependencyNode{}}
	clone := manual.CloneSnapshot()
	if clone == nil || clone.Nodes == nil { t.Fatalf("manual empty graph clone = %#v", clone) }
	if len(clone.Nodes) != 0 { t.Fatalf("manual clone nodes = %d", len(clone.Nodes)) }
}


func TestDependencyGraphCloneSnapshotPreservesNodeMetadata(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: b, Dependencies: []*ast.SectionMember{b}},
		},
		Components: [][]*ast.SectionMember{{a}},
	}
	clone := graph.CloneSnapshot()
	if clone == graph || clone.Nodes[a] == graph.Nodes[a] {
		t.Fatal("snapshot must own a distinct graph and node record")
	}
	if clone.Nodes[a].Member != b {
		t.Fatalf("cloned node member = %p; want original node metadata %p", clone.Nodes[a].Member, b)
	}
	clone.Nodes[a].Dependencies[0] = a
	if graph.Nodes[a].Dependencies[0] != b {
		t.Fatal("mutating cloned dependencies changed the source graph")
	}
}

func TestDependencyGraphCyclicComponentsToleratesNilNodeRecords(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	a := memberByName(t, program, "A")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{a: nil},
		Components: [][]*ast.SectionMember{{a}},
	}
	if cycles := graph.CyclicComponents(); len(cycles) != 0 {
		t.Fatalf("cycles = %#v; nil node record cannot establish a self-cycle", cycles)
	}
	graph.Nodes[a] = &DependencyNode{Member: a, Dependencies: []*ast.SectionMember{a}}
	if cycles := graph.CyclicComponents(); len(cycles) != 1 || len(cycles[0]) != 1 || cycles[0][0] != a {
		t.Fatalf("cycles = %#v; want the explicit self-cycle", cycles)
	}
}


func TestDependencyGraphSCCIgnoresNilAndDanglingNodes(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			nil: nil,
			a: {Member: a, Dependencies: []*ast.SectionMember{nil, c}},
			b: nil,
		},
	}

	components := stronglyConnectedComponents(graph)
	if len(components) != 1 || len(components[0]) != 1 || components[0][0] != a {
		t.Fatalf("SCCs = %#v; want only valid node A", components)
	}
	order := graph.DependencyOrder()
	if len(order) != 1 || len(order[0]) != 1 || order[0][0] != a {
		t.Fatalf("dependency order = %#v; want only valid node A", order)
	}
	if cycles := graph.CyclicComponents(); len(cycles) != 0 {
		t.Fatalf("cycles = %#v; dangling edge must not create a cycle", cycles)
	}
}

func TestDependencyGraphSCCPreservesCyclesAmongValidNodesWithDanglingEdges(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a, Dependencies: []*ast.SectionMember{b, c}},
			b: {Member: b, Dependencies: []*ast.SectionMember{a}},
			c: {Member: c},
		},
	}
	components := stronglyConnectedComponents(graph)
	if len(components) != 2 {
		t.Fatalf("SCC count = %d; want cyclic A/B and isolated C: %#v", len(components), components)
	}
	graph.Components = components
	cycles := graph.CyclicComponents()
	if len(cycles) != 1 || len(cycles[0]) != 2 {
		t.Fatalf("cycles = %#v; want valid A/B cycle only", cycles)
	}
	order := graph.DependencyOrder()
	if len(order) != 2 {
		t.Fatalf("dependency order = %#v; want two components", order)
	}
}


func TestDependencyGraphCyclicComponentsSkipsMalformedComponents(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a, Dependencies: []*ast.SectionMember{a}},
		},
		Components: [][]*ast.SectionMember{{nil, a}, {b, a}, {a}},
	}
	cycles := graph.CyclicComponents()
	if len(cycles) != 1 || len(cycles[0]) != 1 || cycles[0][0] != a {
		t.Fatalf("cycles = %#v; want only the valid self-cycle", cycles)
	}
}


func TestDependencyGraphAffectedByChangesFiltersMalformedReverseIndex(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a},
			b: {Member: b},
		},
		reverseDependencies: map[*ast.SectionMember][]*ast.SectionMember{
			a: {nil, c, b, b},
		},
	}
	affected := graph.AffectedByChanges(a)
	if len(affected) != 2 || affected[0] != a || affected[1] != b {
		t.Fatalf("affected members = %#v; want A and B only", affected)
	}
}


func TestDependencyGraphDependentsOfFiltersStaleReverseIndex(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a},
			b: {Member: b},
		},
		reverseDependencies: map[*ast.SectionMember][]*ast.SectionMember{
			c: {nil, b, b, a},
		},
	}
	got := graph.DependentsOf(c)
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("dependents = %#v; want valid unique A and B in source order", got)
	}
}

func TestDependencyGraphIdentityQueriesFilterStaleMembers(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	identity := MemberIdentity{Section: "Main", Member: "A"}
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a},
			b: {Member: b},
		},
		identityMembers: map[MemberIdentity][]*ast.SectionMember{
			identity: {nil, a, c, a},
		},
	}
	got := graph.MembersWithIdentity(identity)
	if len(got) != 1 || got[0] != a {
		t.Fatalf("identity members = %#v; want only valid A", got)
	}
	if count := graph.IdentityCount(identity); count != 1 {
		t.Fatalf("identity count = %d; want 1", count)
	}
	affected := graph.AffectedByIdentities(identity)
	if len(affected) != 1 || affected[0] != a {
		t.Fatalf("affected by identity = %#v; want only A", affected)
	}
}


func TestDependencyGraphIdentityOfRejectsStaleMemberEntries(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	identity := MemberIdentity{Section: "Main", Member: "B"}
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{a: {Member: a}},
		memberIdentities: map[*ast.SectionMember]MemberIdentity{b: identity},
	}
	if got, ok := graph.IdentityOf(b); ok {
		t.Fatalf("IdentityOf(stale member) = %v, true; want false", got)
	}
	graph.Nodes[b] = &DependencyNode{Member: b}
	if got, ok := graph.IdentityOf(b); !ok || got != identity {
		t.Fatalf("IdentityOf(valid member) = %v, %v; want %v, true", got, ok, identity)
	}
}


func TestDependencyGraphDependencyOrderRepairsStaleCachedMembership(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1; C = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b, c := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C")
	delete(graph.Nodes, b)

	order := graph.DependencyOrder()
	seen := make(map[*ast.SectionMember]int)
	for _, component := range order {
		for _, member := range component {
			if member == nil {
				t.Fatal("schedule contains nil member")
			}
			seen[member]++
			if seen[member] > 1 {
				t.Fatalf("member %s appears more than once", member.Name.Name)
			}
		}
	}
	if len(seen) != 2 || seen[a] != 1 || seen[c] != 1 || seen[b] != 0 {
		t.Fatalf("schedule membership = %#v; want only A and C", seen)
	}
}

func TestDependencyScheduleCoverageRejectsDuplicateAndDanglingMembers(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	graph := &DependencyGraph{Nodes: map[*ast.SectionMember]*DependencyNode{
		a: {Member: a},
		b: {Member: b},
	}}
	cases := []struct {
		name string
		order [][]*ast.SectionMember
	}{
		{name: "duplicate", order: [][]*ast.SectionMember{{a}, {a, b}}},
		{name: "dangling", order: [][]*ast.SectionMember{{a}, {nil}}},
		{name: "missing", order: [][]*ast.SectionMember{{a}}},
		{name: "empty component", order: [][]*ast.SectionMember{{a}, {}}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if dependencyScheduleCoversGraph(graph, test.order) {
				t.Fatalf("schedule %#v unexpectedly passed coverage validation", test.order)
			}
		})
	}
}


func TestDependencyGraphValidateAcceptsBuiltGraphAndNilReceiver(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + B; B = 1; C = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if err := graph.Validate(); err != nil {
		t.Fatalf("built graph validation failed: %v", err)
	}
	var nilGraph *DependencyGraph
	if err := nilGraph.Validate(); err != nil {
		t.Fatalf("nil graph validation failed: %v", err)
	}
}

func TestDependencyGraphValidateRejectsMalformedGraphStructures(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	base := BuildDependencyGraph(program, Resolve(program))
	tests := []struct {
		name string
		mutate func(*DependencyGraph)
	}{
		{name: "nil node key", mutate: func(g *DependencyGraph) { g.Nodes[nil] = nil }},
		{name: "nil node record", mutate: func(g *DependencyGraph) { g.Nodes[a] = nil }},
		{name: "nil dependency", mutate: func(g *DependencyGraph) { g.Nodes[a].Dependencies = []*ast.SectionMember{nil} }},
		{name: "dangling dependency", mutate: func(g *DependencyGraph) { g.Nodes[a].Dependencies = []*ast.SectionMember{{}} }},
		{name: "duplicate dependency", mutate: func(g *DependencyGraph) { g.Nodes[a].Dependencies = []*ast.SectionMember{b, b} }},
		{name: "missing occurrence edge", mutate: func(g *DependencyGraph) { g.Nodes[a].Edges = nil }},
		{name: "stale reverse index", mutate: func(g *DependencyGraph) { g.reverseDependencies[a] = nil }},
		{name: "stale identity member", mutate: func(g *DependencyGraph) { g.identityMembers[MemberIdentity{Section: "Main", Member: "A"}] = []*ast.SectionMember{memberByName(t, program, "B")} }},
		{name: "stale reverse identity", mutate: func(g *DependencyGraph) { g.memberIdentities[memberByName(t, program, "A")] = MemberIdentity{Section: "Main", Member: "Missing"} }},
		{name: "incomplete components", mutate: func(g *DependencyGraph) { g.Components = [][]*ast.SectionMember{{a}} }},
		{name: "incomplete schedule", mutate: func(g *DependencyGraph) { g.dependencyOrder = [][]*ast.SectionMember{{a}} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			graph := base.CloneSnapshot()
			test.mutate(graph)
			if err := graph.Validate(); err == nil {
				t.Fatal("Validate() unexpectedly accepted malformed graph")
			}
		})
	}
}

func TestDependencyGraphValidateDetectsDependencyScheduleOrderViolation(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	graph.dependencyOrder = [][]*ast.SectionMember{{a}, {b}}
	if err := graph.Validate(); err == nil {
		t.Fatal("Validate() accepted a consumer scheduled before its dependency")
	}
}

func TestDependencyGraphCloneSnapshotPreservesNilAndEmptyCollections(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	a := memberByName(t, program, "A")
	b := &ast.SectionMember{Name: &ast.Identifier{Name: "Missing"}}
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a, Dependencies: nil, Edges: []DependencyEdge{}},
		},
		reverseDependencies: map[*ast.SectionMember][]*ast.SectionMember{a: nil, b: {}},
		identityMembers: map[MemberIdentity][]*ast.SectionMember{{Section: "Main", Member: "Empty"}: {}},
		memberIdentities: map[*ast.SectionMember]MemberIdentity{},
		Components: [][]*ast.SectionMember{{a}},
		dependencyOrder: [][]*ast.SectionMember{{a}},
	}
	clone := graph.CloneSnapshot()
	if clone.Nodes[a].Dependencies != nil {
		t.Fatal("nil dependency slice was not preserved")
	}
	if clone.Nodes[a].Edges == nil {
		t.Fatal("non-nil empty edge slice became nil")
	}
	if _, exists := clone.reverseDependencies[a]; !exists || clone.reverseDependencies[a] != nil {
		t.Fatal("nil reverse-index value was not preserved")
	}
	if clone.reverseDependencies[b] == nil {
		t.Fatal("non-nil empty reverse-index value became nil")
	}
	if clone.identityMembers == nil || clone.memberIdentities == nil {
		t.Fatal("non-nil empty identity maps were not preserved")
	}
	if members, exists := clone.identityMembers[MemberIdentity{Section: "Main", Member: "Empty"}]; !exists || members == nil {
		t.Fatal("non-nil empty identity-index value became nil")
	}
	if err := clone.Validate(); err != nil {
		t.Fatalf("cloned graph validation failed: %v", err)
	}
}


func TestDependencyGraphCloneSnapshotPreservesNilAndEmptyOuterContainers(t *testing.T) {
	nilGraph := &DependencyGraph{}
	nilClone := nilGraph.CloneSnapshot()
	if nilClone.Nodes != nil || nilClone.Components != nil || nilClone.dependencyOrder != nil {
		t.Fatal("nil graph containers were not preserved")
	}

	emptyGraph := &DependencyGraph{
		Nodes: make(map[*ast.SectionMember]*DependencyNode),
		Components: make([][]*ast.SectionMember, 0),
		dependencyOrder: make([][]*ast.SectionMember, 0),
		reverseDependencies: make(map[*ast.SectionMember][]*ast.SectionMember),
		identityMembers: make(map[MemberIdentity][]*ast.SectionMember),
		memberIdentities: make(map[*ast.SectionMember]MemberIdentity),
	}
	emptyClone := emptyGraph.CloneSnapshot()
	if emptyClone.Nodes == nil || emptyClone.Components == nil || emptyClone.dependencyOrder == nil {
		t.Fatal("non-nil empty graph containers became nil")
	}
	if emptyClone.reverseDependencies == nil || emptyClone.identityMembers == nil || emptyClone.memberIdentities == nil {
		t.Fatal("non-nil empty index maps became nil")
	}
}


func TestDependencyGraphValidateRejectsIncorrectSCCPartitions(t *testing.T) {
	t.Run("merged independent members", func(t *testing.T) {
		program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
		graph := BuildDependencyGraph(program, Resolve(program))
		a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
		graph.Components = [][]*ast.SectionMember{{a, b}}
		if err := graph.Validate(); err == nil {
			t.Fatal("Validate() accepted merged independent SCCs")
		}
	})
	t.Run("split cyclic members", func(t *testing.T) {
		program := parseDependencyProgram(t, "section Main; A = B; B = A; C = 1;")
		graph := BuildDependencyGraph(program, Resolve(program))
		a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
		graph.dependencyOrder = [][]*ast.SectionMember{{a}, {b}, {memberByName(t, program, "C")}}
		if err := graph.Validate(); err == nil {
			t.Fatal("Validate() accepted a schedule that split one cyclic SCC")
		}
	})
}

func TestDependencyPartitionsEqualIgnoresComponentAndMemberOrder(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A; C = 1;")
	a, b, c := memberByName(t, program, "A"), memberByName(t, program, "B"), memberByName(t, program, "C")
	expected := [][]*ast.SectionMember{{a, b}, {c}}
	actual := [][]*ast.SectionMember{{c}, {b, a}}
	if !dependencyPartitionsEqual(expected, actual) {
		t.Fatal("equivalent SCC partitions were treated as different")
	}
}


func scanAffectedByChanges(graph *DependencyGraph, changed ...*ast.SectionMember) []*ast.SectionMember {
	if graph == nil {
		return nil
	}
	seen := make(map[*ast.SectionMember]struct{})
	queue := make([]*ast.SectionMember, 0, len(changed))
	for _, member := range changed {
		if member == nil || graph.Nodes[member] == nil {
			continue
		}
		if _, exists := seen[member]; exists {
			continue
		}
		seen[member] = struct{}{}
		queue = append(queue, member)
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		current := queue[cursor]
		for consumer, node := range graph.Nodes {
			if consumer == nil || node == nil {
				continue
			}
			for _, dependency := range node.Dependencies {
				if dependency != current {
					continue
				}
				if _, exists := seen[consumer]; !exists {
					seen[consumer] = struct{}{}
					queue = append(queue, consumer)
				}
				break
			}
		}
	}
	sort.Slice(queue, func(i, j int) bool {
		return queue[i].GetSpan().Start.Offset < queue[j].GetSpan().Start.Offset
	})
	return queue
}

func TestDependencyGraphIndexedInvalidationMatchesForwardScanOracle(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + C; B = D; C = D; D = E; E = A; F = C; G = F + B; H = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	members := make([]*ast.SectionMember, 0, len(graph.Nodes))
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
		members = append(members, memberByName(t, program, name))
	}
	for _, root := range members {
		for _, second := range members {
			indexed := graph.AffectedByChanges(root, second, root, nil)
			want := scanAffectedByChanges(graph, root, second, root, nil)
			if len(indexed) != len(want) {
				t.Fatalf("roots %s,%s: indexed closure length=%d, scan=%d", root.Name.Name, second.Name.Name, len(indexed), len(want))
			}
			for index := range want {
				if indexed[index] != want[index] {
					t.Fatalf("roots %s,%s: indexed[%d]=%s, scan=%s", root.Name.Name, second.Name.Name, index, indexed[index].Name.Name, want[index].Name.Name)
				}
			}
		}
	}
}

func TestDependencyGraphValidateRejectsReverseIndexOmissionsAndExtras(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = A;")
	b, c, d := memberByName(t, program, "B"), memberByName(t, program, "C"), memberByName(t, program, "D")
	tests := []struct {
		name string
		mutate func(*DependencyGraph)
	}{
		{name: "missing consumer", mutate: func(g *DependencyGraph) { g.reverseDependencies[b] = nil }},
		{name: "wrong consumer", mutate: func(g *DependencyGraph) { g.reverseDependencies[b] = []*ast.SectionMember{d} }},
		{name: "extra reverse edge", mutate: func(g *DependencyGraph) { g.reverseDependencies[c] = append(g.reverseDependencies[c], d) }},
		{name: "missing reverse key", mutate: func(g *DependencyGraph) { delete(g.reverseDependencies, c) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			graph := BuildDependencyGraph(program, Resolve(program)).CloneSnapshot()
			test.mutate(graph)
			if err := graph.Validate(); err == nil {
				t.Fatal("Validate() accepted inconsistent reverse dependency index")
			}
		})
	}
}

func TestDependencyGraphManualFallbackMatchesForwardScanOracle(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = A; E = D;")
	built := BuildDependencyGraph(program, Resolve(program))
	manual := &DependencyGraph{Nodes: built.Nodes}
	for _, rootName := range []string{"A", "B", "C", "D", "E"} {
		root := memberByName(t, program, rootName)
		got := manual.AffectedByChanges(root)
		want := scanAffectedByChanges(manual, root)
		if len(got) != len(want) {
			t.Fatalf("root %s: fallback closure length=%d, scan=%d", rootName, len(got), len(want))
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("root %s: fallback[%d]=%s, scan=%s", rootName, index, got[index].Name.Name, want[index].Name.Name)
			}
		}
	}
}


func TestDependencyOrderRebuildsCacheAfterSameMembershipTopologyChange(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	before := graph.DependencyOrder()
	if len(before) != 2 || before[0][0] != b || before[1][0] != a {
		t.Fatalf("initial order = %#v; want B before A", before)
	}
	// Keep exactly the same node membership while removing the dependency.
	graph.Nodes[a].Dependencies = nil
	graph.Nodes[a].Edges = nil
	after := graph.DependencyOrder()
	if len(after) != 2 || after[0][0] != a || after[1][0] != b {
		t.Fatalf("order after topology change = %#v; want source-ordered A then B", after)
	}
	if len(graph.Components) != 2 || len(graph.Components[0]) != 1 || graph.Components[0][0] != a {
		t.Fatalf("SCC cache was not refreshed: %#v", graph.Components)
	}
}

func TestCyclicComponentsRefreshesAfterCycleIntroduction(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	if cycles := graph.CyclicComponents(); len(cycles) != 0 {
		t.Fatalf("initial graph unexpectedly cyclic: %#v", cycles)
	}
	graph.Nodes[a].Dependencies = []*ast.SectionMember{b}
	graph.Nodes[b].Dependencies = []*ast.SectionMember{a}
	cycles := graph.CyclicComponents()
	if len(cycles) != 1 || len(cycles[0]) != 2 {
		t.Fatalf("cycles after topology mutation = %#v; want one two-member cycle", cycles)
	}
	order := graph.DependencyOrder()
	if len(order) != 1 || len(order[0]) != 2 {
		t.Fatalf("schedule after cycle introduction = %#v; want one SCC", order)
	}
}


func BenchmarkIncrementalPlanVsFullGraphRebuild(b *testing.B) {
	for _, size := range []int{100, 500, 1000} {
		for _, density := range []int{1, 10, 50} {
			name := fmt.Sprintf("members=%d/edit-density=%d%%", size, density)
			b.Run(name, func(b *testing.B) {
				var oldSource, newSource strings.Builder
				oldSource.Grow(size * 32)
				newSource.Grow(size * 32)
				oldSource.WriteString("section Main; ")
				newSource.WriteString("section Main; ")
				changedCount := size * density / 100
				if changedCount == 0 {
					changedCount = 1
				}
				firstChanged := size - changedCount
				for index := 0; index < size; index++ {
					if index+1 < size {
						fmt.Fprintf(&oldSource, "M%d = M%d + 1; ", index, index+1)
						increment := 1
						if index >= firstChanged {
							increment = 2
						}
						fmt.Fprintf(&newSource, "M%d = M%d + %d; ", index, index+1, increment)
					} else {
						fmt.Fprintf(&oldSource, "M%d = 1; ", index)
						value := 1
						if index >= firstChanged {
							value = 2
						}
						fmt.Fprintf(&newSource, "M%d = %d; ", index, value)
					}
				}
				oldProgram, oldDiagnostics := parser.Parse(oldSource.String())
				if len(oldDiagnostics) != 0 {
					b.Fatalf("parse old benchmark program: %v", oldDiagnostics)
				}
				newProgram, newDiagnostics := parser.Parse(newSource.String())
				if len(newDiagnostics) != 0 {
					b.Fatalf("parse new benchmark program: %v", newDiagnostics)
				}
				oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
				newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))

				b.Run("incremental-plan", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						diff := CompareDependencyGraphs(oldGraph, newGraph)
						_ = diff.PlanIncrementalAnalysisWithOptions(oldGraph, newGraph, IncrementalAnalysisOptions{})
					}
				})
				b.Run("incremental-plan-with-paths", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						diff := CompareDependencyGraphs(oldGraph, newGraph)
						_ = diff.PlanIncrementalAnalysis(oldGraph, newGraph)
					}
				})
				b.Run("full-graph-rebuild", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						_ = BuildDependencyGraph(newProgram, Resolve(newProgram))
					}
				})
			})
		}
	}
}


func TestDependencyGraphCloneSnapshotSharesReadOnlyASTReferences(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	clone := graph.CloneSnapshot()
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	if clone.Nodes[a].Member != graph.Nodes[a].Member || clone.Nodes[b].Member != graph.Nodes[b].Member {
		t.Fatal("snapshot should retain the original AST declaration references")
	}
	if len(graph.Nodes[b].Edges) == 0 || len(clone.Nodes[b].Edges) == 0 {
		t.Fatal("expected occurrence-level edge for B -> A")
	}
	if clone.Nodes[b].Edges[0].From != graph.Nodes[b].Edges[0].From {
		t.Fatal("snapshot should share edge source AST references")
	}
	if clone.Nodes[b].Edges[0].To != graph.Nodes[b].Edges[0].To {
		t.Fatal("snapshot should share dependency target declaration references")
	}
}

func TestDependencyGraphValidateDiagnosesTopologyEditWithStaleIndexes(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program)).CloneSnapshot()
	a := memberByName(t, program, "A")
	graph.Nodes[a].Dependencies = nil
	graph.Nodes[a].Edges = nil
	if err := graph.Validate(); err == nil {
		t.Fatal("Validate() accepted edited topology with stale derived indexes")
	}
}


func TestDependencyOrderRefreshDoesNotRepairReverseIndex(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program)).CloneSnapshot()
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	graph.Nodes[a].Dependencies = nil
	graph.Nodes[a].Edges = nil

	// Topology-derived SCC and schedule caches can refresh independently.
	order := graph.DependencyOrder()
	if len(order) != 2 || order[0][0] != a || order[1][0] != b {
		t.Fatalf("refreshed dependency order = %#v; want source-ordered independent members", order)
	}
	// The reverse index is a separate derived structure and must not be
	// mistaken for refreshed merely because DependencyOrder succeeded.
	if err := graph.Validate(); err == nil {
		t.Fatal("Validate() accepted stale reverse index after schedule refresh")
	}
}


func TestRebuildDependencyGraphPublishesConsistentNewSnapshot(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1; D = 4;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	if err := previous.Validate(); err != nil {
		t.Fatalf("previous graph invalid before rebuild: %v", err)
	}

	currentProgram := parseDependencyProgram(t, "section Main; A = C; B = 2; C = 3;")
	current, diff, err := RebuildDependencyGraph(previous, currentProgram, Resolve(currentProgram))
	if err != nil {
		t.Fatalf("RebuildDependencyGraph() error = %v", err)
	}
	if current == nil || current == previous {
		t.Fatal("rebuild must return a distinct snapshot")
	}
	if err := current.Validate(); err != nil {
		t.Fatalf("rebuilt graph is invalid: %v", err)
	}
	if err := previous.Validate(); err != nil {
		t.Fatalf("rebuild mutated previous snapshot: %v", err)
	}

	if len(diff.Added) != 1 || diff.Added[0].Identity != (MemberIdentity{Section: "Main", Member: "C"}) {
		t.Fatalf("added changes = %#v; want C", diff.Added)
	}
	if len(diff.Removed) != 1 || diff.Removed[0].Identity != (MemberIdentity{Section: "Main", Member: "D"}) {
		t.Fatalf("removed changes = %#v; want D", diff.Removed)
	}
	if len(diff.Modified) != 2 {
		t.Fatalf("modified changes = %#v; want A and B", diff.Modified)
	}
	if len(diff.DependenciesChanged) != 1 || diff.DependenciesChanged[0].Identity != (MemberIdentity{Section: "Main", Member: "A"}) {
		t.Fatalf("dependency changes = %#v; want A", diff.DependenciesChanged)
	}

	a := memberByName(t, currentProgram, "A")
	c := memberByName(t, currentProgram, "C")
	if got := current.Nodes[a].Dependencies; len(got) != 1 || got[0] != c {
		t.Fatalf("rebuilt A dependencies = %#v; want C", got)
	}
}

func TestRebuildDependencyGraphWithNilPreviousProducesInitialSnapshot(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	current, diff, err := RebuildDependencyGraph(nil, program, Resolve(program))
	if err != nil {
		t.Fatalf("RebuildDependencyGraph() error = %v", err)
	}
	if err := current.Validate(); err != nil {
		t.Fatalf("initial snapshot invalid: %v", err)
	}
	if len(diff.Added) != 1 || diff.Added[0].Identity != (MemberIdentity{Section: "Main", Member: "A"}) {
		t.Fatalf("initial diff = %#v; want one added A", diff)
	}
}


func TestRebuildDependencyGraphMatchesIndependentFullBuildAcrossTransitions(t *testing.T) {
	tests := []struct {
		name string
		previous string
		current string
	}{
		{
			name: "declaration add and remove",
			previous: "section Main; A = 1; B = 2;",
			current: "section Main; A = 1; C = 3;",
		},
		{
			name: "dependency rewire",
			previous: "section Main; A = B; B = 1; C = 2;",
			current: "section Main; A = C; B = 1; C = 2;",
		},
		{
			name: "cycle introduction",
			previous: "section Main; A = 1; B = 2;",
			current: "section Main; A = B; B = A;",
		},
		{
			name: "cycle removal",
			previous: "section Main; A = B; B = A;",
			current: "section Main; A = 1; B = A;",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previousProgram := parseDependencyProgram(t, test.previous)
			previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
			currentProgram := parseDependencyProgram(t, test.current)
			current, _, err := RebuildDependencyGraph(previous, currentProgram, Resolve(currentProgram))
			if err != nil {
				t.Fatalf("RebuildDependencyGraph() error = %v", err)
			}

			independentProgram := parseDependencyProgram(t, test.current)
			independent := BuildDependencyGraph(independentProgram, Resolve(independentProgram))
			if err := independent.Validate(); err != nil {
				t.Fatalf("independent full build invalid: %v", err)
			}
			if diff := CompareDependencyGraphs(current, independent); len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged)+len(diff.Ambiguous)+len(diff.AddedEdges)+len(diff.RemovedEdges) != 0 {
				t.Fatalf("rebuilt snapshot differs from independent full build: %#v", diff)
			}
			if err := previous.Validate(); err != nil {
				t.Fatalf("previous snapshot changed during rebuild: %v", err)
			}
		})
	}
}


func TestDependencyGraphSnapshotVersionsAndCloneIdentity(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if graph.SnapshotVersion() == 0 {
		t.Fatal("builder-created snapshot must have a non-zero version")
	}
	clone := graph.CloneSnapshot()
	if clone.SnapshotVersion() != graph.SnapshotVersion() {
		t.Fatalf("clone version = %d; want preserved version %d", clone.SnapshotVersion(), graph.SnapshotVersion())
	}

	independentProgram := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	independent := BuildDependencyGraph(independentProgram, Resolve(independentProgram))
	if independent.SnapshotVersion() == graph.SnapshotVersion() {
		t.Fatal("independent build must receive a distinct snapshot version")
	}
	if (&DependencyGraph{}).SnapshotVersion() != 0 {
		t.Fatal("manually assembled graph must remain unversioned")
	}
}

func TestIncrementalAnalysisPlanRejectsStaleSnapshots(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A;")
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysisWithOptions(oldGraph, newGraph, IncrementalAnalysisOptions{})

	if err := plan.ValidateSnapshots(oldGraph, newGraph); err != nil {
		t.Fatalf("plan should accept its source snapshots: %v", err)
	}
	if err := plan.ValidateSnapshots(oldGraph.CloneSnapshot(), newGraph.CloneSnapshot()); err != nil {
		t.Fatalf("plan should accept clones of the same snapshots: %v", err)
	}

	equivalentProgram := parseDependencyProgram(t, "section Main; A = 2; B = A;")
	equivalentButNew := BuildDependencyGraph(equivalentProgram, Resolve(equivalentProgram))
	if err := plan.ValidateSnapshots(oldGraph, equivalentButNew); err == nil {
		t.Fatal("plan should reject a separately built equivalent current snapshot")
	}
	if err := plan.ValidateSnapshots(nil, newGraph); err == nil {
		t.Fatal("plan should reject missing previous snapshot")
	}
}


func TestIncrementalAnalysisPlanCanValidateTargetWithoutPreviousGraph(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newProgram := parseDependencyProgram(t, "section Main; A = 2;")
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysisWithOptions(oldGraph, newGraph, IncrementalAnalysisOptions{})

	if err := plan.ValidateCurrentSnapshot(newGraph); err != nil {
		t.Fatalf("target snapshot should be accepted: %v", err)
	}
	if err := plan.ValidateCurrentSnapshot(newGraph.CloneSnapshot()); err != nil {
		t.Fatalf("clone of target snapshot should be accepted: %v", err)
	}
	otherProgram := parseDependencyProgram(t, "section Main; A = 2;")
	otherGraph := BuildDependencyGraph(otherProgram, Resolve(otherProgram))
	if err := plan.ValidateCurrentSnapshot(otherGraph); err == nil {
		t.Fatal("independent equivalent target snapshot should be rejected")
	}
	if err := plan.ValidateCurrentSnapshot(nil); err == nil {
		t.Fatal("nil target snapshot should be rejected")
	}
}


func TestIncrementalAnalysisPlansBecomeStaleAcrossEditSession(t *testing.T) {
	sources := []string{
		"section Main; A = 1; B = A;",
		"section Main; A = 2; B = A;",
		"section Main; A = 2; B = C; C = 3;",
		"section Main; A = B; B = C; C = 3;",
		"section Main; A = B; B = 4; C = 3;",
	}
	build := func(source string) *DependencyGraph {
		program := parseDependencyProgram(t, source)
		return BuildDependencyGraph(program, Resolve(program))
	}

	current := build(sources[0])
	var retained []IncrementalAnalysisPlan
	for index := 1; index < len(sources); index++ {
		next := build(sources[index])
		diff := CompareDependencyGraphs(current, next)
		plan := diff.PlanIncrementalAnalysisWithOptions(current, next, IncrementalAnalysisOptions{})
		if err := plan.ValidateSnapshots(current, next); err != nil {
			t.Fatalf("transition %d plan rejected its source pair: %v", index, err)
		}
		retained = append(retained, plan)

		for oldIndex, oldPlan := range retained[:len(retained)-1] {
			if err := oldPlan.ValidateCurrentSnapshot(next); err == nil {
				t.Fatalf("plan from earlier transition %d unexpectedly accepted snapshot from transition %d", oldIndex+1, index)
			}
		}
		current = next
	}
	if len(retained) != len(sources)-1 {
		t.Fatalf("retained plans = %d; want %d", len(retained), len(sources)-1)
	}
}

func TestDependencyGraphCyclicComponentsReturnsDetachedGroups(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A; C = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	first := graph.CyclicComponents()
	if len(first) != 1 || len(first[0]) != 2 {
		t.Fatalf("cycles = %#v; want one two-member cycle", first)
	}

	first[0][0] = nil
	first[0] = append(first[0], memberByName(t, program, "C"))
	second := graph.CyclicComponents()
	if len(second) != 1 || len(second[0]) != 2 {
		t.Fatalf("mutating returned cycles changed subsequent result: %#v", second)
	}
	for _, member := range second[0] {
		if member == nil || member.Name.Name == "C" {
			t.Fatalf("mutating returned cycle changed graph component membership: %#v", second)
		}
	}
	if len(graph.Components) != 2 || len(graph.Components[0]) != 2 {
		t.Fatalf("mutating returned cycle changed graph's component cache: %#v", graph.Components)
	}
}
