package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestDependencyGraphDependentsOfUsesReverseEdges(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = C;")
	graph := BuildDependencyGraph(program, Resolve(program))
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	d := memberByName(t, program, "D")

	got := graph.DependentsOf(c)
	if len(got) != 2 || got[0] != b || got[1] != d {
		t.Fatalf("DependentsOf(C) = %#v; want [B D]", got)
	}
	if got := graph.DependentsOf(nil); len(got) != 0 {
		t.Fatalf("DependentsOf(nil) = %#v; want empty", got)
	}
}

func TestDependencyGraphAffectedByChangesComputesTransitiveClosure(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = C; E = D + A; F = 9;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a := memberByName(t, program, "A")
	c := memberByName(t, program, "C")
	d := memberByName(t, program, "D")
	e := memberByName(t, program, "E")
	f := memberByName(t, program, "F")

	got := graph.AffectedByChanges(c, c, nil)
	want := []*ast.SectionMember{a, memberByName(t, program, "B"), c, d, e}
	if len(got) != len(want) {
		t.Fatalf("AffectedByChanges(C) has %d members, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("AffectedByChanges(C)[%d] = %p, want %p", index, got[index], want[index])
		}
	}
	if got := graph.AffectedByChanges(f); len(got) != 1 || got[0] != f {
		t.Fatalf("AffectedByChanges(F) = %#v; want [F]", got)
	}
	if got := graph.AffectedByChanges(); len(got) != 0 {
		t.Fatalf("AffectedByChanges() = %#v; want empty", got)
	}
}

func TestDependencyGraphAffectedByChangesTerminatesAcrossCycles(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = A; D = C;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	c := memberByName(t, program, "C")
	d := memberByName(t, program, "D")

	got := graph.AffectedByChanges(a)
	want := []*ast.SectionMember{a, b, c, d}
	if len(got) != len(want) {
		t.Fatalf("AffectedByChanges(A) = %#v; want four members", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("AffectedByChanges(A)[%d] = %p, want %p", index, got[index], want[index])
		}
	}
}

func TestDependencyGraphReverseIndexReturnsDetachedSlice(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = C; B = C; C = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	c := memberByName(t, program, "C")

	first := graph.DependentsOf(c)
	if len(first) != 2 {
		t.Fatalf("DependentsOf(C) length = %d, want 2", len(first))
	}
	first[0] = nil
	second := graph.DependentsOf(c)
	if second[0] == nil || second[1] == nil {
		t.Fatal("mutating returned dependents changed the graph's reverse index")
	}
}

func TestDependencyGraphDependentsOfSupportsManuallyBuiltGraphs(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	a := memberByName(t, program, "A")
	b := memberByName(t, program, "B")
	graph := &DependencyGraph{
		Nodes: map[*ast.SectionMember]*DependencyNode{
			a: {Member: a, Dependencies: []*ast.SectionMember{b}},
			b: {Member: b},
		},
	}
	got := graph.DependentsOf(b)
	if len(got) != 1 || got[0] != a {
		t.Fatalf("DependentsOf(B) = %#v; want [A]", got)
	}
}


func TestDependencyGraphResolvesStableMemberIdentitiesAcrossParses(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1;")
	oldA := memberByName(t, oldProgram, "A")
	oldC := memberByName(t, oldProgram, "C")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	oldIdentity, ok := oldGraph.IdentityOf(oldC)
	if !ok || oldIdentity != (MemberIdentity{Section: "Main", Member: "C"}) {
		t.Fatalf("IdentityOf(old C) = %#v, %v", oldIdentity, ok)
	}
	if got := oldGraph.MembersWithIdentity(oldIdentity); len(got) != 1 || got[0] != oldC {
		t.Fatalf("old graph identity lookup = %#v; want old C", got)
	}

	// A fresh parse creates different AST pointers and shifted source offsets.
	newProgram := parseDependencyProgram(t, "section Main; Header = 0; A = B; B = C; C = 2;")
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	newA := memberByName(t, newProgram, "A")
	newB := memberByName(t, newProgram, "B")
	newC := memberByName(t, newProgram, "C")
	if oldA == newA || oldC == newC {
		t.Fatal("test requires independent AST allocations")
	}

	affected := newGraph.AffectedByIdentities(oldIdentity, oldIdentity, MemberIdentity{Section: "Missing", Member: "X"})
	want := []*ast.SectionMember{newA, newB, newC}
	if len(affected) != len(want) {
		t.Fatalf("AffectedByIdentities(C) length = %d, want %d: %#v", len(affected), len(want), affected)
	}
	for index := range want {
		if affected[index] != want[index] {
			t.Fatalf("AffectedByIdentities(C)[%d] = %p, want %p", index, affected[index], want[index])
		}
	}
}

