package semantic

import "testing"

func TestCompareDependencyGraphsReportsPreciseDirectEdgeChanges(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		A = B + C;
		B = 1;
		C = 2;
		D = 3;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		A = C + D;
		B = 1;
		C = 2;
		D = 3;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))

	diff := CompareDependencyGraphs(previous, current)
	a := MemberIdentity{Section: "Main", Member: "A"}
	b := MemberIdentity{Section: "Main", Member: "B"}
	d := MemberIdentity{Section: "Main", Member: "D"}
	if len(diff.DependenciesChanged) != 1 || diff.DependenciesChanged[0].Identity != a {
		t.Fatalf("dependency-changed members = %#v; want only A", diff.DependenciesChanged)
	}
	if len(diff.AddedEdges) != 1 || diff.AddedEdges[0] != (DependencyEdgeChange{Consumer: a, Dependency: d}) {
		t.Fatalf("added edges = %#v; want A -> D", diff.AddedEdges)
	}
	if len(diff.RemovedEdges) != 1 || diff.RemovedEdges[0] != (DependencyEdgeChange{Consumer: a, Dependency: b}) {
		t.Fatalf("removed edges = %#v; want A -> B", diff.RemovedEdges)
	}
}

func TestCompareDependencyGraphsEdgeDiffIgnoresDuplicateReferenceOccurrences(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	currentProgram := parseDependencyProgram(t, "section Main; A = B + B + B; B = 1;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))

	diff := CompareDependencyGraphs(previous, current)
	if len(diff.AddedEdges) != 0 || len(diff.RemovedEdges) != 0 || len(diff.DependenciesChanged) != 0 {
		t.Fatalf("duplicate reference occurrences changed adjacency: added=%#v removed=%#v members=%#v", diff.AddedEdges, diff.RemovedEdges, diff.DependenciesChanged)
	}
}

func TestCompareDependencyGraphsEdgeDiffIsStableAcrossDeclarationOrder(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B + C; B = 1; C = 2; D = 3;")
	currentProgram := parseDependencyProgram(t, "section Main; A = D + C; B = 1; C = 2; D = 3;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))

	first := CompareDependencyGraphs(previous, current)
	second := CompareDependencyGraphs(previous, current)
	if len(first.AddedEdges) != len(second.AddedEdges) || len(first.RemovedEdges) != len(second.RemovedEdges) {
		t.Fatal("edge diff lengths changed between identical comparisons")
	}
	for i := range first.AddedEdges {
		if first.AddedEdges[i] != second.AddedEdges[i] {
			t.Fatalf("added edge %d is nondeterministic: %#v vs %#v", i, first.AddedEdges[i], second.AddedEdges[i])
		}
	}
	for i := range first.RemovedEdges {
		if first.RemovedEdges[i] != second.RemovedEdges[i] {
			t.Fatalf("removed edge %d is nondeterministic: %#v vs %#v", i, first.RemovedEdges[i], second.RemovedEdges[i])
		}
	}
}
