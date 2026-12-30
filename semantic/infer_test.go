package semantic

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/token"
)

func inferSource(t *testing.T, source string) (*ast.Program, *TypeInference) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	resolution := Resolve(program)
	return program, InferTypes(program, resolution)
}

func inferSourceWithParserDiagnostics(t *testing.T, source string) (*ast.Program, *TypeInference) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if result := InferTypes(program, Resolve(program)); result != nil {
		return program, result
	}
	t.Fatalf("parse diagnostics: %v", diagnostics)
	return nil, nil
}

func TestInferTypesLiteralListAndRecord(t *testing.T) {
	program, inferred := inferSource(t, "{1, 2, 3}")
	list := inferred.Types[program.Expression]
	if list.Kind != TypeList || list.Item == nil || list.Item.String() != "number" {
		t.Fatalf("list type = %s", list.String())
	}
	program, inferred = inferSource(t, "[Name = \"Ada\", Active = true]")
	record := inferred.Types[program.Expression]
	if record.Kind != TypeRecord || len(record.Fields) != 2 || record.Fields[0].Type.String() != "text" || record.Fields[1].Type.String() != "logical" {
		t.Fatalf("record type = %#v", record)
	}
}

func TestInferTypesLetBindingAndBinaryExpression(t *testing.T) {
	program, inferred := inferSource(t, "let x = 40 in x + 2")
	got := inferred.Types[program.Expression]
	if got.String() != "number" {
		t.Fatalf("let expression type = %s", got.String())
	}
}

