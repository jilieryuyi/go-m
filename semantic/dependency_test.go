package semantic

import (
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
