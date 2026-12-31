package semantic

import "testing"

func TestDependencyOrderByKindIsDependencyFirst(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		ValueRoot = ValueLeaf;
		ValueLeaf = 1;
		TypeRoot = type nullable (TypeLeaf);
		TypeLeaf = type number;
		MixedRoot = MixedLeaf + MixedType;
		MixedLeaf = 2;
		MixedType = type nullable (TypeLeaf);`)
	graph := BuildDependencyGraph(program, Resolve(program))

	assertOrder := func(label string, kinds MemberDependencyKind) {
		t.Helper()
		order := graph.DependencyOrderByKind(kinds)
		position := make(map[string]int)
		for componentIndex, component := range order {
			for _, member := range component {
				position[member.Name.Name] = componentIndex
			}
		}
		if len(position) != len(graph.Nodes) {
			t.Fatalf("%s schedule covers %d members, want %d", label, len(position), len(graph.Nodes))
		}
		for consumer, node := range graph.Nodes {
			for _, edge := range node.Edges {
				if edge.Kind&kinds == 0 {
					continue
				}
				if position[edge.To.Name.Name] > position[consumer.Name.Name] {
					t.Fatalf("%s schedule places %s before dependency %s", label, consumer.Name.Name, edge.To.Name.Name)
				}
			}
		}
	}
	assertOrder("value", MemberDependencyValue)
	assertOrder("type", MemberDependencyType)
	assertOrder("union", MemberDependencyValue|MemberDependencyType)
}

func TestDependencyOrderByKindKeepsMixedCycleLocalToUnion(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		A = B;
		B = type nullable (A);
		Independent = 1;`)
	graph := BuildDependencyGraph(program, Resolve(program))

	for _, kinds := range []MemberDependencyKind{MemberDependencyValue, MemberDependencyType} {
		order := graph.DependencyOrderByKind(kinds)
		for _, component := range order {
			if len(component) > 1 {
				t.Fatalf("single-kind schedule unexpectedly merged cross-kind cycle: %#v", component)
			}
		}
	}
	union := graph.DependencyOrderByKind(MemberDependencyValue | MemberDependencyType)
	foundCycle := false
	for _, component := range union {
		if len(component) == 2 {
			foundCycle = true
			if component[0].Name.Name != "A" || component[1].Name.Name != "B" {
				t.Fatalf("union cycle members = %s, %s", component[0].Name.Name, component[1].Name.Name)
			}
		}
	}
	if !foundCycle {
		t.Fatal("union schedule did not retain the mixed-kind SCC")
	}
}

func TestDependencyOrderByKindHandlesNilAndZeroKinds(t *testing.T) {
	var graph *DependencyGraph
	if got := graph.DependencyOrderByKind(MemberDependencyValue); len(got) != 0 {
		t.Fatalf("nil graph schedule = %#v, want nil", got)
	}
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph = BuildDependencyGraph(program, Resolve(program))
	if got := graph.DependencyOrderByKind(0); len(got) != 0 {
		t.Fatalf("zero-kind schedule = %#v, want nil", got)
	}
	if got := graph.DependencyOrderByKind(MemberDependencyValue); len(got) != 1 || len(got[0]) != 1 {
		t.Fatalf("isolated member schedule = %#v, want one singleton component", got)
	}
}
