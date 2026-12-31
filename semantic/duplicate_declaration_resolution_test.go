package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseDuplicateDeclarationProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	return program
}

func TestBuildSemanticModelExcludesSharedMembersFromDuplicateSections(t *testing.T) {
	program := parseDuplicateDeclarationProgram(t, `
section A;
shared Value = 1;
section A;
shared Value = 2;
`)
	model := BuildSemanticModel(program)
	definitions := model.Shared["Value"]
	if len(definitions) != 1 {
		t.Fatalf("shared Value definitions = %d, want first section only", len(definitions))
	}
	first := program.Sections[0].Members[0]
	if definitions[0].Declaration != first {
		t.Fatalf("shared Value declaration = %#v, want first declaration %#v", definitions[0].Declaration, first)
	}
	if model.Sections["A"] != program.Sections[0] {
		t.Fatal("section index must retain the first section declaration")
	}
	if got := len(model.OrderedSections); got != 2 {
		t.Fatalf("ordered sections = %d, want both AST declarations preserved", got)
	}
	if got := len(model.MembersInOrder(program.Sections[1])); got != 1 {
		t.Fatalf("duplicate section members = %d, want retained for tooling", got)
	}
}

func TestResolveSectionAccessBindsFirstDuplicateMemberDeclaration(t *testing.T) {
	program := parseDuplicateDeclarationProgram(t, `
section Provider;
Value = 1;
Value = 2;
section Consumer;
Result = Provider!Value;
`)
	result := Resolve(program)
	first := program.Sections[0].Members[0]
	consumerValue := program.Sections[1].Members[0].Value
	binaryAccess, ok := consumerValue.(*ast.SectionAccessExpr)
	if !ok {
		t.Fatalf("consumer expression = %T, want section access", consumerValue)
	}
	binding := result.NodeBindings[binaryAccess]
	if binding == nil || binding.Symbol == nil {
		t.Fatalf("section access has no node binding: %#v", binding)
	}
	if binding.Symbol.Declaration != first {
		t.Fatalf("section access resolved to %#v, want first declaration %#v", binding.Symbol.Declaration, first)
	}
	scope := result.Sections[program.Sections[0]]
	if scope == nil || scope.Symbols["Value"] == nil || scope.Symbols["Value"].Declaration != first {
		t.Fatalf("section scope did not retain first Value declaration: %#v", scope)
	}
}

func TestDuplicateSectionDiagnosticsDoNotEraseDuplicateMemberDiagnostics(t *testing.T) {
	program := parseDuplicateDeclarationProgram(t, `
section A;
Value = 1;
Value = 2;
section A;
Other = 3;
`)
	diagnostics := Analyze(program)
	var duplicateSection, duplicateMember int
	for _, diagnostic := range diagnostics {
		switch diagnostic.Code {
		case DiagnosticDuplicateSection:
			duplicateSection++
		case DiagnosticDuplicateMember:
			duplicateMember++
		}
	}
	if duplicateSection != 1 || duplicateMember != 1 {
		t.Fatalf("duplicate diagnostics: sections=%d members=%d, want 1 each: %#v", duplicateSection, duplicateMember, diagnostics)
	}
}
