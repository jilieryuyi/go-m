package semantic

import (
	"sort"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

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
	for _, identity := range components[0] {
		first[identity] = true
	}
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
			if identity == d {
				t.Fatal("unaffected D leaked into invalidation schedule")
			}
		}
	}
	components[0][0] = d
	again := diff.AffectedComponents(previous, current)
	for _, component := range again {
		for _, identity := range component {
			if identity == d {
				t.Fatal("caller mutation corrupted subsequent schedule")
			}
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
	for _, component := range components {
		got = append(got, component...)
	}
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
		name     string
		previous string
		current  string
		want     MemberModificationKind
	}{
		{
			name:     "value expression",
			previous: "section Main; A = 1;",
			current:  "section Main; A = 2;",
			want:     MemberValueChanged,
		},
		{
			name:     "quoted identifier form",
			previous: "section Main; A = 1;",
			current:  "section Main; #\"A\" = 1;",
			want:     MemberNameFormChanged,
		},
		{
			name:     "attributes",
			previous: "section Main; [Tag = 1] A = 1;",
			current:  "section Main; [Tag = 2] A = 1;",
			want:     MemberAttributesChanged,
		},
		{
			name:     "shared declaration flag",
			previous: "section Main; A = 1;",
			current:  "section Main; shared A = 1;",
			want:     MemberSharedFlagChanged,
		},
		{
			name:     "value and shared flag",
			previous: "section Main; A = 1;",
			current:  "section Main; shared A = 2;",
			want:     MemberValueChanged | MemberSharedFlagChanged,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previousProgram := parseDependencyProgram(t, test.previous)
			currentProgram := parseDependencyProgram(t, test.current)
			previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
			current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
			diff := CompareDependencyGraphs(previous, current)
			if len(diff.Modified) != 1 {
				t.Fatalf("modified = %#v, want one member", diff.Modified)
			}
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
	if len(diff.Modified) != 0 {
		t.Fatalf("source movement marked members modified: %#v", diff.Modified)
	}
}

func TestPlanIncrementalAnalysisCombinesChangesAndDependencySchedule(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1; C = A; D = 9;")
	currentProgram := parseDependencyProgram(t, "section Main; A = B + 1; B = A; C = A; D = 9;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	plan := diff.PlanIncrementalAnalysis(previous, current)

	if len(plan.Diff.Modified) != 2 ||
		plan.Diff.Modified[0].Identity != (MemberIdentity{Section: "Main", Member: "A"}) ||
		plan.Diff.Modified[1].Identity != (MemberIdentity{Section: "Main", Member: "B"}) {
		t.Fatalf("plan diff modifications = %#v, want A and B", plan.Diff.Modified)
	}
	if len(plan.AffectedMembers) != 3 {
		t.Fatalf("affected members = %d, want A, B and C", len(plan.AffectedMembers))
	}
	if len(plan.Components) != 2 {
		t.Fatalf("components = %#v, want SCC(A,B), then C", plan.Components)
	}
	if len(plan.CyclicComponents) != 1 || len(plan.CyclicComponents[0]) != 2 {
		t.Fatalf("cyclic components = %#v, want SCC(A,B)", plan.CyclicComponents)
	}
	for _, identity := range plan.CyclicComponents[0] {
		if identity != (MemberIdentity{Section: "Main", Member: "A"}) && identity != (MemberIdentity{Section: "Main", Member: "B"}) {
			t.Fatalf("unexpected cyclic identity %s", identity)
		}
	}
}

func TestPlanIncrementalAnalysisEmptyAndNilGraphs(t *testing.T) {
	var diff DependencyGraphDiff
	if plan := diff.PlanIncrementalAnalysis(nil, nil); len(plan.AffectedMembers)+len(plan.Components)+len(plan.CyclicComponents) != 0 {
		t.Fatalf("nil plan = %#v, want empty", plan)
	}
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if plan := diff.PlanIncrementalAnalysis(graph, graph); len(plan.AffectedMembers)+len(plan.Components)+len(plan.CyclicComponents) != 0 {
		t.Fatalf("empty diff plan = %#v, want empty", plan)
	}
}

func TestPlanIncrementalAnalysisDetachesDiffSlices(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	member := graph.DependencyOrder()[0][0]
	identity, _ := graph.IdentityOf(member)
	diff := DependencyGraphDiff{
		Added:      []MemberChange{{Identity: identity, Kind: MemberAdded}},
		Ambiguous:  []MemberIdentity{identity},
		AddedEdges: []DependencyEdgeChange{{Consumer: identity, Dependency: identity}},
	}
	plan := diff.PlanIncrementalAnalysis(nil, graph)
	plan.Diff.Added[0].Kind = MemberRemoved
	plan.Diff.Ambiguous[0].Member = "mutated"
	plan.Diff.AddedEdges[0].Consumer.Member = "mutated"
	if diff.Added[0].Kind != MemberAdded || diff.Ambiguous[0] != identity || diff.AddedEdges[0].Consumer != identity {
		t.Fatal("mutating plan diff slices changed the original diff")
	}
}

func TestDependencyGraphDiffChangedIdentitiesIsSortedUniqueAndDetached(t *testing.T) {
	a := MemberIdentity{Section: "A", Member: "A"}
	b := MemberIdentity{Section: "A", Member: "B"}
	c := MemberIdentity{Section: "B", Member: "C"}
	diff := DependencyGraphDiff{
		Added:               []MemberChange{{Identity: c}, {Identity: a}},
		Removed:             []MemberChange{{Identity: b}},
		Modified:            []MemberChange{{Identity: a}},
		DependenciesChanged: []MemberChange{{Identity: c}},
		Ambiguous:           []MemberIdentity{{Section: "Z", Member: "Duplicate"}},
		AddedEdges:          []DependencyEdgeChange{{Consumer: a, Dependency: b}},
	}
	got := diff.ChangedIdentities()
	want := []MemberIdentity{a, b, c}
	if len(got) != len(want) {
		t.Fatalf("changed identities = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("changed identities[%d] = %s, want %s", i, got[i], want[i])
		}
	}
	got[0].Member = "mutated"
	again := diff.ChangedIdentities()
	if again[0] != a {
		t.Fatalf("returned identities alias internal state: %#v", again)
	}
}

func TestDependencyGraphDiffChangedIdentitiesEmpty(t *testing.T) {
	if got := (DependencyGraphDiff{}).ChangedIdentities(); len(got) != 0 {
		t.Fatalf("empty diff identities = %#v, want empty", got)
	}
}

func TestDependencyGraphDiffChangeSummariesMergeReasonsAndEdges(t *testing.T) {
	a := MemberIdentity{Section: "Main", Member: "A"}
	b := MemberIdentity{Section: "Main", Member: "B"}
	c := MemberIdentity{Section: "Main", Member: "C"}
	diff := DependencyGraphDiff{
		Modified:            []MemberChange{{Identity: a, Kind: MemberModified, ModificationKinds: MemberValueChanged}},
		DependenciesChanged: []MemberChange{{Identity: a, Kind: MemberDependenciesChanged}},
		Added:               []MemberChange{{Identity: c, Kind: MemberAdded}},
		AddedEdges:          []DependencyEdgeChange{{Consumer: a, Dependency: c}, {Consumer: a, Dependency: c}},
		RemovedEdges:        []DependencyEdgeChange{{Consumer: a, Dependency: b}},
	}
	got := diff.ChangeSummaries()
	if len(got) != 2 || got[0].Identity != a || got[1].Identity != c {
		t.Fatalf("summaries = %#v; want sorted A and C", got)
	}
	first := got[0]
	if len(first.Kinds) != 2 || first.Kinds[0] != MemberDependenciesChanged || first.Kinds[1] != MemberModified {
		t.Fatalf("A kinds = %#v", first.Kinds)
	}
	if first.ModificationKinds != MemberValueChanged {
		t.Fatalf("A modification flags = %b", first.ModificationKinds)
	}
	if len(first.AddedDependencies) != 1 || first.AddedDependencies[0] != c {
		t.Fatalf("A added dependencies = %#v", first.AddedDependencies)
	}
	if len(first.RemovedDependencies) != 1 || first.RemovedDependencies[0] != b {
		t.Fatalf("A removed dependencies = %#v", first.RemovedDependencies)
	}
	first.AddedDependencies[0] = b
	again := diff.ChangeSummaries()
	if again[0].AddedDependencies[0] != c {
		t.Fatal("summary dependency slices are not detached")
	}
}

func TestDependencyGraphDiffChangeSummariesEdgeOnlyAndEmpty(t *testing.T) {
	a := MemberIdentity{Section: "Main", Member: "A"}
	b := MemberIdentity{Section: "Main", Member: "B"}
	diff := DependencyGraphDiff{AddedEdges: []DependencyEdgeChange{{Consumer: a, Dependency: b}}}
	got := diff.ChangeSummaries()
	if len(got) != 1 || len(got[0].Kinds) != 1 || got[0].Kinds[0] != MemberDependenciesChanged {
		t.Fatalf("edge-only summary = %#v", got)
	}
	if got := (DependencyGraphDiff{}).ChangeSummaries(); len(got) != 0 {
		t.Fatalf("empty summaries = %#v", got)
	}
}

func TestDependencyGraphDiffInvalidationPathsExplainOldAndNewClosures(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		A = B + 1;
		B = A;
		C = B;
		D = B;
		Independent = 9;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		A = 1;
		B = A;
		C = B;
		D = B;
		Independent = 9;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	paths := diff.InvalidationPaths(previous, current)
	root := MemberIdentity{Section: "Main", Member: "A"}
	b := MemberIdentity{Section: "Main", Member: "B"}
	c := MemberIdentity{Section: "Main", Member: "C"}
	d := MemberIdentity{Section: "Main", Member: "D"}
	found := map[string]bool{}
	for _, path := range paths {
		if path.Root != root {
			continue
		}
		if path.Snapshot == InvalidationPrevious {
			switch path.Affected {
			case root:
				found["old:A"] = len(path.Path) == 1
			case b:
				found["old:B"] = len(path.Path) == 2 && path.Path[1] == b
			case c:
				found["old:C"] = len(path.Path) == 3 && path.Path[1] == b && path.Path[2] == c
			case d:
				found["old:D"] = len(path.Path) == 3 && path.Path[1] == b && path.Path[2] == d
			}
		}
		if path.Snapshot == InvalidationCurrent && path.Affected == root {
			found["new:A"] = len(path.Path) == 1
		}
	}
	for _, key := range []string{"old:A", "old:B", "old:C", "old:D", "new:A"} {
		if !found[key] {
			t.Errorf("missing or incorrect invalidation path %q: %#v", key, paths)
		}
	}
}

func TestDependencyGraphDiffInvalidationPathsAreDeterministicDetachedAndCycleSafe(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = B; B = A; C = A;")
	newProgram := parseDependencyProgram(t, "section Main; A = B + 1; B = A; C = A;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	first := diff.InvalidationPaths(oldGraph, newGraph)
	second := diff.InvalidationPaths(oldGraph, newGraph)
	if len(first) != len(second) {
		t.Fatalf("path counts differ: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Snapshot != second[i].Snapshot || first[i].Root != second[i].Root || first[i].Affected != second[i].Affected || len(first[i].Path) != len(second[i].Path) {
			t.Fatalf("path %d is nondeterministic: %#v vs %#v", i, first[i], second[i])
		}
		for j := range first[i].Path {
			if first[i].Path[j] != second[i].Path[j] {
				t.Fatalf("path %d step %d differs", i, j)
			}
		}
	}
	if len(first) == 0 {
		t.Fatal("expected invalidation paths")
	}
	first[0].Path[0].Member = "mutated"
	again := diff.InvalidationPaths(oldGraph, newGraph)
	if again[0].Path[0].Member == "mutated" {
		t.Fatal("returned path aliases subsequent results")
	}
}

func TestDependencyGraphDiffInvalidationPathsSkipAmbiguousAndNilGraphs(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; A = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	diff := DependencyGraphDiff{Modified: []MemberChange{{Identity: MemberIdentity{Section: "Main", Member: "A"}}}}
	if got := diff.InvalidationPaths(graph, nil); len(got) != 0 {
		t.Fatalf("ambiguous paths = %#v, want none", got)
	}
	if got := diff.InvalidationPaths(nil, nil); len(got) != 0 {
		t.Fatalf("nil graph paths = %#v, want none", got)
	}
}

func TestPlanIncrementalAnalysisIncludesInvalidationProvenance(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	currentProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = B;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	plan := diff.PlanIncrementalAnalysis(previous, current)
	if len(plan.InvalidationPaths) == 0 {
		t.Fatal("incremental plan omitted invalidation provenance")
	}
	found := false
	for _, path := range plan.InvalidationPaths {
		if path.Snapshot == InvalidationCurrent &&
			path.Root == (MemberIdentity{Section: "Main", Member: "A"}) &&
			path.Affected == (MemberIdentity{Section: "Main", Member: "C"}) &&
			len(path.Path) == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("plan lacks current A -> B -> C provenance: %#v", plan.InvalidationPaths)
	}
	plan.InvalidationPaths[0].Path[0].Member = "mutated"
	again := diff.PlanIncrementalAnalysis(previous, current)
	for _, path := range again.InvalidationPaths {
		if len(path.Path) > 0 && path.Path[0].Member == "mutated" {
			t.Fatal("mutating plan invalidation paths changed subsequent plan")
		}
	}
}

func TestPlanIncrementalAnalysisEmptyHasNoInvalidationPaths(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	plan := (DependencyGraphDiff{}).PlanIncrementalAnalysis(graph, graph)
	if len(plan.InvalidationPaths) != 0 {
		t.Fatalf("empty plan paths = %#v", plan.InvalidationPaths)
	}
}

func TestValidateIncrementalAnalysisPlanAcceptsConsistentPlan(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = B;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if !validation.Valid() {
		t.Fatalf("valid plan rejected: %+v", validation)
	}
}

func TestValidateIncrementalAnalysisPlanFindsMissingProvenanceAndSchedule(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = B;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	plan.InvalidationPaths = nil
	plan.Components = nil
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if len(validation.MissingInvalidationPaths) != 3 || len(validation.MissingSchedule) != 3 {
		t.Fatalf("validation missed omissions: %+v", validation)
	}
	if validation.Valid() {
		t.Fatal("incomplete plan reported valid")
	}
}

func TestValidateIncrementalAnalysisPlanRejectsForgedAndUnexpectedPaths(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = 9;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = 9;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	forged := InvalidationPath{
		Snapshot: InvalidationCurrent,
		Root:     MemberIdentity{Section: "Main", Member: "A"},
		Affected: MemberIdentity{Section: "Main", Member: "C"},
		Path:     []MemberIdentity{{Section: "Main", Member: "A"}, {Section: "Main", Member: "C"}},
	}
	unexpected := InvalidationPath{
		Snapshot: InvalidationCurrent,
		Root:     MemberIdentity{Section: "Main", Member: "A"},
		Affected: MemberIdentity{Section: "Main", Member: "B"},
		Path:     []MemberIdentity{{Section: "Main", Member: "A"}, {Section: "Main", Member: "B"}},
	}
	plan.InvalidationPaths = append(plan.InvalidationPaths, forged, unexpected)
	// B remains in the schedule and provenance but is deliberately removed
	// from the worklist to model an internally inconsistent plan.
	plan.AffectedMembers = plan.AffectedMembers[:1]
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if len(validation.InvalidPaths) != 1 || len(validation.UnexpectedInvalidationPaths) != 1 {
		t.Fatalf("forged or unexpected path not diagnosed: %+v", validation)
	}
}

func TestValidateIncrementalAnalysisPlanDetectsDuplicateSchedule(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	plan.Components = append(plan.Components, append([]MemberIdentity(nil), plan.Components[0]...))
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if len(validation.DuplicateScheduled) == 0 {
		t.Fatalf("duplicate schedule not diagnosed: %+v", validation)
	}
}

func TestValidateIncrementalAnalysisPlanNilAndEmpty(t *testing.T) {
	validation := ValidateIncrementalAnalysisPlan(nil, nil, IncrementalAnalysisPlan{})
	if !validation.Valid() {
		t.Fatalf("empty nil plan invalid: %+v", validation)
	}
}

func TestValidateIncrementalAnalysisPlanDetectsWrongDependencyOrder(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = B;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	if len(plan.Components) < 2 {
		t.Fatalf("expected multiple components: %#v", plan.Components)
	}
	for left, right := 0, len(plan.Components)-1; left < right; left, right = left+1, right-1 {
		plan.Components[left], plan.Components[right] = plan.Components[right], plan.Components[left]
	}
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if !validation.ScheduleMismatch {
		t.Fatalf("reordered dependency schedule was not diagnosed: %+v", validation)
	}
}

func TestInvalidationPathsManualGraphWithoutReverseIndex(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B;")
	built := BuildDependencyGraph(program, Resolve(program))
	manual := *built
	manual.reverseDependencies = nil
	diff := DependencyGraphDiff{Modified: []MemberChange{{
		Identity: MemberIdentity{Section: "Main", Member: "A"},
		Kind:     MemberModified,
	}}}
	paths := diff.InvalidationPaths(&manual, &manual)
	found := false
	for _, path := range paths {
		if path.Snapshot == InvalidationCurrent &&
			path.Affected == (MemberIdentity{Section: "Main", Member: "C"}) &&
			len(path.Path) == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("manual graph fallback omitted A -> B -> C path: %#v", paths)
	}
}

func TestInvalidationMembersMatchPathClosureAndAreDeterministic(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B; D = A; E = 9;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A; C = B; D = A; E = 9;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	members := diff.InvalidationMembers(oldGraph, newGraph)
	paths := diff.InvalidationPaths(oldGraph, newGraph)
	fromPaths := make(map[MemberIdentity]struct{})
	for _, path := range paths {
		fromPaths[path.Affected] = struct{}{}
	}
	if len(members) != len(fromPaths) {
		t.Fatalf("summary has %d members, path closure has %d", len(members), len(fromPaths))
	}
	for index, identity := range members {
		if _, exists := fromPaths[identity]; !exists {
			t.Fatalf("summary contains %v absent from path closure", identity)
		}
		if index > 0 && !identityLess(members[index-1], identity) {
			t.Fatalf("summary is not strictly sorted: %#v", members)
		}
	}
	again := diff.InvalidationMembers(oldGraph, newGraph)
	for index := range members {
		if members[index] != again[index] {
			t.Fatalf("nondeterministic result at %d", index)
		}
	}
}

func TestInvalidationMembersHandlesCyclesAndManualGraphs(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A; C = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	manual := *graph
	manual.reverseDependencies = nil
	diff := DependencyGraphDiff{Modified: []MemberChange{{Identity: MemberIdentity{Section: "Main", Member: "A"}}}}
	got := invalidationMembersForGraph(&manual, diff.ChangedIdentities())
	want := []MemberIdentity{{Section: "Main", Member: "A"}, {Section: "Main", Member: "B"}, {Section: "Main", Member: "C"}}
	if len(got) != len(want) {
		t.Fatalf("members = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("members = %#v, want %#v", got, want)
		}
	}
}

func TestInvalidationMembersPropagatesPreviousClosureIntoCurrentGraph(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = 1; B = A;")
	currentProgram := parseDependencyProgram(t, "section Main; B = 1; C = B;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	// Model removal of A. B was downstream of A in the previous snapshot and
	// is now the entry point for a new downstream chain in the current graph.
	diff := DependencyGraphDiff{Removed: []MemberChange{{Identity: MemberIdentity{Section: "Main", Member: "A"}}}}
	got := diff.InvalidationMembers(previous, current)
	want := []MemberIdentity{
		{Section: "Main", Member: "A"},
		{Section: "Main", Member: "B"},
		{Section: "Main", Member: "C"},
	}
	if len(got) != len(want) {
		t.Fatalf("members = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("members = %#v, want %#v", got, want)
		}
	}
}

func TestPlanIncrementalAnalysisOptionsOmitPathsButPreserveSchedule(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1; C = A; D = 9;")
	currentProgram := parseDependencyProgram(t, "section Main; A = B + 1; B = A; C = A; D = 9;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	full := diff.PlanIncrementalAnalysis(previous, current)
	light := diff.PlanIncrementalAnalysisWithOptions(previous, current, IncrementalAnalysisOptions{})
	if len(full.InvalidationPaths) == 0 {
		t.Fatal("full plan should retain detailed paths for backward compatibility")
	}
	if len(light.InvalidationPaths) != 0 {
		t.Fatalf("light plan unexpectedly contains %d paths", len(light.InvalidationPaths))
	}
	if len(full.AffectedMembers) != len(light.AffectedMembers) || len(full.Components) != len(light.Components) || len(full.CyclicComponents) != len(light.CyclicComponents) {
		t.Fatalf("light plan changed scheduling shape: full=%#v light=%#v", full, light)
	}
	for i := range full.Components {
		if len(full.Components[i]) != len(light.Components[i]) {
			t.Fatalf("component %d length differs", i)
		}
		for j := range full.Components[i] {
			if full.Components[i][j] != light.Components[i][j] {
				t.Fatalf("component %d differs", i)
			}
		}
	}
	withPaths := diff.PlanIncrementalAnalysisWithOptions(previous, current, IncrementalAnalysisOptions{IncludeInvalidationPaths: true})
	if len(withPaths.InvalidationPaths) != len(full.InvalidationPaths) {
		t.Fatalf("explicit path option got %d paths, legacy got %d", len(withPaths.InvalidationPaths), len(full.InvalidationPaths))
	}
}

func TestPlanIncrementalAnalysisOptionsNilAndEmpty(t *testing.T) {
	var diff DependencyGraphDiff
	plan := diff.PlanIncrementalAnalysisWithOptions(nil, nil, IncrementalAnalysisOptions{})
	if len(plan.AffectedMembers)+len(plan.Components)+len(plan.CyclicComponents)+len(plan.InvalidationPaths) != 0 {
		t.Fatalf("empty lightweight plan = %#v", plan)
	}
}

func TestInvalidationMembersContainsCurrentAffectedWorklist(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = 1; B = A; C = B; D = 8;")
	currentProgram := parseDependencyProgram(t, "section Main; B = 2; C = B; D = C;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	summary := diff.InvalidationMembers(previous, current)
	summarySet := make(map[MemberIdentity]struct{}, len(summary))
	for _, identity := range summary {
		summarySet[identity] = struct{}{}
	}
	for _, member := range diff.AffectedMembers(previous, current) {
		identity, ok := current.IdentityOf(member)
		if !ok {
			t.Fatalf("affected member has no stable identity: %p", member)
		}
		if _, exists := summarySet[identity]; !exists {
			t.Fatalf("summary omitted current affected member %s", identity)
		}
	}
}

func TestIncrementalPlanMatchesFullAnalysisAcrossChangeClasses(t *testing.T) {
	cases := []struct {
		name        string
		previous    string
		current     string
		wantChanged bool
	}{
		{
			name:        "addition",
			previous:    "section Main; A = 1;",
			current:     "section Main; A = 1; B = A;",
			wantChanged: true,
		},
		{
			name:        "removal",
			previous:    "section Main; A = 1; B = A; C = B;",
			current:     "section Main; B = 1; C = B;",
			wantChanged: true,
		},
		{
			name:        "value modification",
			previous:    "section Main; A = 1; B = A; C = B; D = 9;",
			current:     "section Main; A = 2; B = A; C = B; D = 9;",
			wantChanged: true,
		},
		{
			name:        "dependency rewire",
			previous:    "section Main; A = 1; B = 2; C = A; D = C;",
			current:     "section Main; A = 1; B = 2; C = B; D = C;",
			wantChanged: true,
		},
		{
			name:        "cycle introduced",
			previous:    "section Main; A = 1; B = A; C = B;",
			current:     "section Main; A = B; B = A; C = B;",
			wantChanged: true,
		},
		{
			name:        "cycle removed",
			previous:    "section Main; A = B; B = A; C = B;",
			current:     "section Main; A = 1; B = A; C = B;",
			wantChanged: true,
		},
		{
			name:        "unchanged snapshot",
			previous:    "section Main; A = 1; B = A;",
			current:     "section Main; A = 1; B = A;",
			wantChanged: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previousProgram := parseDependencyProgram(t, tc.previous)
			currentProgram := parseDependencyProgram(t, tc.current)
			previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
			current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
			diff := CompareDependencyGraphs(previous, current)
			plan := diff.PlanIncrementalAnalysis(previous, current)
			light := diff.PlanIncrementalAnalysisWithOptions(previous, current, IncrementalAnalysisOptions{})

			hasChanges := len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged) > 0
			if hasChanges != tc.wantChanged {
				t.Fatalf("diff changed=%v, want %v; diff=%#v", hasChanges, tc.wantChanged, diff)
			}
			if len(plan.AffectedMembers) != len(light.AffectedMembers) ||
				len(plan.Components) != len(light.Components) ||
				len(plan.CyclicComponents) != len(light.CyclicComponents) {
				t.Fatalf("light plan differs from full plan shape: full=%#v light=%#v", plan, light)
			}
			if len(plan.InvalidationPaths) == 0 && tc.wantChanged {
				t.Fatal("full plan omitted invalidation provenance")
			}
			if !tc.wantChanged && (len(plan.AffectedMembers) != 0 || len(plan.Components) != 0 || len(plan.CyclicComponents) != 0 || len(plan.InvalidationPaths) != 0) {
				t.Fatalf("unchanged snapshots produced work: %#v", plan)
			}

			validation := ValidateIncrementalAnalysisPlan(previous, current, plan)
			if !validation.Valid() {
				t.Fatalf("incremental plan rejected against full current graph: %+v", validation)
			}

			summary := diff.InvalidationMembers(previous, current)
			summarySet := make(map[MemberIdentity]struct{}, len(summary))
			for _, identity := range summary {
				summarySet[identity] = struct{}{}
			}
			for _, member := range plan.AffectedMembers {
				identity, ok := current.IdentityOf(member)
				if !ok {
					t.Fatalf("current worklist member lacks identity: %p", member)
				}
				if _, ok := summarySet[identity]; !ok {
					t.Fatalf("summary omitted affected identity %s", identity)
				}
			}
		})
	}
}

func TestValidateIncrementalAnalysisPlanRejectsForgedDiff(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = A;")
	newProgram := parseDependencyProgram(t, "section Main; A = 2; B = A;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysis(oldGraph, newGraph)
	plan.Diff.Modified = nil
	validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan)
	if !validation.DiffMismatch {
		t.Fatalf("forged diff was not diagnosed: %+v", validation)
	}
	if validation.Valid() {
		t.Fatal("plan with forged diff reported valid")
	}
}

func TestValidateIncrementalAnalysisPlanAcceptsIndependentEquivalentDiff(t *testing.T) {
	oldSource := "section Main; A = 1; B = A; C = B;"
	newSource := "section Main; A = 2; B = A; C = B;"
	oldProgram := parseDependencyProgram(t, oldSource)
	newProgram := parseDependencyProgram(t, newSource)
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	plan := CompareDependencyGraphs(oldGraph, newGraph).PlanIncrementalAnalysis(oldGraph, newGraph)
	// Reparse the same text so the independently calculated diff carries
	// different AST pointers but identical stable identities and semantics.
	oldProgram2 := parseDependencyProgram(t, oldSource)
	newProgram2 := parseDependencyProgram(t, newSource)
	independentOld := BuildDependencyGraph(oldProgram2, Resolve(oldProgram2))
	independentNew := BuildDependencyGraph(newProgram2, Resolve(newProgram2))
	independentDiff := CompareDependencyGraphs(independentOld, independentNew)
	if !sameDependencyGraphDiff(plan.Diff, independentDiff) {
		t.Fatal("equivalent independently parsed diff compared unequal")
	}
	plan.Diff = independentDiff
	if !ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan).Valid() {
		t.Fatal("plan with equivalent independently parsed diff should remain valid")
	}
}

func TestIncrementalPlansMatchIndependentClosureAcrossEditSequence(t *testing.T) {
	sources := []string{
		"section Main; A = 1; B = A; C = B; D = 9;",
		"section Main; A = 1; B = A; C = B; D = 9; E = C;",
		"section Main; A = 2; B = A; C = B; D = 9; E = C;",
		"section Main; A = 2; B = D; C = B; D = 9; E = C;",
		"section Main; A = 2; B = D; C = B; D = C; E = C;",
		"section Main; B = D; C = B; D = C; E = C;",
		"section Main; B = D; C = B; D = 9; E = C;",
	}
	build := func(source string) *DependencyGraph {
		program := parseDependencyProgram(t, source)
		return BuildDependencyGraph(program, Resolve(program))
	}
	for step := 1; step < len(sources); step++ {
		oldGraph, newGraph := build(sources[step-1]), build(sources[step])
		diff := CompareDependencyGraphs(oldGraph, newGraph)
		plan := diff.PlanIncrementalAnalysisWithOptions(oldGraph, newGraph, IncrementalAnalysisOptions{})
		roots := diff.ChangedIdentities()
		oldRoots := make([]*ast.SectionMember, 0, len(roots))
		for _, identity := range roots {
			members := oldGraph.MembersWithIdentity(identity)
			if len(members) == 1 {
				oldRoots = append(oldRoots, members[0])
			}
		}
		oldClosure := scanAffectedByChanges(oldGraph, oldRoots...)
		currentIdentities := append([]MemberIdentity(nil), roots...)
		for _, member := range oldClosure {
			if identity, ok := oldGraph.IdentityOf(member); ok {
				currentIdentities = append(currentIdentities, identity)
			}
		}
		sort.Slice(currentIdentities, func(i, j int) bool { return identityLess(currentIdentities[i], currentIdentities[j]) })
		currentIdentities = compactIdentities(currentIdentities)
		currentRoots := make([]*ast.SectionMember, 0, len(currentIdentities))
		for _, identity := range currentIdentities {
			members := newGraph.MembersWithIdentity(identity)
			if len(members) == 1 {
				currentRoots = append(currentRoots, members[0])
			}
		}
		want := scanAffectedByChanges(newGraph, currentRoots...)
		if len(plan.AffectedMembers) != len(want) {
			t.Fatalf("edit step %d: worklist size=%d, independent closure=%d", step, len(plan.AffectedMembers), len(want))
		}
		for index := range want {
			if plan.AffectedMembers[index] != want[index] {
				t.Fatalf("edit step %d: worklist[%d] differs from independent closure", step, index)
			}
		}
		if validation := ValidateIncrementalAnalysisPlan(oldGraph, newGraph, plan); !validation.Valid() {
			t.Fatalf("edit step %d: generated plan invalid: %+v", step, validation)
		}
	}
}

func TestDependencyGraphDiffCloneDetachesSlicesAndSharesASTReferences(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = 1;")
	currentProgram := parseDependencyProgram(t, "section Main; A = 2;")
	previousMember := memberByName(t, previousProgram, "A")
	currentMember := memberByName(t, currentProgram, "A")
	diff := DependencyGraphDiff{
		Modified: []MemberChange{{
			Identity: MemberIdentity{Section: "Main", Member: "A"},
			Kind:     MemberModified,
			Previous: previousMember,
			Current:  currentMember,
		}},
		Ambiguous:  []MemberIdentity{},
		AddedEdges: nil,
	}
	clone := diff.Clone()
	if len(clone.Modified) != 1 {
		t.Fatalf("cloned modified changes = %#v", clone.Modified)
	}
	if clone.Modified[0].Previous != previousMember || clone.Modified[0].Current != currentMember {
		t.Fatal("clone must retain source AST declaration references")
	}
	if clone.Ambiguous == nil || clone.AddedEdges != nil {
		t.Fatal("clone did not preserve nil/empty slice distinctions")
	}
	clone.Modified[0].Identity.Member = "changed"
	if diff.Modified[0].Identity.Member != "A" {
		t.Fatal("mutating clone changed original diff slice")
	}
	clone.Modified = append(clone.Modified, MemberChange{Identity: MemberIdentity{Member: "B"}})
	if len(diff.Modified) != 1 {
		t.Fatal("appending to clone changed original diff")
	}
}
