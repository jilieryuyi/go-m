package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestDependencyOrderIsDeterministicAndDependencyFirst(t *testing.T) {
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
	order, cycles := result.DependencyOrder()
	if len(cycles) != 0 {
		t.Fatalf("cycles = %#v, want none", cycles)
	}
	want := []*ast.Section{program.Sections[2], program.Sections[1], program.Sections[0], program.Sections[3]}
	if len(order) != len(want) {
		t.Fatalf("dependency order length = %d, want %d", len(order), len(want))
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %p, want %p", i, order[i], want[i])
		}
	}
}

func TestDependencyOrderReportsStronglyConnectedCycleAndBlocksDependents(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Value = B!Value;
section B;
Value = A!Value;
section Blocked;
Value = A!Value;
section Independent;
Value = 1;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	order, cycles := result.DependencyOrder()
	if len(cycles) != 1 || len(cycles[0]) != 2 {
		t.Fatalf("cycles = %#v, want one two-section strongly connected component", cycles)
	}
	if cycles[0][0] != program.Sections[0] || cycles[0][1] != program.Sections[1] {
		t.Fatalf("cycle members = %#v, want A then B", cycles[0])
	}
	if len(order) != 1 || order[0] != program.Sections[3] {
		t.Fatalf("order = %#v, want only independent section; cycle-blocked sections must be omitted", order)
	}
}

func TestDependencyOrderFindsMultipleIndependentCyclesInSourceOrder(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Value = B!Value;
section B;
Value = A!Value;
section C;
Value = D!Value;
section D;
Value = C!Value;
section E;
Value = 1;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	_, cycles := Resolve(program).DependencyOrder()
	if len(cycles) != 2 {
		t.Fatalf("cycle count = %d, want 2", len(cycles))
	}
	want := [][]*ast.Section{{program.Sections[0], program.Sections[1]}, {program.Sections[2], program.Sections[3]}}
	for i := range want {
		if len(cycles[i]) != len(want[i]) {
			t.Fatalf("cycle[%d] size = %d, want %d", i, len(cycles[i]), len(want[i]))
		}
		for j := range want[i] {
			if cycles[i][j] != want[i][j] {
				t.Fatalf("cycle[%d][%d] = %p, want %p", i, j, cycles[i][j], want[i][j])
			}
		}
	}
}
