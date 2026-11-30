package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func primitive(name string) Type { return Type{Kind: TypePrimitive, Name: name} }

func TestTypeFromASTNormalizesPrimitiveAndNullableTypes(t *testing.T) {
	got := TypeFromAST(&ast.NullableType{Inner: &ast.PrimitiveType{Name: "NUMBER"}})
	if got.Kind != TypeNullable || got.Item == nil || got.Item.Kind != TypePrimitive || got.Item.Name != "number" {
		t.Fatalf("normalized type = %#v", got)
	}
	if got.String() != "number?" { t.Fatalf("type string = %q", got.String()) }
	if TypeFromAST(&ast.PrimitiveType{Name: "any"}).Kind != TypeAny { t.Fatal("any should normalize to TypeAny") }
	if TypeFromAST(&ast.PrimitiveType{Name: "null"}).Kind != TypeNull { t.Fatal("null should normalize to TypeNull") }
}

func TestTypeFromASTBuildsStructuralTypes(t *testing.T) {
	source := &ast.RecordType{Open: true, Fields: []*ast.RecordTypeField{
		{Name: &ast.Identifier{Name: "Name"}, Type: &ast.PrimitiveType{Name: "text"}},
		{Name: &ast.Identifier{Name: "Age"}, Type: &ast.PrimitiveType{Name: "number"}, Optional: true},
	}}
	got := TypeFromAST(source)
	if got.Kind != TypeRecord || !got.Open || len(got.Fields) != 2 || !got.Fields[1].Optional {
		t.Fatalf("record type = %#v", got)
	}
	list := TypeFromAST(&ast.ListType{Item: &ast.PrimitiveType{Name: "text"}})
	if list.Kind != TypeList || list.Item == nil || list.Item.String() != "text" {
		t.Fatalf("list type = %#v", list)
	}
	function := TypeFromAST(&ast.FunctionType{
		Parameters: []*ast.FunctionTypeParameter{{Name: &ast.Identifier{Name: "x"}, Type: &ast.PrimitiveType{Name: "number"}}},
		Return: &ast.PrimitiveType{Name: "text"},
	})
	if function.Kind != TypeFunction || len(function.Parameters) != 1 || function.Return == nil || function.Return.String() != "text" {
		t.Fatalf("function type = %#v", function)
	}
}

func TestIsAssignablePrimitiveAndNullableRules(t *testing.T) {
	if !IsAssignable(primitive("number"), AnyType()) { t.Fatal("every value should be assignable to any") }
	if !IsAssignable(primitive("number"), Type{Kind: TypeNullable, Item: typePointer(primitive("number"))}) {
		t.Fatal("non-null number should be assignable to nullable number")
	}
	if !IsAssignable(Type{Kind: TypeNull}, Type{Kind: TypeNullable, Item: typePointer(primitive("text"))}) {
		t.Fatal("null should be assignable to nullable type")
	}
	if IsAssignable(primitive("text"), primitive("number")) { t.Fatal("different primitive types must not be assignable") }
	if IsAssignable(Type{Kind: TypeNull}, primitive("number")) { t.Fatal("null must not be assignable to non-null primitive") }
	if IsAssignable(Type{Kind: TypeNullable, Item: typePointer(primitive("number"))}, primitive("number")) {
		t.Fatal("nullable source must not be assignable to non-null target")
	}
	if !IsAssignable(UnknownType(), primitive("number")) { t.Fatal("unknown should avoid cascading incompatibility errors") }
}

func TestIsAssignableRecordOptionalAndOpenFields(t *testing.T) {
	source := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Name", Type: primitive("text")}, {Name: "Age", Type: primitive("number"), Optional: true}}}
	target := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Name", Type: primitive("text")}, {Name: "Age", Type: primitive("number"), Optional: true}}}
	if !IsAssignable(source, target) { t.Fatal("identical record shape should be assignable") }
	requiredAge := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Name", Type: primitive("text")}, {Name: "Age", Type: primitive("number")}}}
	if IsAssignable(source, requiredAge) { t.Fatal("optional source field cannot satisfy required target field") }
	missingRequired := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Name", Type: primitive("text")}}}
	if IsAssignable(missingRequired, requiredAge) { t.Fatal("missing required target field must fail") }
	openTarget := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "Name", Type: primitive("text")}}}
	if !IsAssignable(source, openTarget) { t.Fatal("open target should accept additional optional source fields") }
}

func TestIsAssignableFunctionVariance(t *testing.T) {
	source := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: AnyType()}}, Return: typePointer(primitive("number"))}
	target := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, Return: typePointer(AnyType())}
	if !IsAssignable(source, target) { t.Fatal("function parameters should be contravariant and return type covariant") }
}
