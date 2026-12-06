package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestAffectedSectionsReturnsTransitiveDependentsInStableOrder(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Value = B!Value;
section B;
Value = C!Value;
section C;
Value = 1;
section Independent;
Value = 2;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	got := result.AffectedSections(program.Sections[2])
	want := []*ast.Section{program.Sections[2], program.Sections[1], program.Sections[0]}
	if len(got) != len(want) {
		t.Fatalf("affected sections = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("affected[%d] = %p, want %p", i, got[i], want[i])
		}
	}
}

func TestAffectedSectionsTerminatesAcrossDependencyCycles(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Value = B!Value;
section B;
Value = C!Value;
section C;
Value = A!Value;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	got := result.AffectedSections(program.Sections[0])
	if len(got) != 3 {
		t.Fatalf("affected sections = %d, want each cycle member once", len(got))
	}
	seen := make(map[*ast.Section]bool)
	for _, section := range got {
		if seen[section] {
			t.Fatal("affected sections contains a duplicate")
		}
		seen[section] = true
	}
}

func TestAffectedSectionsReturnsOnlyChangedSectionWithoutDependents(t *testing.T) {
	program, diagnostics := parser.Parse("section Alone; Value = 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	got := result.AffectedSections(program.Sections[0])
	if len(got) != 1 || got[0] != program.Sections[0] {
		t.Fatalf("affected sections = %#v, want only changed section", got)
	}
}