func TestInferTypesIfExpressionAndMismatchDiagnostic(t *testing.T) {
	program, inferred := inferSource(t, "if true then 1 else \"no\"")
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("incompatible branches should remain unknown, got %s", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Code != DiagnosticTypeMismatch {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesFunctionAndInvocation(t *testing.T) {
	program, inferred := inferSource(t, "((x as number) as number => x)(1)")
	got := inferred.Types[program.Expression]
	if got.String() != "number" {
		t.Fatalf("invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesRecursiveLetFunctionUsesDeclaredSignature(t *testing.T) {
	program, inferred := inferSource(t, "let factorial = (n as number) as number => if n = 0 then 1 else n * @factorial(n - 1) in factorial(5)")
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("recursive invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("recursive function signature produced diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesMutuallyRecursiveLetFunctions(t *testing.T) {
	for _, source := range []string{
		"let isEven = (n as number) => if n = 0 then true else @isOdd(n - 1), isOdd = (n as number) => if n = 0 then false else @isEven(n - 1) in isEven(4)",
		"let isOdd = (n as number) => if n = 0 then false else @isEven(n - 1), isEven = (n as number) => if n = 0 then true else @isOdd(n - 1) in isEven(4)",
	} {
		program, inferred := inferSource(t, source)
		if got := inferred.Types[program.Expression]; got.String() != "logical" {
			t.Fatalf("mutually recursive invocation type = %s; source=%s; diagnostics=%#v", got.String(), source, inferred.Diagnostics)
		}
		if len(inferred.Diagnostics) != 0 {
			t.Fatalf("mutually recursive functions produced diagnostics: %#v; source=%s", inferred.Diagnostics, source)
		}
	}
}

func TestInferTypesRecursiveFunctionWithoutReturnAnnotation(t *testing.T) {
	program, inferred := inferSource(t, "let sumDown = (n as number) => if n = 0 then 0 else n + @sumDown(n - 1) in sumDown(5)")
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("recursive inferred return type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("recursive function inference produced diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesNilAndUnknownFallback(t *testing.T) {
	if got := InferTypes(nil, nil); got == nil || len(got.Types) != 0 {
		t.Fatalf("nil inference = %#v", got)
	}
	program, inferred := inferSource(t, "ExternalName")
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("unbound identifier should remain unknown")
	}
}

func TestInferTypesNamedArgumentsUseParameterNames(t *testing.T) {
	program, inferred := inferSource(t, `((x as number, y as text) => x)(y = "text", x = 1)`)
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("named arguments were checked against positional parameters: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesRejectsPositionalArgumentAfterNamedParameter(t *testing.T) {
	program, inferred := inferSource(t, `((x as number, y as text) => y)(x = 1, "text")`)
	if got := inferred.Types[program.Expression]; got.String() != "text" {
		t.Fatalf("invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	foundOrderError := false
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticInvalidInvocation &&
			diagnostic.Message == "positional argument cannot follow a named argument" {
			foundOrderError = true
		}
	}
	if !foundOrderError {
		t.Fatalf("missing positional-after-named diagnostic: %#v", inferred.Diagnostics)
	}
	foundMissingRequired := false
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Message == "required parameter y was not supplied" {
			foundMissingRequired = true
		}
	}
	if !foundMissingRequired {
		t.Fatalf("rejected positional argument incorrectly satisfied y: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesRequiredParameterCannotBeSatisfiedByOptionalNamedArgument(t *testing.T) {
	_, inferred := inferSource(t, `((required as number, optional maybe as text) => required)(maybe = "text")`)
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "required parameter required was not supplied" {
		t.Fatalf("diagnostics = %#v, want missing required parameter", inferred.Diagnostics)
	}
}

func TestInferTypesOptionalParameterMayBeOmitted(t *testing.T) {
	program, inferred := inferSource(t, `((required as number, optional maybe as text) as number => required)(1)`)
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("optional parameter omission should be valid: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesUnknownNamedArgument(t *testing.T) {
	_, inferred := inferSource(t, `((x as number) => x)(missing = 1)`)
	if len(inferred.Diagnostics) != 2 || inferred.Diagnostics[0].Code != DiagnosticInvalidInvocation || inferred.Diagnostics[0].Message != "unknown named argument: missing" {
		t.Fatalf("diagnostics = %#v; want unknown argument and missing required parameter", inferred.Diagnostics)
	}
}

func TestInferTypesDuplicateNamedArgument(t *testing.T) {
	_, inferred := inferSourceWithParserDiagnostics(t, `((x as number) => x)(x = 1, x = 2)`)
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Code != DiagnosticInvalidInvocation || inferred.Diagnostics[0].Message != "parameter supplied more than once: x" {
		t.Fatalf("diagnostics = %#v; want duplicate parameter diagnostic", inferred.Diagnostics)
	}
}

func TestInferTypesPositionalAndNamedDuplicateParameter(t *testing.T) {
	_, inferred := inferSource(t, `((x as number, y as number) => x)(1, x = 2)`)
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticInvalidInvocation && diagnostic.Message == "parameter supplied more than once: x" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v; want duplicate parameter diagnostic", inferred.Diagnostics)
	}
}

func TestInferTypesDuplicateFunctionParameterName(t *testing.T) {
	_, inferred := inferSourceWithParserDiagnostics(t, "((x as number, x as text) => x)(1)")
	if len(inferred.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %#v; want one duplicate parameter diagnostic", inferred.Diagnostics)
	}
	diagnostic := inferred.Diagnostics[0]
	if diagnostic.Code != DiagnosticInvalidFunctionSignature || diagnostic.Message != "duplicate function parameter name: x" {
		t.Fatalf("diagnostic = %#v; want duplicate function signature diagnostic", diagnostic)
	}
}

func TestInvalidSyntaxNodeProducesUnknownTypeWithoutSecondaryDiagnostics(t *testing.T) {
	invalid := &ast.InvalidExpr{}
	program := &ast.Program{Expression: invalid}
	inferred := InferTypes(program, Resolve(program))
	if got := inferred.Types[invalid]; got.Kind != TypeUnknown {
		t.Fatalf("invalid syntax inferred type = %s, want unknown", got.String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("invalid syntax produced secondary semantic diagnostics: %v", inferred.Diagnostics)
	}
}

func TestInferTypesRecordFieldAccess(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\", Age = 37][Age]")
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("field access type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesMissingRecordFieldIsDiagnosed(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\"][Missing]")
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("missing field type = %s, want unknown", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "record has no field named Missing" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesOptionalRecordFieldAccess(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\"][Missing]?")
	if inferred.Types[program.Expression].Kind != TypeAny {
		t.Fatalf("optional missing field type = %s, want any fallback", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("optional field access diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesRecordProjectionPreservesRequestedShape(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\", Age = 37, Active = true][[Age], [Name]]")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 2 || got.Fields[0].Name != "Age" || got.Fields[1].Name != "Name" {
		t.Fatalf("projection type = %#v; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if got.Fields[0].Type.String() != "number" || got.Fields[1].Type.String() != "text" {
		t.Fatalf("projection field types = %#v", got.Fields)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesProjectionRejectsMissingField(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\"][[Missing]]")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 0 {
		t.Fatalf("projection type = %#v, want empty record", got)
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "record has no field named Missing" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesProjectionAllowsOptionalMissingField(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\"][[Missing]]?")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 1 || !got.Fields[0].Optional {
		t.Fatalf("optional projection type = %#v", got)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesFieldAccessIsCaseSensitive(t *testing.T) {
	_, inferred := inferSource(t, "[Name = \"Ada\"][name]")
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "record has no field named name" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesListItemAccess(t *testing.T) {
	program, inferred := inferSource(t, "{\"a\", \"b\"}{0}")
	if got := inferred.Types[program.Expression]; got.String() != "text" {
		t.Fatalf("list item type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesOptionalListItemAccess(t *testing.T) {
	program, inferred := inferSource(t, "{1, 2}{0}?")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeNullable || got.Item == nil || got.Item.String() != "number" {
		t.Fatalf("optional item type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesListItemAccessRequiresNumericIndex(t *testing.T) {
	program, inferred := inferSource(t, "{\"a\"}{\"first\"}")
	if inferred.Types[program.Expression].String() != "text" {
		t.Fatalf("item type = %s", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "list item index must have type number, got text" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesRejectsItemSelectionOnScalar(t *testing.T) {
	_, inferred := inferSource(t, "1{0}")
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "item selection requires a list or table, got number" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesDuplicateRecordField(t *testing.T) {
	program, inferred := inferSourceWithParserDiagnostics(t, "[Name = \"Ada\", Name = \"Grace\"]")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Type.String() != "text" {
		t.Fatalf("record type = %#v", got)
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Message != "duplicate record field: Name" {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesEachExpressionAsFunction(t *testing.T) {
	program, inferred := inferSource(t, "each _ + 1")
	got := inferred.Types[program.Expression]
	if got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Parameters[0].Name != "_" || got.Return == nil || got.Return.String() != "number" {
		t.Fatalf("each expression type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesEachExpressionInvocation(t *testing.T) {
	program, inferred := inferSource(t, "(each _ + 1)(2)")
	if got := inferred.Types[program.Expression]; got.String() != "number" {
		t.Fatalf("each invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesTableItemAccessReturnsRowType(t *testing.T) {
	target := &ast.Identifier{Name: "rows"}
	index := &ast.Literal{Kind: token.Number, Value: "0"}
	expression := &ast.ItemAccessExpr{Target: target, Item: index}
	row := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("number")}}}
	result := &TypeInference{Types: map[ast.Expr]Type{target: {Kind: TypeTable, Row: typePointer(row)}}}
	in := typeInferencer{result: result, active: make(map[ast.Node]bool), declarations: make(map[ast.Node]Type)}
	got := in.infer(expression)
	if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Name != "Value" || got.Fields[0].Type.String() != "number" {
		t.Fatalf("table item type = %s", got.String())
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", result.Diagnostics)
	}
}

func TestInferTypesEachUsesHostSuppliedHigherOrderSignature(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, each _ + 1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	number := primitive("number")
	listOfNumbers := Type{Kind: TypeList, Item: typePointer(number)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "_", Type: number}}, Return: typePointer(number)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listOfNumbers}, {Name: "mapper", Type: callback}}, Return: typePointer(listOfNumbers)}
	registry, err := NewBuiltinRegistry("test-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("higher-order invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
	invocation := program.Expression.(*ast.InvokeExpr)
	each := invocation.Arguments[1].Value.(*ast.EachExpr)
	callbackType := inferred.Types[each]
	if callbackType.Kind != TypeFunction || callbackType.Parameters[0].Type.String() != "number" || callbackType.Return == nil || callbackType.Return.String() != "number" {
		t.Fatalf("contextual each type = %s", callbackType.String())
	}
}

func TestInferTypesFunctionCallbackUsesExpectedParameterTypes(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, (value) => value + 1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	number := primitive("number")
	listOfNumbers := Type{Kind: TypeList, Item: typePointer(number)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(number)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listOfNumbers}, {Name: "mapper", Type: callback}}, Return: typePointer(listOfNumbers)}
	registry, err := NewBuiltinRegistry("test-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("higher-order invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
	invocation := program.Expression.(*ast.InvokeExpr)
	function := invocation.Arguments[1].Value.(*ast.FunctionExpr)
	got := inferred.Types[function]
	if got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Parameters[0].Type.String() != "number" || got.Return == nil || got.Return.String() != "number" {
		t.Fatalf("contextual function type = %s", got.String())
	}
}

func TestInferTypesDistinctBuiltinSignaturesDoNotShareCacheEntries(t *testing.T) {
	program, diagnostics := parser.Parse("let a = First(1), b = Second(\"x\") in [A = a, B = b]")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	number, textType := primitive("number"), primitive("text")
	first := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(number)}
	second := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: textType}}, Return: typePointer(textType)}
	registry, err := NewBuiltinRegistry("typed-v1", []BuiltinDescriptor{{Name: "First", Signature: &first}, {Name: "Second", Signature: &second}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 2 || got.Fields[0].Type.String() != "number" || got.Fields[1].Type.String() != "text" {
		t.Fatalf("record type = %#v; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericHigherOrderTransform(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, each _ + 1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	listU := Type{Kind: TypeList, Item: typePointer(variableU)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "_", Type: variableT}}, Return: typePointer(variableU)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("generic invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
	invocation := program.Expression.(*ast.InvokeExpr)
	each := invocation.Arguments[1].Value.(*ast.EachExpr)
	callbackType := inferred.Types[each]
	if callbackType.Kind != TypeFunction || callbackType.Parameters[0].Type.String() != "number" || callbackType.Return == nil || callbackType.Return.String() != "number" {
		t.Fatalf("generic callback type = %s", callbackType.String())
	}
}

func TestInferTypesGenericFunctionCallbackBindsReturnVariable(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, (value) => value + 1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	listU := Type{Kind: TypeList, Item: typePointer(variableU)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: variableT}}, Return: typePointer(variableU)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("generic lambda invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericTransformRejectsIncompatibleCallback(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, (value as text) => value)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	listU := Type{Kind: TypeList, Item: typePointer(variableU)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: variableT}}, Return: typePointer(variableU)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected incompatible callback parameter diagnostic")
	}
}

func TestInferTypesGenericTransformInfersDifferentOutputElementType(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, (value) => \"mapped\")")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	listU := Type{Kind: TypeList, Item: typePointer(variableU)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: variableT}}, Return: typePointer(variableU)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
		t.Fatalf("generic mapped result = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericVariablesAreScopedPerInvocation(t *testing.T) {
	program, diagnostics := parser.Parse("let numbers = Transform({1, 2}, (x) => x + 1), labels = Transform({1, 2}, (x) => \"v\") in [Numbers = numbers, Labels = labels]")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tVariable)}
	listU := Type{Kind: TypeList, Item: typePointer(uVariable)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: tVariable}}, Return: typePointer(uVariable)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 2 || got.Fields[0].Type.String() != "list<number>" || got.Fields[1].Type.String() != "list<text>" {
		t.Fatalf("separate invocation types = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericSelectConstrainsCallbackReturn(t *testing.T) {
	program, diagnostics := parser.Parse("Select({1, 2}, each _ > 1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	listT := Type{Kind: TypeList, Item: typePointer(tVariable)}
	predicate := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: tVariable}}, Return: typePointer(primitive("logical"))}
	selectType := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "predicate", Type: predicate}}, Return: typePointer(listT)}
	registry, err := NewBuiltinRegistry("generic-v1", []BuiltinDescriptor{{Name: "Select", Signature: &selectType}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("generic select result = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesNestedCallbackResultPropagatesGenericVariables(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1, 2}, (value) => [Items = {value}, Next = (ignored as logical) => \"mapped\"])")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	variableV := Type{Kind: TypeVariable, Name: "V"}
	variableW := Type{Kind: TypeVariable, Name: "W"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	callbackResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(variableU)}},
		{Name: "Next", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "ignored", Type: variableV}},
			Return:     typePointer(variableW),
		}},
	}}
	mapper := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: variableT}},
		Return:     typePointer(callbackResult),
	}
	result := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(variableU)}},
		{Name: "Next", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "ignored", Type: variableV}},
			Return:     typePointer(variableW),
		}},
	}}
	transform := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "values", Type: listT},
			{Name: "mapper", Type: mapper},
		},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(result)}),
	}
	registry, err := NewBuiltinRegistry("nested-generic-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	got := inferred.Types[program.Expression]
	if got.Kind != TypeList || got.Item == nil || got.Item.Kind != TypeRecord {
		t.Fatalf("nested generic result = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("nested callback result diagnostics = %#v", inferred.Diagnostics)
	}
	if got.Item.Fields[0].Type.String() != "list<number>" {
		t.Fatalf("nested list result field = %s", got.Item.Fields[0].Type.String())
	}
	if got.Item.Fields[1].Type.Kind != TypeFunction || got.Item.Fields[1].Type.Return == nil || got.Item.Fields[1].Type.Return.String() != "text" {
		t.Fatalf("nested callback result field = %s", got.Item.Fields[1].Type.String())
	}
}

func TestInferTypesGenericRecordConflictReportsNestedFieldPath(t *testing.T) {
	program, diagnostics := parser.Parse(`Merge([Meta = [Count = 1]], [Meta = [Count = 2]], [Meta = [Count = "bad"]])`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "left", Type: variable},
			{Name: "middle", Type: variable},
			{Name: "right", Type: variable},
		},
		Return: typePointer(variable),
	}
	registry, err := NewBuiltinRegistry("generic-conflict-v1", []BuiltinDescriptor{{Name: "Merge", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "conflicting record field: Meta.Count") && strings.Contains(diagnostic.Message, "conflicts with earlier evidence from parameters left, middle") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected nested field conflict diagnostic, got %#v", inferred.Diagnostics)
	}
	conflictCount := 0
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "does not satisfy generic parameter type") ||
			strings.Contains(diagnostic.Message, "is not assignable to parameter type") {
			conflictCount++
		}
	}
	if conflictCount != 1 {
		t.Fatalf("generic conflict should produce one primary diagnostic, got %d: %#v", conflictCount, inferred.Diagnostics)
	}
}

