package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestForwardSectionAccessReusesCanonicalScopeSymbol(t *testing.T) {
	program, diagnostics := parser.Parse(`
section Consumer;
Result = Provider!Value;
section Provider;
Value = 42;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	consumerExpr := program.Sections[0].Members[0].Value
	access, ok := consumerExpr.(*ast.SectionAccessExpr)
	if !ok {
		t.Fatalf("consumer expression = %T, want SectionAccessExpr", consumerExpr)
	}
	binding := result.NodeBindings[access]
	if binding == nil || binding.Symbol == nil {
		t.Fatalf("forward section access has no binding: %#v", binding)
	}
	provider := program.Sections[1]
	canonical := result.Sections[provider].Symbols["Value"]
	if canonical == nil {
		t.Fatal("provider scope has no Value symbol")
	}
	if binding.Symbol != canonical {
		t.Fatalf("section access symbol %p differs from canonical scope symbol %p", binding.Symbol, canonical)
	}
	if result.Bindings[access.Member] != canonical {
		t.Fatal("member identifier binding does not reuse canonical symbol")
	}
	if result.NodeBindings[access.Member] == nil || result.NodeBindings[access.Member].Symbol != canonical {
		t.Fatal("member node binding does not reuse canonical symbol")
	}
}

func TestSectionScopesAreAvailableBeforeForwardReferenceResolution(t *testing.T) {
	program, diagnostics := parser.Parse(`
section First;
A = Later!B;
section Later;
B = 1;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	if result.Sections[program.Sections[1]] == nil {
		t.Fatal("later section scope was not constructed")
	}
	access, ok := program.Sections[0].Members[0].Value.(*ast.SectionAccessExpr)
	if !ok {
		t.Fatalf("expression = %T, want SectionAccessExpr", program.Sections[0].Members[0].Value)
	}
	if result.NodeBindings[access] == nil {
		t.Fatal("forward reference was not resolved")
	}
}