func TestDependencyGraphStableIdentityIsSectionScopedAndDetached(t *testing.T) {
	program := parseDependencyProgram(t, "section One; A = 1; section Two; A = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	one := MemberIdentity{Section: "One", Member: "A"}
	two := MemberIdentity{Section: "Two", Member: "A"}
	if one.String() != "\"One\"!\"A\"" || two.String() != "\"Two\"!\"A\"" {
		t.Fatalf("identity strings = %q and %q", one.String(), two.String())
	}
	first := graph.MembersWithIdentity(one)
	if len(first) != 1 || first[0] != memberByNameInSection(t, program, "One", "A") {
		t.Fatalf("One!A lookup = %#v", first)
	}
	first[0] = nil
	if got := graph.MembersWithIdentity(one); len(got) != 1 || got[0] == nil {
		t.Fatal("mutating returned identity members changed graph index")
	}
	if got := graph.MembersWithIdentity(two); len(got) != 1 || got[0] != memberByNameInSection(t, program, "Two", "A") {
		t.Fatalf("Two!A lookup = %#v", got)
	}
	if got := graph.MembersWithIdentity(MemberIdentity{Section: "One", Member: "Missing"}); len(got) != 0 {
		t.Fatalf("unknown identity lookup = %#v; want empty", got)
	}
}

func memberByNameInSection(t *testing.T, program *ast.Program, sectionName, memberName string) *ast.SectionMember {
	t.Helper()
	for _, section := range program.Sections {
		if section != nil && section.Name != nil && section.Name.Name == sectionName {
			for _, member := range section.Members {
				if member != nil && member.Name != nil && member.Name.Name == memberName {
					return member
				}
			}
		}
	}
	t.Fatalf("member %s!%s not found", sectionName, memberName)
	return nil
}


func TestDependencyGraphStableIdentityRetainsDuplicateDeclarations(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; A = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	identity := MemberIdentity{Section: "Main", Member: "A"}
	members := graph.MembersWithIdentity(identity)
	if len(members) != 2 {
		t.Fatalf("MembersWithIdentity(Main!A) = %d declarations, want 2", len(members))
	}
	affected := graph.AffectedByIdentities(identity)
	if len(affected) != 2 {
		t.Fatalf("AffectedByIdentities(Main!A) = %d declarations, want 2", len(affected))
	}
}


func buildDependencyGraphFromSource(t *testing.T, source string) *DependencyGraph {
	t.Helper()
	program := parseDependencyProgram(t, source)
	return BuildDependencyGraph(program, Resolve(program))
}

func TestCompareDependencyGraphsClassifiesStructuralAndDependencyChanges(t *testing.T) {
	oldGraph := buildDependencyGraphFromSource(t, "section Main; A = B; B = 1; Keep = 9;")
	newGraph := buildDependencyGraphFromSource(t, "section Main; Header = 0; A = C; B = 1; C = 2; Keep = 9;")
	diff := CompareDependencyGraphs(oldGraph, newGraph)

	if len(diff.Added) != 2 || diff.Added[0].Identity != (MemberIdentity{Section: "Main", Member: "C"}) ||
		diff.Added[1].Identity != (MemberIdentity{Section: "Main", Member: "Header"}) {
		t.Fatalf("Added = %#v; want C and Header in identity order", diff.Added)
	}
	if len(diff.Modified) != 1 || diff.Modified[0].Identity.Member != "A" {
		t.Fatalf("Modified = %#v; want A", diff.Modified)
	}
	if len(diff.DependenciesChanged) != 1 || diff.DependenciesChanged[0].Identity.Member != "A" {
		t.Fatalf("DependenciesChanged = %#v; want A", diff.DependenciesChanged)
	}
	if len(diff.Removed) != 0 || len(diff.Ambiguous) != 0 {
		t.Fatalf("unexpected Removed/Ambiguous: %#v / %#v", diff.Removed, diff.Ambiguous)
	}
	affected := diff.AffectedMembers(oldGraph, newGraph)
	want := []string{"Header", "A", "C"}
	if len(affected) != len(want) {
		t.Fatalf("AffectedMembers = %#v; want A, B, C", affected)
	}
	for index, name := range want {
		if affected[index].Name.Name != name {
			t.Fatalf("AffectedMembers[%d] = %s, want %s", index, affected[index].Name.Name, name)
		}
	}
}

func TestCompareDependencyGraphsIgnoresSourceOffsetShifts(t *testing.T) {
	oldGraph := buildDependencyGraphFromSource(t, "section Main; A = 1; B = A + 2;")
	newGraph := buildDependencyGraphFromSource(t, "section Main; Header = 0; A = 1; B = A + 2;")
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	if len(diff.Added) != 1 || diff.Added[0].Identity.Member != "Header" {
		t.Fatalf("Added = %#v; want Header only", diff.Added)
	}
	if len(diff.Modified) != 0 || len(diff.DependenciesChanged) != 0 || len(diff.Removed) != 0 {
		t.Fatalf("source offset shift caused false changes: %#v", diff)
	}
}

func TestCompareDependencyGraphsPreservesConsumersOfRemovedMembers(t *testing.T) {
	oldGraph := buildDependencyGraphFromSource(t, "section Main; A = B + 1; B = 41; C = 9;")
	newGraph := buildDependencyGraphFromSource(t, "section Main; A = B + 1; C = 9;")
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	if len(diff.Removed) != 1 || diff.Removed[0].Identity.Member != "B" {
		t.Fatalf("Removed = %#v; want B", diff.Removed)
	}
	affected := diff.AffectedMembers(oldGraph, newGraph)
	if len(affected) != 1 || affected[0].Name.Name != "A" {
		t.Fatalf("AffectedMembers after removing B = %#v; want current A", affected)
	}
}

func TestCompareDependencyGraphsMarksDuplicateIdentitiesAmbiguous(t *testing.T) {
	oldGraph := buildDependencyGraphFromSource(t, "section Main; A = 1; A = 2;")
	newGraph := buildDependencyGraphFromSource(t, "section Main; A = 1;")
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	if len(diff.Ambiguous) != 1 || diff.Ambiguous[0] != (MemberIdentity{Section: "Main", Member: "A"}) {
		t.Fatalf("Ambiguous = %#v; want Main!A", diff.Ambiguous)
	}
	if len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged) != 0 {
		t.Fatalf("ambiguous identity was automatically classified: %#v", diff)
	}
}

func TestCompareDependencyGraphsDetectsAttributesAndSharedChanges(t *testing.T) {
	oldGraph := buildDependencyGraphFromSource(t, "section Main; A = 1;")
	newGraph := buildDependencyGraphFromSource(t, "section Main; shared A = 1;")
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	if len(diff.Modified) != 1 || diff.Modified[0].Identity.Member != "A" {
		t.Fatalf("Shared modifier change not detected: %#v", diff.Modified)
	}
}


func TestMemberIdentityStringEscapesDelimiterCollisions(t *testing.T) {
	left := MemberIdentity{Section: "A!B", Member: "C"}
	right := MemberIdentity{Section: "A", Member: "B!C"}
	if left == right {
		t.Fatal("test identities must differ")
	}
	if left.String() == right.String() {
		t.Fatalf("identity strings collide: %q", left.String())
	}
}