func TestInferTypesSurfacesDetailedGenericStructuralPath(t *testing.T) {
	program, parseDiagnostics := parser.Parse("Take({\"bad\"})")
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	listNumber := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	signature := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listNumber}}}
	registry, err := NewBuiltinRegistry("detailed-generic-path-v1", []BuiltinDescriptor{{Name: "Take", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "mismatch at parameter.values.type.item") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected detailed generic mismatch path in diagnostics, got %#v", inferred.Diagnostics)
	}
}

// P7-806: callback result conflicts should retain a parameter-qualified path.
func TestInferTypesGenericCallbackConflictReportsQualifiedReturnPath(t *testing.T) {
	program, diagnostics := parser.Parse(`Apply(1, (value) => "bad")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variable := Type{Kind: TypeVariable, Name: "T"}
	callback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return:     typePointer(variable),
	}
	signature := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "seed", Type: variable},
			{Name: "mapper", Type: callback},
		},
		Return: typePointer(variable),
	}
	registry, err := NewBuiltinRegistry("callback-conflict-path-v1", []BuiltinDescriptor{{Name: "Apply", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "mismatch at parameter.mapper.callback.return") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected parameter-qualified callback return mismatch, got %#v", inferred.Diagnostics)
	}
}

func TestCollectGenericBoundsRejectsNestedCallbackOptionalityBeforeEvidence(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	patternCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: variable, Optional: true}},
	}
	actualCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}},
	}
	pattern := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "mapper", Type: patternCallback}},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "mapper", Type: actualCallback}},
	}
	constraints := NewGenericConstraintSet()
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("callback optionality mismatch must reject generic constraint collection")
	}
	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if _, exists := substitutions["T"]; exists {
		t.Fatalf("rejected callback must not contribute partial generic evidence: %#v", substitutions)
	}
}

func TestCollectGenericBoundsIsAtomicAcrossNestedCallbackFailure(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	nestedPattern := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}},
	}
	nestedActual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
	}
	callbackPattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "first", Type: uVar},
		{Name: "nested", Type: nestedPattern},
	}}
	callbackActual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "first", Type: primitive("text")},
		{Name: "nested", Type: nestedActual},
	}}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "seed", Type: tVar},
		{Name: "mapper", Type: callbackPattern},
	}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "seed", Type: primitive("number")},
		{Name: "mapper", Type: callbackActual},
	}}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("Keep", primitive("logical"), "preexisting"); err != nil {
		t.Fatal(err)
	}
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("nested callback shape mismatch must reject collection")
	}
	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if len(substitutions) != 1 || substitutions["Keep"].String() != "logical" {
		t.Fatalf("failed collection leaked partial bounds or damaged prior state: %#v", substitutions)
	}
}

func TestCollectGenericBoundsPropagatesFunctionVariance(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	makeSignature := func(patternCallback, actualCallback Type) (Type, Type) {
		return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: patternCallback}}},
			Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: actualCallback}}}
	}

	t.Run("callback parameter contributes upper bound", func(t *testing.T) {
		patternCallback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: tVar}}}
		actualCallback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("text")}}}
		pattern, actual := makeSignature(patternCallback, actualCallback)
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("T", primitive("number"), "seed"); err != nil {
			t.Fatal(err)
		}
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("compatible callback parameter shape should collect constraints")
		}
		_, err := constraints.Solve()
		conflict, ok := err.(*GenericConstraintError)
		if !ok || conflict.Constraint != "lower bound is not assignable to upper bound" {
			t.Fatalf("expected lower/upper variance conflict, got %#v", err)
		}
		if conflict.FirstPath != "seed" || conflict.SecondPath != "parameter.callback.callback.value" {
			t.Fatalf("unexpected variance evidence paths: %#v", conflict)
		}
	})

	t.Run("callback return contributes lower bound", func(t *testing.T) {
		patternCallback := Type{Kind: TypeFunction, Return: typePointer(tVar)}
		actualCallback := Type{Kind: TypeFunction, Return: typePointer(primitive("number"))}
		pattern, actual := makeSignature(patternCallback, actualCallback)
		constraints := NewGenericConstraintSet()
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("callback return should collect constraints")
		}
		substitutions, err := constraints.Solve()
		if err != nil {
			t.Fatalf("Solve() error = %v", err)
		}
		if substitutions["T"].String() != "number" {
			t.Fatalf("callback return inferred T = %#v", substitutions["T"])
		}
	})

	t.Run("nested callback parameter flips polarity twice", func(t *testing.T) {
		innerPattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: tVar}}}
		innerActual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}}}
		outerPattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "inner", Type: innerPattern}}}
		outerActual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "inner", Type: innerActual}}}
		pattern, actual := makeSignature(outerPattern, outerActual)
		constraints := NewGenericConstraintSet()
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("nested callback should collect constraints")
		}
		substitutions, err := constraints.Solve()
		if err != nil {
			t.Fatalf("Solve() error = %v", err)
		}
		if substitutions["T"].String() != "number" {
			t.Fatalf("double-negated callback parameter inferred T = %#v", substitutions["T"])
		}
	})
}

func TestCollectGenericBoundsValidatesRecordFieldPresenceAndOptionality(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	makeSignature := func(patternValue, actualValue Type) (Type, Type) {
		return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: patternValue}}},
			Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: actualValue}}}
	}

	t.Run("missing required field rejects collection atomically", func(t *testing.T) {
		patternRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar}}}
		actualRecord := Type{Kind: TypeRecord}
		pattern, actual := makeSignature(patternRecord, actualRecord)
		constraints := NewGenericConstraintSet()
		if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("missing required field must reject generic constraint collection")
		}
		substitutions, err := constraints.Solve()
		if err != nil {
			t.Fatal(err)
		}
		if len(substitutions) != 0 {
			t.Fatalf("failed collection leaked substitutions: %#v", substitutions)
		}
	})

	t.Run("optional actual field cannot satisfy required pattern", func(t *testing.T) {
		patternRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar}}}
		actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number"), Optional: true}}}
		pattern, actual := makeSignature(patternRecord, actualRecord)
		constraints := NewGenericConstraintSet()
		if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("optional actual field must not satisfy required pattern field")
		}
		substitutions, err := constraints.Solve()
		if err != nil {
			t.Fatal(err)
		}
		if len(substitutions) != 0 {
			t.Fatalf("failed collection leaked substitutions: %#v", substitutions)
		}
	})

	t.Run("optional pattern field may be absent", func(t *testing.T) {
		patternRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar, Optional: true}}}
		actualRecord := Type{Kind: TypeRecord}
		pattern, actual := makeSignature(patternRecord, actualRecord)
		constraints := NewGenericConstraintSet()
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			t.Fatal("absent optional field should be accepted")
		}
		substitutions, err := constraints.Solve()
		if err != nil {
			t.Fatal(err)
		}
		if len(substitutions) != 0 {
			t.Fatalf("absent optional field contributed evidence: %#v", substitutions)
		}
	})
}

func TestCollectGenericBoundsPropagatesThroughNestedContainers(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	patternValue := Type{Kind: TypeNullable, Item: typePointer(Type{Kind: TypeList, Item: typePointer(tVar)})}
	actualValue := Type{Kind: TypeNullable, Item: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("number"))})}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "items", Type: patternValue}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "items", Type: actualValue}}}
	constraints := NewGenericConstraintSet()
	if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("nested Nullable<List<T>> should collect constraints")
	}
	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if substitutions["T"].String() != "number" {
		t.Fatalf("nested container inferred T = %#v", substitutions["T"])
	}
}

func TestCollectGenericBoundsTraversesTableRecordRowsAtomically(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	patternRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "payload", Type: tVar},
		{Name: "required", Type: primitive("logical")},
	}}
	actualRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "payload", Type: primitive("number")},
	}}
	patternTable := Type{Kind: TypeTable, Row: typePointer(patternRow)}
	actualTable := Type{Kind: TypeTable, Row: typePointer(actualRow)}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "rows", Type: patternTable}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "rows", Type: actualTable}}}
	constraints := NewGenericConstraintSet()
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("table row missing required nested field must reject collection")
	}
	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() after rejected collection: %v", err)
	}
	if len(substitutions) != 0 {
		t.Fatalf("failed table/record traversal leaked T: %#v", substitutions)
	}
}

func TestCollectGenericBoundsInfersThroughTableRecordNullable(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	patternRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "payload", Type: Type{Kind: TypeNullable, Item: typePointer(tVar)}},
		{Name: "tag", Type: primitive("text"), Optional: true},
	}}
	actualRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "payload", Type: Type{Kind: TypeNullable, Item: typePointer(primitive("number"))}},
	}}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "rows", Type: Type{Kind: TypeTable, Row: typePointer(patternRow)}}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "rows", Type: Type{Kind: TypeTable, Row: typePointer(actualRow)}}}}
	constraints := NewGenericConstraintSet()
	if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("compatible table row with optional absent field should collect")
	}
	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if got := substitutions["T"].String(); got != "number" {
		t.Fatalf("table row nested nullable inferred T = %q", got)
	}
}

func TestGenericRecordShapeRulesStayAlignedAcrossCollectionAndUnification(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	makeSignature := func(patternRecord, actualRecord Type) (Type, Type) {
		return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "record", Type: patternRecord}}},
			Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "record", Type: actualRecord}}}
	}

	tests := []struct {
		name        string
		pattern     Type
		actual      Type
		wantCollect bool
		wantPath    string
	}{
		{
			name:        "closed pattern rejects extra actual field",
			pattern:     Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar}}},
			actual:      Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}, {Name: "extra", Type: primitive("text")}}},
			wantCollect: false,
			wantPath:    "parameter.record.field.extra.extra",
		},
		{
			name:        "open pattern accepts extra actual field",
			pattern:     Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "value", Type: tVar}}},
			actual:      Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}, {Name: "extra", Type: primitive("text")}}},
			wantCollect: true,
		},
		{
			name:        "closed pattern rejects open actual record",
			pattern:     Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar}}},
			actual:      Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "value", Type: primitive("number")}}},
			wantCollect: false,
			wantPath:    "parameter.record.open",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pattern, actual := makeSignature(test.pattern, test.actual)
			constraints := NewGenericConstraintSet()
			got := collectFunctionSignatureGenericConstraints(pattern, actual, constraints)
			if got != test.wantCollect {
				t.Fatalf("collection result = %v, want %v", got, test.wantCollect)
			}
			variables := make(map[string]Type)
			err := unifyTypeVariablesDetailed(pattern, actual, variables)
			if test.wantCollect {
				if err != nil {
					t.Fatalf("unification unexpectedly failed: %v", err)
				}
				if variables["T"].String() != "number" {
					t.Fatalf("T = %#v, want number", variables["T"])
				}
				return
			}
			if err == nil {
				t.Fatal("unification unexpectedly succeeded")
			}
			unificationErr, ok := err.(*GenericUnificationError)
			if !ok {
				t.Fatalf("error type = %T, want *GenericUnificationError", err)
			}
			if unificationErr.Path != test.wantPath {
				t.Fatalf("mismatch path = %q, want %q (error %v)", unificationErr.Path, test.wantPath, err)
			}
			if len(variables) != 0 {
				t.Fatalf("failed unification leaked variables: %#v", variables)
			}
		})
	}
}

func TestGenericUnificationMismatchPathTraversesNestedCallbacksAndContainers(t *testing.T) {
	makeCallback := func(value Type) Type {
		return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: value}}}
	}
	patternRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "payload", Type: primitive("number")}}}
	actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "payload", Type: primitive("text")}}}
	patternNested := makeCallback(Type{Kind: TypeTable, Row: typePointer(patternRecord)})
	actualNested := makeCallback(Type{Kind: TypeTable, Row: typePointer(actualRecord)})
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "handler", Type: makeCallback(patternNested)}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "handler", Type: makeCallback(actualNested)}}}

	err := unifyTypeVariablesDetailed(pattern, actual, make(map[string]Type))
	if err == nil {
		t.Fatal("incompatible deeply nested callback should fail")
	}
	unificationErr, ok := err.(*GenericUnificationError)
	if !ok {
		t.Fatalf("error type = %T, want *GenericUnificationError", err)
	}
	want := "parameter.handler.callback.parameter.value.callback.parameter.value.row.field.payload"
	if unificationErr.Path != want {
		t.Fatalf("mismatch path = %q, want %q (error %v)", unificationErr.Path, want, err)
	}
}

func TestGenericUnificationMismatchPathReportsDeepCallbackOptionality(t *testing.T) {
	patternInner := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number"), Optional: true}}}
	actualInner := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}}}
	patternCallback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "next", Type: patternInner}}}
	actualCallback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "next", Type: actualInner}}}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "handler", Type: patternCallback}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "handler", Type: actualCallback}}}

	err := unifyTypeVariablesDetailed(pattern, actual, make(map[string]Type))
	if err == nil {
		t.Fatal("deep callback optionality mismatch should fail")
	}
	unificationErr, ok := err.(*GenericUnificationError)
	if !ok {
		t.Fatalf("error type = %T, want *GenericUnificationError", err)
	}
	want := "parameter.handler.callback.parameter.next.callback.parameter.item.optional"
	if unificationErr.Path != want {
		t.Fatalf("mismatch path = %q, want %q (error %v)", unificationErr.Path, want, err)
	}
}

func TestGenericConstraintSolvePreservesProvenanceAcrossRelationChains(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("U", "V"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "parameter.source.payload"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("V", primitive("text"), "return.limit"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	if err == nil {
		t.Fatal("incompatible propagated lower and upper bounds should fail")
	}
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("error type = %T, want *GenericConstraintError", err)
	}
	if constraintErr.Variable != "T" {
		t.Fatalf("conflicting variable = %q, want T", constraintErr.Variable)
	}
	if constraintErr.FirstPath != "parameter.source.payload" || constraintErr.SecondPath != "return.limit" {
		t.Fatalf("conflict paths = (%q, %q), want original evidence paths", constraintErr.FirstPath, constraintErr.SecondPath)
	}
}

func TestGenericConstraintSolvePreservesProvenanceAcrossCycles(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("U", "T"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("U", primitive("text"), "callback.return"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	if err == nil {
		t.Fatal("cyclic propagation should expose incompatible bounds")
	}
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("error type = %T, want *GenericConstraintError", err)
	}
	if constraintErr.FirstPath != "argument.value" || constraintErr.SecondPath != "callback.return" {
		t.Fatalf("cycle conflict paths = (%q, %q), want original evidence paths", constraintErr.FirstPath, constraintErr.SecondPath)
	}
}

func TestGenericConstraintSolveDoesNotMutateOriginalProvenance(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "source.input"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("U", primitive("text"), "source.output"); err != nil {
		t.Fatal(err)
	}

	for iteration := 0; iteration < 2; iteration++ {
		_, err := constraints.Solve()
		if err == nil {
			t.Fatal("expected incompatible bounds")
		}
		constraintErr, ok := err.(*GenericConstraintError)
		if !ok {
			t.Fatalf("error type = %T, want *GenericConstraintError", err)
		}
		if constraintErr.FirstPath != "source.input" || constraintErr.SecondPath != "source.output" {
			t.Fatalf("iteration %d paths = (%q, %q)", iteration, constraintErr.FirstPath, constraintErr.SecondPath)
		}
	}
	if got := constraints.lowerSources["T"]["number"]; got != "source.input" {
		t.Fatalf("original lower provenance mutated: %q", got)
	}
	if got := constraints.upperSources["U"]["text"]; got != "source.output" {
		t.Fatalf("original upper provenance mutated: %q", got)
	}
	if _, exists := constraints.lowerSources["U"]; exists {
		t.Fatal("Solve mutated original source maps with propagated evidence")
	}
}

func TestGenericConstraintSolveConvergesForCompatibleCyclicRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("U", "T"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "input.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("U", primitive("any"), "output.limit"); err != nil {
		t.Fatal(err)
	}

	substitutions, err := constraints.Solve()
	if err != nil {
		t.Fatalf("compatible cyclic constraints should converge: %v", err)
	}
	for _, name := range []string{"T", "U"} {
		if got := substitutions[name].String(); got != "number" {
			t.Fatalf("%s = %q, want number; substitutions=%#v", name, got, substitutions)
		}
	}
}

func TestInferTypesHandlesTypedNilExpressionNodes(t *testing.T) {
	var literal *ast.Literal
	var identifier *ast.Identifier
	var parenthesized *ast.ParenthesizedExpr
	var letExpr *ast.LetExpr
	var ifExpr *ast.IfExpr
	var unary *ast.UnaryExpr
	var binary *ast.BinaryExpr
	var invoke *ast.InvokeExpr
	var field *ast.FieldAccessExpr
	var projection *ast.ProjectionExpr
	var item *ast.ItemAccessExpr
	var list *ast.ListExpr
	var listRange *ast.ListRangeExpr
	var record *ast.RecordExpr
	var function *ast.FunctionExpr
	var each *ast.EachExpr
	var errorExpr *ast.ErrorExpr
	var tryExpr *ast.TryExpr
	var invalid *ast.InvalidExpr
	var metadata *ast.MetadataExpr
	var typeValue *ast.TypeValueExpr
	var sectionAccess *ast.SectionAccessExpr
	cases := []struct {
		name string
		expr ast.Expr
	}{
		{"literal", literal}, {"identifier", identifier}, {"parenthesized", parenthesized},
		{"let", letExpr}, {"if", ifExpr}, {"unary", unary}, {"binary", binary},
		{"invoke", invoke}, {"field", field}, {"projection", projection}, {"item", item},
		{"list", list}, {"list range", listRange}, {"record", record}, {"function", function},
		{"each", each}, {"error", errorExpr}, {"try", tryExpr}, {"invalid", invalid},
		{"metadata", metadata}, {"type value", typeValue}, {"section access", sectionAccess},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := &TypeInference{Types: make(map[ast.Expr]Type)}
			in := typeInferencer{result: result, active: make(map[ast.Node]bool)}
			if got := in.infer(tc.expr); got.Kind != TypeUnknown {
				t.Fatalf("inference = %s, want unknown", got.String())
			}
			if len(result.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %#v", result.Diagnostics)
			}
		})
	}
}

func TestInferTypesNarrowsAnyParameterInPositiveIsBranch(t *testing.T) {
	program, inferred := inferSource(t, "(value as any) => if value is text then value else 0")
	function := inferred.Types[program.Expression]
	if function.Kind != TypeFunction || function.Return == nil || function.Return.Kind != TypeUnknown {
		t.Fatalf("function type = %s, want unknown return for incompatible branches", function.String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesNarrowsAnyParameterWithinThenBranch(t *testing.T) {
	program, inferred := inferSource(t, "(value as any) => if value is text then value & \"!\" else 0")
	function := inferred.Types[program.Expression]
	if function.Kind != TypeFunction || function.Return == nil || function.Return.Kind != TypeUnknown {
		t.Fatalf("function type = %s, want unknown return for incompatible branches", function.String())
	}
	conditional := program.Expression.(*ast.FunctionExpr).Body.(*ast.IfExpr)
	if got := inferred.Types[conditional.Then]; got.String() != "text" {
		t.Fatalf("then branch type = %s, want text", got.String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesNarrowsNullableElseBranchToNull(t *testing.T) {
	program, inferred := inferSource(t, "(value as nullable text) => if value is text then value else value")
	function := inferred.Types[program.Expression]
	if function.Kind != TypeFunction || function.Return == nil || function.Return.Kind != TypeNullable {
		t.Fatalf("function type = %s, want nullable text return after branch join", function.String())
	}
	conditional := program.Expression.(*ast.FunctionExpr).Body.(*ast.IfExpr)
	if got := inferred.Types[conditional.Then]; got.String() != "text" {
		t.Fatalf("then branch type = %s, want text", got.String())
	}
	if got := inferred.Types[conditional.Else]; got.Kind != TypeNull {
		t.Fatalf("else branch type = %s, want null", got.String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesPropagatesNegatedIsFactToBothBranches(t *testing.T) {
	program, inferred := inferSource(t, "(value as nullable text) => if not (value is text) then value else value")
	conditional := program.Expression.(*ast.FunctionExpr).Body.(*ast.IfExpr)
	if got := inferred.Types[conditional.Then]; got.Kind != TypeNull {
		t.Fatalf("then branch type = %s, want null", got.String())
	}
	if got := inferred.Types[conditional.Else]; got.String() != "text" {
		t.Fatalf("else branch type = %s, want text", got.String())
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesDoesNotGuessNegatedAnyComplement(t *testing.T) {
	program, inferred := inferSource(t, "(value as any) => if not (value is text) then value else value")
	conditional := program.Expression.(*ast.FunctionExpr).Body.(*ast.IfExpr)
	if got := inferred.Types[conditional.Then]; got.Kind != TypeAny {
		t.Fatalf("then branch type = %s, want any without a representable complement", got.String())
	}
	if got := inferred.Types[conditional.Else]; got.String() != "text" {
		t.Fatalf("else branch type = %s, want text", got.String())
	}
}

// Conditional branch joins preserve nullability and do not let the permissive
// Any assignment rule narrow an arbitrary value to null.
func TestInferTypesConditionalNullabilityAndAnyJoins(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{name: "null then concrete", source: "if true then null else 1", want: "number?"},
		{name: "concrete then null", source: "if true then 1 else null", want: "number?"},
		{name: "nullable then null", source: "(value as nullable number) => if true then value else null", want: "number?"},
		{name: "any then null", source: "(value as any) => if true then value else null", want: "any"},
		{name: "null then any", source: "(value as any) => if true then null else value", want: "any"},
		{name: "both null", source: "if true then null else null", want: "null"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			program, inferred := inferSource(t, test.source)
			typ := inferred.Types[program.Expression]
			if typ.Kind == TypeFunction {
				if typ.Return == nil {
					t.Fatalf("function type %s has no return", typ.String())
				}
				typ = *typ.Return
			}
			if got := typ.String(); got != test.want {
				t.Fatalf("inferred type = %s, want %s; diagnostics=%#v", got, test.want, inferred.Diagnostics)
			}
			if len(inferred.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
			}
		})
	}
}

func TestInferTypesStructuralConditionalBranchJoins(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{name: "record primitive fields", source: "if true then [Value = 1] else [Value = 2]", want: "record{Value: number}"},
		{name: "record nullable field", source: "if true then [Value = 1] else [Value = null]", want: "record{Value: number?}"},
		{name: "record differing fields", source: "if true then [A = 1] else [B = \"text\"]", want: "record{optional A: number, optional B: text, ...}"},
		{name: "nested record", source: "if true then [Nested = [Value = 1]] else [Nested = [Value = null]]", want: "record{Nested: record{Value: number?}}"},
		{name: "list elements", source: "if true then {1, 2} else {null}", want: "list<number?>"},
		{name: "table rows", source: "if true then #table({\"Value\"}, {{1}}) else #table({\"Value\"}, {{null}})", want: "table<record{Value: number?}>"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			program, inferred := inferSource(t, test.source)
			if got := inferred.Types[program.Expression].String(); got != test.want {
				t.Fatalf("inferred type = %s, want %s; diagnostics=%#v", got, test.want, inferred.Diagnostics)
			}
			if len(inferred.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %#v", inferred.Diagnostics)
			}
		})
	}
}

func TestJoinStructuralBranchTypesWidensRecordShapesConservatively(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "A", Type: primitive("number")}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "B", Type: primitive("text")}}}
	joined, ok := joinStructuralBranchTypes(left, right)
	if !ok || joined.String() != "record{optional A: number, optional B: text, ...}" {
		t.Fatalf("different record shapes join = %s, ok=%v", joined.String(), ok)
	}
	if !IsAssignable(left, joined) || !IsAssignable(right, joined) {
		t.Fatalf("joined record must accept both source shapes: left=%v right=%v joined=%s", IsAssignable(left, joined), IsAssignable(right, joined), joined.String())
	}

	optional := cloneType(left)
	optional.Fields[0].Optional = true
	joined, ok = joinStructuralBranchTypes(left, optional)
	if !ok || joined.String() != "record{optional A: number}" {
		t.Fatalf("required/optional field join = %s, ok=%v", joined.String(), ok)
	}

	open := cloneType(left)
	open.Open = true
	joined, ok = joinStructuralBranchTypes(left, open)
	if !ok || !joined.Open || joined.String() != "record{A: number, ...}" {
		t.Fatalf("open/closed same-shape join = %s, ok=%v", joined.String(), ok)
	}
}

func TestJoinNullableStructuralBranchTypes(t *testing.T) {
	number := primitive("number")
	numberRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: number}}}
	nullableFieldRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: Type{Kind: TypeNullable, Item: typePointer(number)}}}}
	nullableNumberRecord := Type{Kind: TypeNullable, Item: typePointer(numberRecord)}
	nullableFieldRecordWrapper := Type{Kind: TypeNullable, Item: typePointer(nullableFieldRecord)}

	joined, ok := joinStructuralBranchTypes(nullableNumberRecord, nullableFieldRecordWrapper)
	if !ok || joined.String() != "record{Value: number?}?" {
		t.Fatalf("nullable record join = %s, ok=%v; want record{Value: number?}?", joined.String(), ok)
	}

	joined, ok = joinStructuralBranchTypes(nullableNumberRecord, numberRecord)
	if !ok || joined.String() != "record{Value: number}?" {
		t.Fatalf("nullable/non-null record join = %s, ok=%v; want record{Value: number}?", joined.String(), ok)
	}

	joined, ok = joinNestedBranchTypes(Type{Kind: TypeNullable}, numberRecord)
	if !ok || joined.String() != "record{Value: number}?" {
		t.Fatalf("nullable unknown record join = %s, ok=%v; want record{Value: number}?", joined.String(), ok)
	}

	joined, ok = joinNestedBranchTypes(
		Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeNullable, Item: typePointer(numberRecord)})},
		Type{Kind: TypeList, Item: typePointer(numberRecord)},
	)
	if !ok || joined.String() != "list<record{Value: number}?>" {
		t.Fatalf("nested nullable list join = %s, ok=%v", joined.String(), ok)
	}
}

func TestJoinFunctionBranchTypesVariance(t *testing.T) {
	number := primitive("number")
	anyType := Type{Kind: TypeAny}
	textType := primitive("text")
	left := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return:     typePointer(number),
	}
	right := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: anyType, Optional: true}},
		Return:     typePointer(Type{Kind: TypeNullable, Item: typePointer(number)}),
	}
	joined, ok := joinFunctionBranchTypes(left, right)
	if !ok || joined.String() != "function(optional value: number?) as number?" {
		t.Fatalf("function join = %s, ok=%v", joined.String(), ok)
	}
	if !IsAssignable(left, joined) || !IsAssignable(right, joined) {
		t.Fatalf("both functions must satisfy joined contract: left=%v right=%v", IsAssignable(left, joined), IsAssignable(right, joined))
	}

	// If only one implementation accepts omission, the common contract
	// must require the parameter.
	right.Parameters[0].Optional = false
	joined, ok = joinFunctionBranchTypes(left, right)
	if !ok || joined.Parameters[0].Optional {
		t.Fatalf("mixed optionality must produce a required parameter: %s, ok=%v", joined.String(), ok)
	}

	// No common parameter domain exists for unrelated primitive types.
	left.Parameters[0].Type = number
	right.Parameters[0].Type = textType
	if _, ok := joinFunctionBranchTypes(left, right); ok {
		t.Fatal("unrelated function parameter domains must not be joined")
	}

	// Different named-argument names are not substitutable in M.
	right.Parameters[0].Name = "item"
	right.Parameters[0].Type = number
	if _, ok := joinFunctionBranchTypes(left, right); ok {
		t.Fatal("different parameter names must not be joined")
	}
}

func TestJoinNestedBranchTypesIncludesFunctionTypes(t *testing.T) {
	fnA := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, Return: typePointer(primitive("number"))}
	fnB := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: Type{Kind: TypeAny}}}, Return: typePointer(primitive("number"))}
	joined, ok := joinNestedBranchTypes(fnA, fnB)
	if !ok || joined.Kind != TypeFunction {
		t.Fatalf("nested function join = %s, ok=%v", joined.String(), ok)
	}
}

func TestJoinNestedBranchTypesMatrixInvariants(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	nullableNumber := Type{Kind: TypeNullable, Item: typePointer(number)}
	cases := []struct {
		name     string
		left     Type
		right    Type
		wantJoin bool
	}{
		{name: "same primitive", left: number, right: number, wantJoin: true},
		{name: "nullable primitive", left: number, right: Type{Kind: TypeNull}, wantJoin: true},
		{name: "list element widening", left: Type{Kind: TypeList, Item: typePointer(number)}, right: Type{Kind: TypeList, Item: typePointer(nullableNumber)}, wantJoin: true},
		{name: "record field union", left: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "A", Type: number}}}, right: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "B", Type: textType}}}, wantJoin: true},
		{name: "function variance", left: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: number}}, Return: typePointer(number)}, right: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: Type{Kind: TypeAny}}}, Return: typePointer(nullableNumber)}, wantJoin: true},
		{name: "incompatible primitives", left: number, right: textType, wantJoin: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			forward, forwardOK := joinNestedBranchTypes(test.left, test.right)
			reverse, reverseOK := joinNestedBranchTypes(test.right, test.left)
			if forwardOK != test.wantJoin || reverseOK != test.wantJoin {
				t.Fatalf("join success forward=%v reverse=%v, want %v", forwardOK, reverseOK, test.wantJoin)
			}
			if !test.wantJoin {
				return
			}
			if !IsAssignable(test.left, forward) || !IsAssignable(test.right, forward) {
				t.Fatalf("forward result %s does not accept both branches", forward.String())
			}
			if !IsAssignable(test.left, reverse) || !IsAssignable(test.right, reverse) {
				t.Fatalf("reverse result %s does not accept both branches", reverse.String())
			}
			if !IsAssignable(forward, reverse) || !IsAssignable(reverse, forward) {
				t.Fatalf("join is not symmetric up to assignability: forward=%s reverse=%s", forward.String(), reverse.String())
			}
		})
	}
}

func TestInferTypesFieldAccessOnWidenedConditionalRecordIsNullable(t *testing.T) {
	program, inferred := inferSource(t, `(if true then [A = 1] else [B = "text"])[A]`)
	if got := inferred.Types[program.Expression].String(); got != "number?" {
		t.Fatalf("field access type = %s, want number?; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("optional field access on widened record should be valid: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesProjectionOnWidenedConditionalRecordPreservesOptionality(t *testing.T) {
	program, inferred := inferSource(t, `(if true then [A = 1] else [B = "text"])[[A]]`)
	got := inferred.Types[program.Expression]
	if got.Kind != TypeRecord || len(got.Fields) != 1 || !got.Fields[0].Optional || got.Fields[0].Type.String() != "number" {
		t.Fatalf("projection type = %#v; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("projection of a known optional field should not diagnose: %#v", inferred.Diagnostics)
	}
}

func TestJoinNestedBranchTypesPreservesGenericVariableIdentity(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	sameT := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	number := primitive("number")

	joined, ok := joinNestedBranchTypes(tVar, sameT)
	if !ok || joined.Kind != TypeVariable || joined.Name != "T" {
		t.Fatalf("same generic variable join = %s, ok=%v", joined.String(), ok)
	}

	if _, ok := joinNestedBranchTypes(tVar, uVar); ok {
		t.Fatal("distinct generic variables must not be unified by a branch join")
	}
	if _, ok := joinNestedBranchTypes(tVar, number); ok {
		t.Fatal("generic variable and concrete type must not be unified without constraints")
	}

	nullableT := Type{Kind: TypeNullable, Item: typePointer(tVar)}
	joined, ok = joinNestedBranchTypes(nullableT, tVar)
	if !ok || joined.String() != "T?" {
		t.Fatalf("nullable generic variable join = %s, ok=%v; want T?", joined.String(), ok)
	}
}

func TestNarrowerFunctionParameterTypeIntersectsAnyDomain(t *testing.T) {
	number := primitive("number")
	tVar := Type{Kind: TypeVariable, Name: "T"}
	cases := []struct {
		name  string
		left  Type
		right Type
		want  string
	}{
		{name: "number with any", left: number, right: Type{Kind: TypeAny}, want: "number"},
		{name: "any with number", left: Type{Kind: TypeAny}, right: number, want: "number"},
		{name: "variable with any", left: tVar, right: Type{Kind: TypeAny}, want: "T"},
		{name: "any with variable", left: Type{Kind: TypeAny}, right: tVar, want: "T"},
		{name: "any with any", left: Type{Kind: TypeAny}, right: Type{Kind: TypeAny}, want: "any"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := narrowerFunctionParameterType(test.left, test.right)
			if !ok || got.String() != test.want {
				t.Fatalf("narrower parameter domain = %s, ok=%v; want %s", got.String(), ok, test.want)
			}
		})
	}
}

func TestJoinNestedBranchTypesGenericVariableWithNull(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	null := Type{Kind: TypeNull}
	cases := []struct {
		name  string
		left  Type
		right Type
		want  string
	}{
		{name: "variable then null", left: tVar, right: null, want: "T?"},
		{name: "null then variable", left: null, right: tVar, want: "T?"},
		{name: "list variable and null element", left: Type{Kind: TypeList, Item: typePointer(tVar)}, right: Type{Kind: TypeList, Item: typePointer(null)}, want: "list<T?>"},
		{name: "record variable and null field", left: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: tVar}}}, right: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: null}}}, want: "record{value: T?}"},
		{name: "table row variable and null", left: Type{Kind: TypeTable, Row: typePointer(tVar)}, right: Type{Kind: TypeTable, Row: typePointer(null)}, want: "table<T?>"},
		{name: "function return variable and null", left: Type{Kind: TypeFunction, Return: typePointer(tVar)}, right: Type{Kind: TypeFunction, Return: typePointer(null)}, want: "function() as T?"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			forward, forwardOK := joinNestedBranchTypes(test.left, test.right)
			reverse, reverseOK := joinNestedBranchTypes(test.right, test.left)
			if !forwardOK || !reverseOK || forward.String() != test.want || reverse.String() != test.want {
				t.Fatalf("forward=%s (%v), reverse=%s (%v); want %s", forward.String(), forwardOK, reverse.String(), reverseOK, test.want)
			}
			if !IsAssignable(test.left, forward) || !IsAssignable(test.right, forward) {
				t.Fatalf("joined type %s must accept both branches", forward.String())
			}
		})
	}
}

func TestTypeInferenceSnapshotsDetachNestedTypesAndDiagnostics(t *testing.T) {
	program, inferred := inferSource(t, "[Name = \"Ada\", Active = true]")
	expression := program.Expression
	original := inferred.Types[expression]
	got, ok := inferred.TypeFor(expression)
	if !ok {
		t.Fatal("TypeFor did not find inferred expression")
	}
	got.Fields[0].Name = "Changed"
	if inferred.Types[expression].Fields[0].Name != original.Fields[0].Name {
		t.Fatal("TypeFor returned aliased type fields")
	}
	snapshot := inferred.Snapshot()
	snapshot.Types[expression].Fields[0].Name = "SnapshotChanged"
	if inferred.Types[expression].Fields[0].Name != original.Fields[0].Name {
		t.Fatal("inference snapshot type mutation changed source")
	}
	all := inferred.TypesSnapshot()
	all[expression].Fields[1].Name = "MapChanged"
	if inferred.Types[expression].Fields[1].Name != original.Fields[1].Name {
		t.Fatal("TypesSnapshot returned aliased type fields")
	}
	if len(snapshot.Diagnostics) != len(inferred.Diagnostics) {
		t.Fatalf("snapshot diagnostics length = %d, want %d", len(snapshot.Diagnostics), len(inferred.Diagnostics))
	}
}

func TestInferTypesGenericBuiltinHigherOrderCallback(t *testing.T) {
	for _, test := range []struct {
		name   string
		source string
		want   string
	}{
		{name: "each callback", source: "HostTransform({1, 2}, each _ + 1)", want: "list<number>"},
		{name: "lambda callback", source: "HostTransform({1, 2}, (value) => \"mapped\")", want: "list<text>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse diagnostics = %v", diagnostics)
			}
			tVariable := Type{Kind: TypeVariable, Name: "T"}
			uVariable := Type{Kind: TypeVariable, Name: "U"}
			listT := Type{Kind: TypeList, Item: typePointer(tVariable)}
			listU := Type{Kind: TypeList, Item: typePointer(uVariable)}
			callback := Type{Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "value", Type: tVariable}},
				Return:     typePointer(uVariable),
			}
			generic := GenericSignature{
				Parameters: []GenericParameter{{Name: "T"}, {Name: "U"}},
				Function: Type{Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{
						{Name: "values", Type: listT},
						{Name: "mapper", Type: callback},
					},
					Return: typePointer(listU),
				},
			}
			registry, err := NewBuiltinRegistry("generic-hof-v1", []BuiltinDescriptor{{
				Name: "HostTransform", GenericSignature: &generic,
			}})
			if err != nil {
				t.Fatal(err)
			}
			inferred := InferTypes(program, ResolveWithRegistry(program, registry))
			if got := inferred.Types[program.Expression]; got.String() != test.want {
				t.Fatalf("generic builtin result = %s, want %s; diagnostics=%#v", got.String(), test.want, inferred.Diagnostics)
			}
			if len(inferred.Diagnostics) != 0 {
				t.Fatalf("generic builtin callback diagnostics = %#v", inferred.Diagnostics)
			}
		})
	}
}

func TestGenericBuiltinCallbackBoundDiagnosticUsesCallbackArgumentSpan(t *testing.T) {
	program, diagnostics := parser.Parse("HostTransform({1, 2}, (value) => \"mapped\")")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tVariable)}
	listU := Type{Kind: TypeList, Item: typePointer(uVariable)}
	number := primitive("number")
	callback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: tVariable}},
		Return:     typePointer(uVariable),
	}
	generic := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}, {Name: "U", UpperBound: &number}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "values", Type: listT},
				{Name: "mapper", Type: callback},
			},
			Return: typePointer(listU),
		},
	}
	registry, err := NewBuiltinRegistry("generic-hof-bound-v1", []BuiltinDescriptor{{
		Name: "HostTransform", GenericSignature: &generic,
	}})
	if err != nil {
		t.Fatal(err)
	}
	invocation := program.Expression.(*ast.InvokeExpr)
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("callback result outside U's upper bound must be diagnosed")
	}
	want := invocation.Arguments[1].GetSpan()
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "generic builtin invocation") {
			found = true
			if diagnostic.Span != want {
				t.Fatalf("generic diagnostic span = %+v, want callback argument span %+v; diagnostic=%#v", diagnostic.Span, want, diagnostic)
			}
		}
	}
	if !found {
		t.Fatalf("missing generic builtin diagnostic: %#v", inferred.Diagnostics)
	}
	if len(inferred.GenericDiagnostics) != 1 {
		t.Fatalf("structured generic diagnostics = %#v, want one entry", inferred.GenericDiagnostics)
	}
	structured := inferred.GenericDiagnostics[0]
	if structured.Code == "" || structured.Message == "" {
		t.Fatalf("structured generic diagnostic is incomplete: %#v", structured)
	}
	if len(structured.Evidence) == 0 {
		t.Fatalf("structured generic diagnostic lost constraint evidence: %#v", structured)
	}
	snapshot := inferred.Snapshot()
	if len(snapshot.GenericDiagnostics) != 1 {
		t.Fatalf("snapshot structured generic diagnostics = %#v", snapshot.GenericDiagnostics)
	}
	if len(snapshot.GenericDiagnostics[0].Evidence) == 0 {
		t.Fatal("snapshot lost generic constraint evidence")
	}
	snapshot.GenericDiagnostics[0].Evidence[0].Type.Name = "snapshot-mutated"
	if inferred.GenericDiagnostics[0].Evidence[0].Type.Name == "snapshot-mutated" {
		t.Fatal("snapshot generic evidence type aliases inference result")
	}
	if len(snapshot.GenericDiagnostics[0].Evidence[0].SourceSegments) > 0 {
		snapshot.GenericDiagnostics[0].Evidence[0].SourceSegments[0] = "snapshot-mutated"
		if inferred.GenericDiagnostics[0].Evidence[0].SourceSegments[0] == "snapshot-mutated" {
			t.Fatal("snapshot generic evidence provenance aliases inference result")
		}
	}
}

func TestGenericBuiltinConflictRetainsBothArgumentLocations(t *testing.T) {
	source := "HostCombine(1, \"text\")"
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variable := Type{Kind: TypeVariable, Name: "T"}
	generic := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "left", Type: variable},
				{Name: "right", Type: variable},
			},
			Return: typePointer(variable),
		},
	}
	registry, err := NewBuiltinRegistry("generic-combine-conflict-v1", []BuiltinDescriptor{{
		Name: "HostCombine", GenericSignature: &generic,
	}})
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.GenericDiagnostics) != 1 {
		t.Fatalf("generic diagnostics = %#v, want one conflict", inferred.GenericDiagnostics)
	}
	invocation, ok := program.Expression.(*ast.InvokeExpr)
	if !ok || len(invocation.Arguments) != 2 {
		t.Fatalf("unexpected invocation AST: %#v", program.Expression)
	}
	secondArgumentSpan := invocation.Arguments[1].Value.GetSpan()
	foundSecond := false
	for _, related := range inferred.GenericDiagnostics[0].Related {
		if related.Location.Start == secondArgumentSpan.Start.Offset &&
			related.Location.End == secondArgumentSpan.End.Offset {
			foundSecond = true
			if !strings.Contains(related.Message, "parameter.right") {
				t.Fatalf("second argument related message = %q, want right parameter provenance", related.Message)
			}
		}
	}
	if !foundSecond {
		t.Fatalf("second conflicting argument location missing from structured diagnostic: %#v", inferred.GenericDiagnostics[0])
	}
}

func TestResolutionTracksLexicalClosureCaptures(t *testing.T) {
	program, diagnostics := parser.Parse("let captured = 10, calculate = (value as number) => let local = 2 in captured + value + local in calculate(3)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	resolution := Resolve(program)
	letExpr, ok := program.Expression.(*ast.LetExpr)
	if !ok || len(letExpr.Bindings) != 2 {
		t.Fatalf("unexpected let expression: %#v", program.Expression)
	}
	function, ok := letExpr.Bindings[1].Value.(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("function binding value = %T", letExpr.Bindings[1].Value)
	}
	captured := resolution.CapturedSymbols(function)
	if len(captured) != 1 || captured[0].Name != "captured" || captured[0].Kind != SymbolLetBinding {
		t.Fatalf("captured symbols = %#v; want only outer let binding captured", captured)
	}
	inferred := InferTypes(program, resolution)
	variables := inferred.CapturedVariables(function)
	if len(variables) != 1 || variables[0].Symbol != captured[0] || variables[0].Type.String() != "number" {
		t.Fatalf("typed closure environment = %#v; want captured:number", variables)
	}
	variables[0].Type.Name = "mutated"
	if got := inferred.CapturedVariables(function)[0].Type.String(); got != "number" {
		t.Fatalf("mutating captured type snapshot changed inference result: %s", got)
	}
	// The accessor returns a detached slice while preserving canonical symbols.
	captured[0] = nil
	if got := resolution.CapturedSymbols(function); len(got) != 1 || got[0] == nil || got[0].Name != "captured" {
		t.Fatalf("mutating capture snapshot changed resolver state: %#v", got)
	}
}

func TestResolutionTracksOuterFunctionParameterCapture(t *testing.T) {
	program, diagnostics := parser.Parse("((outer as number) => (inner as number) => outer + inner)(1)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	resolution := Resolve(program)
	outerInvocation := program.Expression.(*ast.InvokeExpr)
	unwrap := func(expression ast.Expr) ast.Expr {
		for {
			parenthesized, ok := expression.(*ast.ParenthesizedExpr)
			if !ok || parenthesized == nil {
				return expression
			}
			expression = parenthesized.Expression
		}
	}
	outerFunction, ok := unwrap(outerInvocation.Function).(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("outer function expression = %T", unwrap(outerInvocation.Function))
	}
	innerFunction, ok := unwrap(outerFunction.Body).(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("inner function expression = %T", unwrap(outerFunction.Body))
	}
	captured := resolution.CapturedSymbols(innerFunction)
	if len(captured) != 1 || captured[0].Kind != SymbolParameter || captured[0].Name != "outer" {
		t.Fatalf("inner closure captures = %#v; want outer parameter", captured)
	}
	inferred := InferTypes(program, resolution)
	variables := inferred.CapturedVariables(innerFunction)
	if len(variables) != 1 || variables[0].Type.String() != "number" {
		t.Fatalf("typed nested closure environment = %#v; want outer:number", variables)
	}
	if outerCaptures := resolution.CapturedSymbols(outerFunction); len(outerCaptures) != 0 {
		t.Fatalf("outer function unexpectedly captures its own parameter: %#v", outerCaptures)
	}
}

func TestResolutionPropagatesCapturesThroughEnclosingClosures(t *testing.T) {
	unwrap := func(expression ast.Expr) ast.Expr {
		for {
			parenthesized, ok := expression.(*ast.ParenthesizedExpr)
			if !ok || parenthesized == nil {
				return expression
			}
			expression = parenthesized.Expression
		}
	}
	t.Run("outer binding is forwarded by every closure", func(t *testing.T) {
		program, diagnostics := parser.Parse("let captured = 10, outer = () => () => captured in outer()")
		if len(diagnostics) != 0 {
			t.Fatalf("parse diagnostics = %v", diagnostics)
		}
		resolution := Resolve(program)
		letExpr := program.Expression.(*ast.LetExpr)
		outer, ok := unwrap(letExpr.Bindings[1].Value).(*ast.FunctionExpr)
		if !ok {
			t.Fatalf("outer function = %T", unwrap(letExpr.Bindings[1].Value))
		}
		inner, ok := unwrap(outer.Body).(*ast.FunctionExpr)
		if !ok {
			t.Fatalf("inner function = %T", unwrap(outer.Body))
		}
		for name, function := range map[string]*ast.FunctionExpr{"outer": outer, "inner": inner} {
			captures := resolution.CapturedSymbols(function)
			if len(captures) != 1 || captures[0].Name != "captured" {
				t.Fatalf("%s captures = %#v; want forwarded captured binding", name, captures)
			}
		}
		inferred := InferTypes(program, resolution)
		for name, function := range map[string]*ast.FunctionExpr{"outer": outer, "inner": inner} {
			variables := inferred.CapturedVariables(function)
			if len(variables) != 1 || variables[0].Type.String() != "number" {
				t.Fatalf("%s typed captures = %#v; want captured:number", name, variables)
			}
		}
	})
	t.Run("activation local is not captured by its owner", func(t *testing.T) {
		program, diagnostics := parser.Parse("let outer = () => let local = 1 in () => local in outer()")
		if len(diagnostics) != 0 {
			t.Fatalf("parse diagnostics = %v", diagnostics)
		}
		resolution := Resolve(program)
		letExpr := program.Expression.(*ast.LetExpr)
		outer, ok := unwrap(letExpr.Bindings[0].Value).(*ast.FunctionExpr)
		if !ok {
			t.Fatalf("outer function = %T", unwrap(letExpr.Bindings[0].Value))
		}
		inner, ok := unwrap(outer.Body.(*ast.LetExpr).In).(*ast.FunctionExpr)
		if !ok {
			t.Fatalf("inner function = %T", unwrap(outer.Body.(*ast.LetExpr).In))
		}
		if captures := resolution.CapturedSymbols(outer); len(captures) != 0 {
			t.Fatalf("outer captures = %#v; activation local must not be captured by owner", captures)
		}
		if captures := resolution.CapturedSymbols(inner); len(captures) != 1 || captures[0].Name != "local" {
			t.Fatalf("inner captures = %#v; want local", captures)
		}
	})
}

func TestInferTypesContextualParameterFlowsIntoNestedClosureCapture(t *testing.T) {
	program, diagnostics := parser.Parse("Transform({1}, (x) => () => x)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	variableT := Type{Kind: TypeVariable, Name: "T"}
	variableU := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(variableT)}
	listU := Type{Kind: TypeList, Item: typePointer(variableU)}
	callback := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: variableT}}, Return: typePointer(variableU)}
	transform := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "values", Type: listT}, {Name: "mapper", Type: callback}}, Return: typePointer(listU)}
	registry, err := NewBuiltinRegistry("closure-context-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &transform}})
	if err != nil {
		t.Fatal(err)
	}
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	if got := inferred.Types[program.Expression].String(); got != "list<function() as number>" {
		t.Fatalf("transform result = %s; diagnostics=%#v", got, inferred.Diagnostics)
	}
	invocation := program.Expression.(*ast.InvokeExpr)
	unwrap := func(expression ast.Expr) ast.Expr {
		for {
			parenthesized, ok := expression.(*ast.ParenthesizedExpr)
			if !ok || parenthesized == nil {
				return expression
			}
			expression = parenthesized.Expression
		}
	}
	outer, ok := unwrap(invocation.Arguments[1].Value).(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("mapper callback = %T", unwrap(invocation.Arguments[1].Value))
	}
	inner, ok := unwrap(outer.Body).(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("nested callback = %T", unwrap(outer.Body))
	}
	captures := inferred.CapturedVariables(inner)
	if len(captures) != 1 || captures[0].Symbol.Name != "x" || captures[0].Type.String() != "number" {
		t.Fatalf("nested closure captures = %#v; want x:number", captures)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesForwardFunctionReturnReachesFixedPoint(t *testing.T) {
	program, inferred := inferSource(t, "let first = () => second(), second = () => 1 in first()")
	if got := inferred.Types[program.Expression].String(); got != "number" {
		t.Fatalf("forward recursive dependency result = %s; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("forward function dependency produced diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesMutuallyRecursiveFunctionReturnPropagatesAcrossBindings(t *testing.T) {
	program, inferred := inferSource(t, "let first = () => second(), second = () => third(), third = () => 42 in first()")
	if got := inferred.Types[program.Expression].String(); got != "number" {
		t.Fatalf("multi-hop function dependency result = %s; diagnostics=%#v", got, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("multi-hop function dependency produced diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesFixedPointRetainsDeclaredReturnContract(t *testing.T) {
	program, inferred := inferSource(t, "let first = () => second(), second = () as number => ExternalName() in first()")
	if got := inferred.Types[program.Expression].String(); got != "number" {
		t.Fatalf("forward declared return contract = %s; diagnostics=%#v", got, inferred.Diagnostics)
	}
}

func TestInferTypesFixedPointDoesNotDuplicateDiagnostics(t *testing.T) {
	_, inferred := inferSource(t, "let first = () => second(), second = () => if true then 1 else \"invalid\" in first()")
	count := 0
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "incompatible expression branch types") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("fixed-point passes emitted %d copies of branch diagnostic: %#v", count, inferred.Diagnostics)
	}
}

func TestTypeInferenceExposesDetachedLetBindingTypes(t *testing.T) {
	program, inferred := inferSource(t, "let value = 40, calculate = (x as number) => x + value in calculate(2)")
	letExpr, ok := program.Expression.(*ast.LetExpr)
	if !ok {
		t.Fatalf("program expression = %T, want let expression", program.Expression)
	}
	valueType, ok := inferred.BindingTypeFor(letExpr.Bindings[0])
	if !ok || valueType.String() != "number" {
		t.Fatalf("value binding type = %s, present=%v; want number", valueType.String(), ok)
	}
	functionType, ok := inferred.BindingTypeFor(letExpr.Bindings[1])
	if !ok || functionType.Kind != TypeFunction || functionType.Return == nil || functionType.Return.String() != "number" {
		t.Fatalf("function binding type = %s, present=%v; want function returning number", functionType.String(), ok)
	}
	valueType.Name = "mutated"
	if got, _ := inferred.BindingTypeFor(letExpr.Bindings[0]); got.String() != "number" {
		t.Fatalf("mutating returned binding type changed inference: %s", got.String())
	}
	snapshot := inferred.Snapshot()
	snapshotType, ok := snapshot.BindingTypeFor(letExpr.Bindings[0])
	if !ok || snapshotType.String() != "number" {
		t.Fatalf("snapshot binding type = %s, present=%v; want number", snapshotType.String(), ok)
	}
	snapshotType.Name = "snapshot mutation"
	if got, _ := inferred.BindingTypeFor(letExpr.Bindings[0]); got.String() != "number" {
		t.Fatalf("mutating snapshot binding type changed original inference: %s", got.String())
	}
}
