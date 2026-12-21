package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestDependencyGraphSCCsAreFilteredByDependencyKind(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		ValueA = ValueB;
		ValueB = ValueA;
		TypeA = type nullable (TypeB);
		TypeB = type nullable (TypeA);
		MixedA = MixedB;
		MixedB = type nullable (MixedA);
		TypeSelf = type nullable (TypeSelf);`)
	graph := BuildDependencyGraph(program, Resolve(program))

	assertCycles := func(label string, got [][]*ast.SectionMember, want ...[]string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s cycle count = %d, want %d: %#v", label, len(got), len(want), got)
		}
		for i, names := range want {
			if len(got[i]) != len(names) {
				t.Fatalf("%s cycle %d size = %d, want %d", label, i, len(got[i]), len(names))
			}
			for j, name := range names {
				if got[i][j].Name == nil || got[i][j].Name.Name != name {
					t.Fatalf("%s cycle %d member %d = %#v, want %s", label, i, j, got[i][j], name)
				}
			}
		}
	}

	assertCycles("value", graph.CyclicComponentsByKind(MemberDependencyValue),
		[]string{"ValueA", "ValueB"})
	assertCycles("type", graph.CyclicComponentsByKind(MemberDependencyType),
		[]string{"TypeA", "TypeB"}, []string{"TypeSelf"})
	assertCycles("union", graph.CyclicComponentsByKind(MemberDependencyValue|MemberDependencyType),
		[]string{"ValueA", "ValueB"}, []string{"TypeA", "TypeB"}, []string{"MixedA", "MixedB"}, []string{"TypeSelf"})
}

func TestDependencyGraphMixedKindCycleDoesNotLeakIntoFilteredSCCs(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		A = B;
		B = type nullable (A);`)
	graph := BuildDependencyGraph(program, Resolve(program))

	if got := graph.CyclicComponentsByKind(MemberDependencyValue); len(got) != 0 {
		t.Fatalf("value-only cycles = %#v, want none", got)
	}
	if got := graph.CyclicComponentsByKind(MemberDependencyType); len(got) != 0 {
		t.Fatalf("type-only cycles = %#v, want none", got)
	}
	if got := graph.CyclicComponentsByKind(MemberDependencyValue|MemberDependencyType); len(got) != 1 || len(got[0]) != 2 {
		t.Fatalf("combined cycles = %#v, want one two-member cycle", got)
	}
}

func TestDependencyGraphKindFilteredSCCsReturnDetachedSlicesAndHandleEmptyInputs(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cycles := graph.CyclicComponentsByKind(MemberDependencyValue)
	if len(cycles) != 1 || len(cycles[0]) != 2 {
		t.Fatalf("cycles = %#v, want one two-member cycle", cycles)
	}
	cycles[0][0] = nil
	again := graph.CyclicComponentsByKind(MemberDependencyValue)
	if len(again) != 1 || again[0][0] == nil {
		t.Fatal("mutating returned cycle changed graph state")
	}
	if got := graph.StronglyConnectedComponentsByKind(0); len(got) != 0 {
		t.Fatalf("zero-kind SCCs = %#v, want nil", got)
	}
	var nilGraph *DependencyGraph
	if got := nilGraph.CyclicComponentsByKind(MemberDependencyValue); len(got) != 0 {
		t.Fatalf("nil graph cycles = %#v, want nil", got)
	}
}
