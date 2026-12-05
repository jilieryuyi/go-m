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


func TestDependencyGraphDiffAffectedComponentsPreserveSCCAndOrder(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		A = B;
		B = A;
		C = B;
		D = 1;
		E = D + 1;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		A = B + 1;
		B = A;
		C = B;
		D = 1;
		E = D + 1;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)

	components := diff.AffectedComponents(previous, current)
	if len(components) != 2 {
		t.Fatalf("affected components = %#v; want SCC(A,B), then C", components)
	}
	first := make(map[MemberIdentity]bool)
	for _, identity := range components[0] { first[identity] = true }
	a := MemberIdentity{Section: "Main", Member: "A"}
	b := MemberIdentity{Section: "Main", Member: "B"}
	c := MemberIdentity{Section: "Main", Member: "C"}
	d := MemberIdentity{Section: "Main", Member: "D"}
	if len(first) != 2 || !first[a] || !first[b] {
		t.Fatalf("first component = %#v; want complete A/B SCC", components[0])
	}
	if len(components[1]) != 1 || components[1][0] != c {
		t.Fatalf("second component = %#v; want C", components[1])
	}
	for _, component := range components {
		for _, identity := range component {
			if identity == d { t.Fatal("unaffected D leaked into invalidation schedule") }
		}
	}
	components[0][0] = d
	again := diff.AffectedComponents(previous, current)
	for _, component := range again {
		for _, identity := range component {
			if identity == d { t.Fatal("caller mutation corrupted subsequent schedule") }
		}
	}
}

func TestDependencyGraphDiffAffectedComponentsRetainsConsumersOfRemovedMembers(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1; C = A; D = 9;")
	currentProgram := parseDependencyProgram(t, "section Main; A = Missing; C = A; D = 9;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)

	components := diff.AffectedComponents(previous, current)
	var got []MemberIdentity
	for _, component := range components { got = append(got, component...) }
	want := []MemberIdentity{
		{Section: "Main", Member: "A"},
		{Section: "Main", Member: "C"},
	}
	if len(got) != len(want) {
		t.Fatalf("affected identities = %#v; want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("affected[%d] = %s; want %s", index, got[index], want[index])
		}
	}
}

func TestDependencyGraphDiffAffectedComponentsNilAndEmpty(t *testing.T) {
	var diff DependencyGraphDiff
	if got := diff.AffectedComponents(nil, nil); got != nil {
		t.Fatalf("nil graph schedule = %#v; want nil", got)
	}
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if got := diff.AffectedComponents(graph, graph); len(got) != 0 {
		t.Fatalf("empty diff schedule = %#v; want empty", got)
	}
}


func TestDiffDependencyIdentitiesMergesSortedUniqueSets(t *testing.T) {
	previous := []MemberIdentity{
		{Section: "A", Member: "B"},
		{Section: "A", Member: "B"},
		{Section: "A", Member: "D"},
		{Section: "B", Member: "A"},
	}
	current := []MemberIdentity{
		{Section: "A", Member: "C"},
		{Section: "A", Member: "C"},
		{Section: "B", Member: "A"},
		{Section: "B", Member: "Z"},
	}
	added, removed := diffDependencyIdentities(previous, current)
	if len(added) != 2 || added[0] != (MemberIdentity{Section: "A", Member: "C"}) || added[1] != (MemberIdentity{Section: "B", Member: "Z"}) {
		t.Fatalf("added = %#v; want A!C and B!Z", added)
	}
	if len(removed) != 2 || removed[0] != (MemberIdentity{Section: "A", Member: "B"}) || removed[1] != (MemberIdentity{Section: "A", Member: "D"}) {
		t.Fatalf("removed = %#v; want A!B and A!D", removed)
	}
}


func TestDependencyGraphDiffEmptyAffectedMembersReturnsNil(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = A + 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if got := (DependencyGraphDiff{}).AffectedMembers(graph, graph); len(got) != 0 {
		t.Fatalf("empty diff affected %d members; want none", len(got))
	}
	if got := (DependencyGraphDiff{}).AffectedComponents(graph, graph); len(got) != 0 {
		t.Fatalf("empty diff affected %d components; want none", len(got))
	}
}

func TestCompareDependencyGraphsSameGraphFastPath(t *testing.T) {
	program := parseDependencyProgram(t, `section Main; A = B + 1; B = 2;`)
	graph := BuildDependencyGraph(program, Resolve(program))
	diff := CompareDependencyGraphs(graph, graph)
	if len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged)+len(diff.Ambiguous)+len(diff.AddedEdges)+len(diff.RemovedEdges) != 0 {
		t.Fatalf("self diff = %+v; want no changes", diff)
	}
}

func TestCompareDependencyGraphsSameGraphPreservesAmbiguousIdentities(t *testing.T) {
	program := parseDependencyProgram(t, `section Main; A = 1; A = 2; B = 3;`)
	graph := BuildDependencyGraph(program, Resolve(program))
	diff := CompareDependencyGraphs(graph, graph)
	want := []MemberIdentity{{Section: "Main", Member: "A"}}
	if len(diff.Ambiguous) != len(want) {
		t.Fatalf("self diff ambiguous = %#v; want %#v", diff.Ambiguous, want)
	}
	for index := range want {
		if diff.Ambiguous[index] != want[index] {
			t.Fatalf("ambiguous[%d] = %s; want %s", index, diff.Ambiguous[index], want[index])
		}
	}
	if len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged)+len(diff.AddedEdges)+len(diff.RemovedEdges) != 0 {
		t.Fatalf("self diff reported changes for duplicate graph: %+v", diff)
	}
}

func TestCompareDependencyGraphsClassifiesMemberModificationReasons(t *testing.T) {
	tests := []struct {
		name string
		previous string
		current string
		want MemberModificationKind
	}{
		{
			name: "value expression",
			previous: "section Main; A = 1;",
			current: "section Main; A = 2;",
			want: MemberValueChanged,
		},
		{
			name: "attributes",
			previous: "section Main; [Tag = 1] A = 1;",
			current: "section Main; [Tag = 2] A = 1;",
			want: MemberAttributesChanged,
		},
		{
			name: "shared declaration flag",
			previous: "section Main; A = 1;",
			current: "section Main; shared A = 1;",
			want: MemberSharedFlagChanged,
		},
		{
			name: "value and shared flag",
			previous: "section Main; A = 1;",
			current: "section Main; shared A = 2;",
			want: MemberValueChanged | MemberSharedFlagChanged,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previousProgram := parseDependencyProgram(t, test.previous)
			currentProgram := parseDependencyProgram(t, test.current)
			previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
			current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
			diff := CompareDependencyGraphs(previous, current)
			if len(diff.Modified) != 1 { t.Fatalf("modified = %#v, want one member", diff.Modified) }
			if diff.Modified[0].ModificationKinds != test.want {
				t.Fatalf("modification kinds = %b, want %b", diff.Modified[0].ModificationKinds, test.want)
			}
		})
	}
}

func TestCompareDependencyGraphsIgnoresSourceMovementWhenClassifyingChanges(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	currentProgram := parseDependencyProgram(t, "section Main; B = 2; A = 1;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	if len(diff.Modified) != 0 { t.Fatalf("source movement marked members modified: %#v", diff.Modified) }
}
