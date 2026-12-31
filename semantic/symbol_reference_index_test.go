package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestResolutionIndexesDeclarationsAndReverseReferences(t *testing.T) {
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
	declaration := program.Sections[0].Members[0]
	symbol, ok := result.SymbolFor(declaration)
	if !ok || symbol == nil || symbol.Declaration != declaration {
		t.Fatalf("declaration symbol = %#v, found=%v", symbol, ok)
	}
	if result.DeclarationSymbols[declaration] != symbol {
		t.Fatal("declaration index does not contain canonical symbol")
	}
	consumer := program.Sections[1].Members[0].Value
	binary, ok := consumer.(*ast.BinaryExpr)
	if !ok {
		t.Fatalf("consumer expression = %T, want BinaryExpr", consumer)
	}
	bare, ok := binary.Left.(*ast.Identifier)
	if !ok {
		t.Fatalf("left expression = %T, want Identifier", binary.Left)
	}
	access, ok := binary.Right.(*ast.SectionAccessExpr)
	if !ok {
		t.Fatalf("right expression = %T, want SectionAccessExpr", binary.Right)
	}
	if got := result.NodeBindings[bare]; got == nil || got.Symbol != symbol {
		t.Fatalf("bare reference binding = %#v, want canonical symbol %p", got, symbol)
	}
	if got := result.NodeBindings[access]; got == nil || got.Symbol != symbol {
		t.Fatalf("section access binding = %#v, want canonical symbol %p", got, symbol)
	}
	if got := result.NodeBindings[access.Member]; got == nil || got.Symbol != symbol {
		t.Fatalf("section member binding = %#v, want canonical symbol %p", got, symbol)
	}
	references := result.ReferencesTo(declaration)
	if len(references) != 3 {
		t.Fatalf("reverse references = %d, want bare identifier + explicit member + access node", len(references))
	}
	for _, reference := range references {
		resolved, found := result.SymbolFor(reference)
		if !found || resolved != symbol {
			t.Fatalf("reference %T does not resolve to canonical declaration symbol", reference)
		}
	}
}

func TestResolutionReferencesToReturnsDefensiveCopy(t *testing.T) {
	program, diagnostics := parser.Parse("section A; Value = 1; Result = Value;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	declaration := program.Sections[0].Members[0]
	result := Resolve(program)
	first := result.ReferencesTo(declaration)
	if len(first) != 1 {
		t.Fatalf("references = %d, want 1", len(first))
	}
	first[0] = nil
	second := result.ReferencesTo(declaration)
	if second[0] == nil {
		t.Fatal("mutating returned slice changed internal reverse index")
	}
}

func TestResolutionIndexesSectionAndLexicalDeclarations(t *testing.T) {
	program, diagnostics := parser.Parse(`
section Provider;
Value = 1;
section Consumer;
Result = let local = Provider!Value in (arg) => local;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	if _, ok := result.SymbolFor(program.Sections[0]); !ok {
		t.Fatal("section declaration is missing from declaration index")
	}
	letExpr := program.Sections[1].Members[0].Value.(*ast.LetExpr)
	letDecl := letExpr.Bindings[0]
	if symbol, ok := result.SymbolFor(letDecl); !ok || symbol.Kind != SymbolLetBinding {
		t.Fatalf("let declaration symbol = %#v, found=%v", symbol, ok)
	}
	function := letExpr.In.(*ast.FunctionExpr)
	parameter := function.Parameters[0]
	if symbol, ok := result.SymbolFor(parameter); !ok || symbol.Kind != SymbolParameter {
		t.Fatalf("parameter declaration symbol = %#v, found=%v", symbol, ok)
	}
}
