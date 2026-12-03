package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMergeSemanticTypesAnyAbsorbsNullable(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	nullableAny := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.AnyType())}
	nullableUnknown := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.UnknownType())}
	cases := []struct {
		name string
		left semantic.Type
		right semantic.Type
	}{
		{name: "any with nullable", left: semantic.AnyType(), right: nullableNumber},
		{name: "nullable with any", left: nullableNumber, right: semantic.AnyType()},
		{name: "unknown with nullable", left: semantic.UnknownType(), right: nullableNumber},
		{name: "nullable with unknown", left: nullableNumber, right: semantic.UnknownType()},
		{name: "nullable any with concrete", left: nullableAny, right: number},
		{name: "nullable unknown with concrete", left: nullableUnknown, right: number},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeSemanticTypes(tc.left, tc.right)
			if got.Kind != semantic.TypeAny || got.String() != "any" {
				t.Fatalf("merged type = %#v (%s), want any", got, got.String())
			}
		})
	}
}

func TestMergeSemanticTypesPreservesRealNullability(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	cases := []struct {
		name string
		left semantic.Type
		right semantic.Type
		want string
	}{
		{name: "nullable and required", left: nullableNumber, right: number, want: "number?"},
		{name: "null and required", left: semantic.Type{Kind: semantic.TypeNull}, right: number, want: "number?"},
		{name: "same nullable", left: nullableNumber, right: nullableNumber, want: "number?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeSemanticTypes(tc.left, tc.right)
			if got.String() != tc.want {
				t.Fatalf("merged type = %s, want %s", got.String(), tc.want)
			}
		})
	}
}

func TestMergeSemanticTypesRecursivelyMergesNestedRecordNullability(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "payload", Type: semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
			{Name: "value", Type: number},
			{Name: "label", Type: text},
		}}},
	}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "payload", Type: semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
			{Name: "value", Type: nullableNumber},
			{Name: "extra", Type: text},
		}}},
	}}
	got := mergeSemanticTypes(left, right)
	if got.Kind != semantic.TypeRecord || len(got.Fields) != 1 {
		t.Fatalf("merged root = %#v", got)
	}
	payload := got.Fields[0]
	if payload.Type.Kind != semantic.TypeRecord {
		t.Fatalf("payload type = %#v", payload.Type)
	}
	nested := make(map[string]semantic.TypeField)
	for _, field := range payload.Type.Fields {
		nested[field.Name] = field
	}
	if field := nested["value"]; field.Type.String() != "number?" {
		t.Fatalf("payload.value = %s, want number?", field.Type.String())
	}
	if field := nested["label"]; !field.Optional || field.Type.String() != "text" {
		t.Fatalf("payload.label = %#v, want Optional text", field)
	}
	if field := nested["extra"]; !field.Optional || field.Type.String() != "text" {
		t.Fatalf("payload.extra = %#v, want Optional text", field)
	}
}




func TestMergedFunctionTypeAcceptsBothSourceSignatures(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "input", Type: number, Optional: true}}, Return: &number}
	right := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "value", Type: number}}, Return: &number}
	joined := mergeSemanticTypes(left, right)
	if joined.Kind != semantic.TypeFunction { t.Fatalf("joined type = %s, want function", joined.String()) }
	if !semantic.IsAssignable(left, joined) { t.Fatalf("left signature %s is not assignable to join %s", left.String(), joined.String()) }
	if !semantic.IsAssignable(right, joined) { t.Fatalf("right signature %s is not assignable to join %s", right.String(), joined.String()) }
	if joined.Parameters[0].Optional { t.Fatal("joined signature must not promise optionality when one input requires the parameter") }
}

func TestMergeSemanticTypesFunctionSignatures(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	logical := semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}
	cases := []struct { name string; left, right semantic.Type; want string }{
		{name: "same parameter with merged return", left: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &number}, right: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &text}, want: "function(x: number) as any"},
		{name: "optional only when both optional", left: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number, Optional: true}}, Return: &number}, right: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &number}, want: "function(x: number) as number"},
		{name: "different parameter names become positional", left: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &number}, right: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "value", Type: number}}, Return: &number}, want: "function(: number) as number"},
		{name: "different parameter types widen whole function", left: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &number}, right: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: logical}}, Return: &number}, want: "any"},
		{name: "different arity widens whole function", left: semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &number}, right: semantic.Type{Kind: semantic.TypeFunction, Return: &number}, want: "any"},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { got := mergeSemanticTypes(tc.left, tc.right); if got.String() != tc.want { t.Fatalf("merged = %q, want %q", got.String(), tc.want) } }) }
}


func TestMergeFunctionTypesUsesNarrowestCompatibleParameterDomain(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	any := semantic.AnyType()
	left := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "value", Type: any}}, Return: &number}
	right := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "value", Type: number}}, Return: &number}
	joined := mergeSemanticTypes(left, right)
	if joined.Kind != semantic.TypeFunction { t.Fatalf("joined = %s, want function", joined.String()) }
	if got := joined.Parameters[0].Type.String(); got != "number" { t.Fatalf("joined parameter = %s, want number", got) }
	if !semantic.IsAssignable(left, joined) || !semantic.IsAssignable(right, joined) { t.Fatalf("joined signature %s must accept both source signatures", joined.String()) }
}



// TestMergeSemanticTypesAcceptsBothInputs exercises the common-supertype
// invariant across structural and scalar type families. A merge result must
// accept either input according to the semantic assignability rules.
func TestMergeSemanticTypesAcceptsBothInputs(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.NullableType(number)
	recordA := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
		{Name: "name", Type: text},
	}}
	recordB := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: nullableNumber},
		{Name: "active", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}},
	}}
	openRecord := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
	}}
	listA := semantic.Type{Kind: semantic.TypeList, Item: typePointer(recordA)}
	listB := semantic.Type{Kind: semantic.TypeList, Item: typePointer(recordB)}
	tableA := semantic.Type{Kind: semantic.TypeTable, Row: typePointer(recordA)}
	tableB := semantic.Type{Kind: semantic.TypeTable, Row: typePointer(recordB)}
	functionA := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: semantic.AnyType()}}, Return: &number}
	functionB := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}}, Return: &text}
	types := []struct {
		name string
		typeInfo semantic.Type
	}{
		{"number", number},
		{"text", text},
		{"nullable number", nullableNumber},
		{"record A", recordA},
		{"record B", recordB},
		{"open record", openRecord},
		{"list A", listA},
		{"list B", listB},
		{"table A", tableA},
		{"table B", tableB},
		{"function A", functionA},
		{"function B", functionB},
		{"null", semantic.Type{Kind: semantic.TypeNull}},
	}
	for i := range types {
		for j := i; j < len(types); j++ {
			left, right := types[i], types[j]
			t.Run(left.name+"__"+right.name, func(t *testing.T) {
				joined := mergeSemanticTypes(left.typeInfo, right.typeInfo)
				if !semantic.IsAssignable(left.typeInfo, joined) {
					t.Errorf("left %s is not assignable to merged %s", left.typeInfo.String(), joined.String())
				}
				if !semantic.IsAssignable(right.typeInfo, joined) {
					t.Errorf("right %s is not assignable to merged %s", right.typeInfo.String(), joined.String())
				}
			})
		}
	}
}

func TestMergeFunctionTypesRejectsIncomparableParameterDomains(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Type: number}}, Return: &number}
	right := semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Type: text}}, Return: &number}
	if got := mergeSemanticTypes(left, right); got.Kind != semantic.TypeAny { t.Fatalf("joined = %s, want any", got.String()) }
}
