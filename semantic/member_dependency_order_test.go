package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestMemberDependencyOrderIsDependencyFirstAcrossSections(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Result = Derived + B!Input;
Derived = Base + 1;
Base = 1;
section B;
Input = 10;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	order, cycles := Resolve(program).MemberDependencyOrder()
	if len(cycles) != 0 {
		t.Fatalf("cycles = %#v, want none", cycles)
	}
	members := program.Sections[0].Members
	input := program.Sections[1].Members[0]
	want := []*ast.SectionMember{members[2], members[1], input, members[0]}
	if len(order) != len(want) {
		t.Fatalf("order length = %d, want %d", len(order), len(want))
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %p, want %p", i, order[i], want[i])
		}
	}
}

func TestMemberDependencyOrderReportsCyclesAndOmitsBlockedMembers(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
First = Second;
Second = First;
Blocked = First + 1;
Independent = 42;
Self = Self;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	order, cycles := Resolve(program).MemberDependencyOrder()
	members := program.Sections[0].Members
	if len(cycles) != 2 {
		t.Fatalf("cycles = %#v, want First/Second and Self", cycles)
	}
	if len(cycles[0]) != 2 || cycles[0][0] != members[0] || cycles[0][1] != members[1] {
		t.Fatalf("first cycle = %#v, want First then Second", cycles[0])
	}
	if len(cycles[1]) != 1 || cycles[1][0] != members[4] {
		t.Fatalf("second cycle = %#v, want Self", cycles[1])
	}
	if len(order) != 1 || order[0] != members[3] {
		t.Fatalf("order = %#v, want only Independent", order)
	}
}

func TestMemberDependencyOrderIncludesDuplicateDeclarationsDeterministically(t *testing.T) {
	program, diagnostics := parser.Parse("section A; Value = 1; Value = 2; Other = Value;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v, want duplicate member reported semantically", diagnostics)
	}
	foundDuplicate := false
	for _, diagnostic := range Analyze(program) {
		if diagnostic.Code == DiagnosticDuplicateMember {
			foundDuplicate = true
			break
		}
	}
	if !foundDuplicate {
		t.Fatal("expected duplicate member semantic diagnostic")
	}
	order, cycles := Resolve(program).MemberDependencyOrder()
	if len(cycles) != 0 {
		t.Fatalf("cycles = %#v", cycles)
	}
	members := program.Sections[0].Members
	if len(order) != len(members) || order[0] != members[0] || order[1] != members[1] || order[2] != members[2] {
		t.Fatalf("order = %#v, want all declarations in source-stable order", order)
	}
}
