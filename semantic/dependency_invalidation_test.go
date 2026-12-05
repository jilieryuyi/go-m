package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestDependencyGraphDependentsOfUsesReverseEdges(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = C; C = 1; D = C;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a := memberByName(t, program, "A")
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
	_ = a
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
