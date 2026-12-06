package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestInferTypeExpressionFromExplicitTypeValue(t *testing.T) {
	program, diagnostics := parser.Parse("let f = (x as type (type number)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[0].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[0].Value) }
	got, ok := result.TypeFor(function)
	if !ok { t.Fatal("function expression was not inferred") }
	if got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Parameters[0].Type.Kind != TypePrimitive || got.Parameters[0].Type.Name != "number" {
		t.Fatalf("function type = %s, want parameter type number", got.String())
	}
}

func TestInferTypeExpressionKeepsDynamicExpressionUnknown(t *testing.T) {
	program, diagnostics := parser.Parse("let f = (x as type (x)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[0].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[0].Value) }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Parameters[0].Type.Kind != TypeUnknown {
		t.Fatalf("dynamic type expression function type = %s, %v; want unknown parameter type", got.String(), ok)
	}
}

func TestInferTypeExpressionFollowsLetBoundTypeValueAlias(t *testing.T) {
	program, diagnostics := parser.Parse("let t = type number, f = (x as type (t)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[1].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[1].Value) }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 ||
		got.Parameters[0].Type.Kind != TypePrimitive || got.Parameters[0].Type.Name != "number" {
		t.Fatalf("aliased type expression function type = %s, %v; want number parameter", got.String(), ok)
	}
}

func TestInferTypeExpressionStopsCyclicTypeValueAliases(t *testing.T) {
	program, diagnostics := parser.Parse("let a = b, b = a, f = (x as type (a)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[2].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[2].Value) }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Parameters[0].Type.Kind != TypeUnknown {
		t.Fatalf("cyclic type alias function type = %s, %v; want unknown parameter", got.String(), ok)
	}
	foundCycle := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == DiagnosticStaticTypeValueCycle {
			foundCycle = true
			if len(diagnostic.Related) == 0 {
				t.Fatal("cycle diagnostic has no related alias locations")
			}
		}
	}
	if !foundCycle { t.Fatal("cyclic type alias did not produce a semantic diagnostic") }
}

func TestInferTypeExpressionFollowsSectionQualifiedTypeAlias(t *testing.T) {
	program, diagnostics := parser.Parse("section Types; shared NumberType = type number; shared Convert = (x as type (Types!NumberType)) => x;")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	if len(program.Sections) != 1 { t.Fatalf("sections = %d, want 1", len(program.Sections)) }
	var function *ast.FunctionExpr
	for _, member := range program.Sections[0].Members {
		if member != nil && member.Name != nil && member.Name.Name == "Convert" {
			function, _ = member.Value.(*ast.FunctionExpr)
		}
	}
	if function == nil { t.Fatal("Convert function was not parsed") }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 ||
		got.Parameters[0].Type.Kind != TypePrimitive || got.Parameters[0].Type.Name != "number" {
		t.Fatalf("section-qualified alias function type = %s, %v; want number parameter", got.String(), ok)
	}
}

func TestInferTypeExpressionFollowsChainedTypeValueAliases(t *testing.T) {
	program, diagnostics := parser.Parse("let base = type number, middle = (base), final = middle, f = (x as type (final)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[3].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[3].Value) }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 ||
		got.Parameters[0].Type.Kind != TypePrimitive || got.Parameters[0].Type.Name != "number" {
		t.Fatalf("chained type alias function type = %s, %v; want number parameter", got.String(), ok)
	}
}

func TestInferTypeExpressionPreservesCompositeAliasedType(t *testing.T) {
	program, diagnostics := parser.Parse("let t = type {number}, f = (x as type (t)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok { t.Fatalf("program expression = %T, want let", program.Expression) }
	function, ok := let.Bindings[1].Value.(*ast.FunctionExpr)
	if !ok { t.Fatalf("binding value = %T, want function", let.Bindings[1].Value) }
	got, ok := result.TypeFor(function)
	if !ok || got.Kind != TypeFunction || len(got.Parameters) != 1 {
		t.Fatalf("composite alias function type = %s, %v; want one parameter", got.String(), ok)
	}
	parameter := got.Parameters[0].Type
	if parameter.Kind != TypeList || parameter.Item == nil ||
		parameter.Item.Kind != TypePrimitive || parameter.Item.Name != "number" {
		t.Fatalf("composite alias parameter type = %s; want list<number>", parameter.String())
	}
}

func TestResolveStaticTypeValueReportsAliasCycle(t *testing.T) {
	program, diagnostics := parser.Parse("let a = b, b = a, f = (x as type (a)) => x in f")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	resolution := Resolve(program)
	let := program.Expression.(*ast.LetExpr)
	function := let.Bindings[2].Value.(*ast.FunctionExpr)
	typeFromExpression, ok := function.Parameters[0].Type.(*ast.TypeFromExpression)
	if !ok { t.Fatalf("parameter type = %T, want TypeFromExpression", function.Parameters[0].Type) }
	inferencer := typeInferencer{
		result: &TypeInference{Types: make(map[ast.Expr]Type)},
		resolution: resolution,
		active: make(map[ast.Node]bool),
		declarations: make(map[ast.Node]Type),
	}
	got := inferencer.resolveStaticTypeValue(typeFromExpression.Expression, make(map[ast.Expr]bool))
	if got.Status != StaticTypeValueCycle {
		t.Fatalf("resolution status = %v, want cycle", got.Status)
	}
	if len(got.Path) < 2 { t.Fatalf("cycle path = %d nodes, want alias path", len(got.Path)) }
}

func TestResolveStaticTypeValueDistinguishesUnsupportedExpression(t *testing.T) {
	program, diagnostics := parser.Parse("let value = 42 in value")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	resolution := Resolve(program)
	let := program.Expression.(*ast.LetExpr)
	identifier, ok := let.In.(*ast.Identifier)
	if !ok { t.Fatalf("let result = %T, want identifier", let.In) }
	inferencer := typeInferencer{
		result: &TypeInference{Types: make(map[ast.Expr]Type)},
		resolution: resolution,
		active: make(map[ast.Node]bool),
		declarations: make(map[ast.Node]Type),
	}
	got := inferencer.resolveStaticTypeValue(identifier, make(map[ast.Expr]bool))
	if got.Status != StaticTypeValueUnsupported {
		t.Fatalf("resolution status = %v, want unsupported", got.Status)
	}
}

func TestResolveStaticTypeValueCacheReturnsDetachedResults(t *testing.T) {
	program, diagnostics := parser.Parse("let t = type number in t")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	resolution := Resolve(program)
	let := program.Expression.(*ast.LetExpr)
	identifier := let.In.(*ast.Identifier)
	inferencer := typeInferencer{
		result: &TypeInference{Types: make(map[ast.Expr]Type)},
		resolution: resolution,
		active: make(map[ast.Node]bool),
		declarations: make(map[ast.Node]Type),
	}
	first := inferencer.resolveStaticTypeValue(identifier, make(map[ast.Expr]bool))
	if first.Status != StaticTypeValueResolved || first.Type.Kind != TypePrimitive || first.Type.Name != "number" {
		t.Fatalf("first resolution = %#v, want resolved number", first)
	}
	first.Type.Name = "text"
	first.Path = nil
	second := inferencer.resolveStaticTypeValue(identifier, make(map[ast.Expr]bool))
	if second.Status != StaticTypeValueResolved || second.Type.Name != "number" || len(second.Path) == 0 {
		t.Fatalf("cached resolution was not detached: %#v", second)
	}
}
