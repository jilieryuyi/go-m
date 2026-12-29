package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestResolutionBuildsDirectAndReverseSectionDependencies(t *testing.T) {
	program, diagnostics := parser.Parse(`
section Source;
Local = 1;
Result = Local + Target!Value + Target!Other;
section Target;
shared Value = 10;
Other = 20;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	source, target := program.Sections[0], program.Sections[1]
	dependencies := result.DependenciesOf(source)
	if len(dependencies) != 1 || dependencies[0].Target != target {
		t.Fatalf("dependencies = %#v, want one edge to Target", dependencies)
	}
	if len(dependencies[0].References) != 2 {
		t.Fatalf("dependency reference sites = %d, want two explicit accesses", len(dependencies[0].References))
	}
	for _, reference := range dependencies[0].References {
		if _, ok := reference.(*ast.SectionAccessExpr); !ok {
			t.Fatalf("dependency reference = %T, want SectionAccessExpr", reference)
		}
	}
	dependents := result.DependentsOf(target)
	if len(dependents) != 1 || dependents[0] != source {
		t.Fatalf("dependents = %#v, want Source", dependents)
	}
	if got := result.DependenciesOf(target); len(got) != 0 {
		t.Fatalf("Target dependencies = %#v, want none", got)
	}
}

func TestResolutionTracksBareSharedReferencesAsDependencies(t *testing.T) {
	program, diagnostics := parser.Parse(`
section Provider;
shared Value = 10;
section Consumer;
Result = Value + Provider!Value;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	consumer, provider := program.Sections[1], program.Sections[0]
	dependencies := result.DependenciesOf(consumer)
	if len(dependencies) != 1 || dependencies[0].Target != provider {
		t.Fatalf("dependencies = %#v, want one edge to Provider", dependencies)
	}
	if len(dependencies[0].References) != 2 {
		t.Fatalf("dependency references = %d, want bare and explicit references", len(dependencies[0].References))
	}
	if _, ok := dependencies[0].References[0].(*ast.Identifier); !ok {
		t.Fatalf("first dependency reference = %T, want Identifier", dependencies[0].References[0])
	}
	if _, ok := dependencies[0].References[1].(*ast.SectionAccessExpr); !ok {
		t.Fatalf("second dependency reference = %T, want SectionAccessExpr", dependencies[0].References[1])
	}
}

func TestDependencyQueriesReturnDefensiveCopies(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Result = B!Value;
section B;
Value = 1;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	source, target := program.Sections[0], program.Sections[1]
	dependencies := result.DependenciesOf(source)
	dependencies[0].References[0] = nil
	dependencies[0].Target = nil
	if got := result.DependenciesOf(source); got[0].Target != target || got[0].References[0] == nil {
		t.Fatal("mutating dependency query result changed internal graph")
	}
	dependents := result.DependentsOf(target)
	dependents[0] = nil
	if got := result.DependentsOf(target); got[0] != source {
		t.Fatal("mutating dependents query result changed internal graph")
	}
}

func TestSectionDeclarationsAreIndexedWithoutReferences(t *testing.T) {
	program, diagnostics := parser.Parse("section Isolated; Value = 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	section := program.Sections[0]
	symbol, ok := result.SymbolFor(section)
	if !ok || symbol.Kind != SymbolSection || symbol.Section != section {
		t.Fatalf("section symbol = %#v, found=%v", symbol, ok)
	}
}
