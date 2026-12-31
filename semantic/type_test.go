package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestTypeFromASTNormalizesPrimitiveAndNullableTypes(t *testing.T) {
	got := TypeFromAST(&ast.NullableType{Inner: &ast.PrimitiveType{Name: "NUMBER"}})
	if got.Kind != TypeNullable || got.Item == nil || got.Item.Kind != TypePrimitive || got.Item.Name != "number" {
		t.Fatalf("normalized type = %#v", got)
	}
	if got.String() != "number?" { t.Fatalf("type string = %q", got.String()) }
	if TypeFromAST(&ast.PrimitiveType{Name: "any"}).Kind != TypeAny { t.Fatal("any should normalize to TypeAny") }
	if TypeFromAST(&ast.PrimitiveType{Name: "null"}).Kind != TypeNull { t.Fatal("null should normalize to TypeNull") }
}

func TestTypeFromASTMakesOptionalFunctionParametersNullable(t *testing.T) {
	function := TypeFromAST(&ast.FunctionType{
		Parameters: []*ast.FunctionTypeParameter{
			{Name: &ast.Identifier{Name: "required"}, Type: &ast.PrimitiveType{Name: "number"}},
			{Name: &ast.Identifier{Name: "optional"}, Type: &ast.PrimitiveType{Name: "text"}, Optional: true},
			{Name: &ast.Identifier{Name: "alreadyNullable"}, Type: &ast.NullableType{Inner: &ast.PrimitiveType{Name: "logical"}}, Optional: true},
		},
		Return: &ast.PrimitiveType{Name: "any"},
	})
	if len(function.Parameters) != 3 {
		t.Fatalf("parameter count = %d, want 3", len(function.Parameters))
	}
	if function.Parameters[0].Type.Kind != TypePrimitive {
		t.Fatalf("required parameter type = %s, want number", function.Parameters[0].Type)
	}
	if got := function.Parameters[1].Type.String(); got != "text?" {
		t.Fatalf("optional parameter type = %s, want text?", got)
	}
	if got := function.Parameters[2].Type.String(); got != "logical?" {
		t.Fatalf("already nullable optional parameter type = %s, want logical?", got)
	}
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

func TestIsAssignableOpenRecordAndFunctionOptionality(t *testing.T) {
	closed := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Name", Type: primitive("text")}}}
	openSource := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "Name", Type: primitive("text")}}}
	if IsAssignable(openSource, closed) { t.Fatal("open source must not satisfy a closed target") }
	if !IsAssignable(closed, openSource) { t.Fatal("closed source with required known fields should satisfy an open target") }

	// The target contract permits callers to omit x; the source function
	// must permit the same call. A source accepting optional x can satisfy
	// a target requiring x because every target call supplies it.
	optionalSource := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number"), Optional: true}}, Return: typePointer(primitive("number"))}
	requiredTarget := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, Return: typePointer(primitive("number"))}
	optionalTarget := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number"), Optional: true}}, Return: typePointer(primitive("number"))}
	requiredSource := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, Return: typePointer(primitive("number"))}
	if !IsAssignable(optionalSource, requiredTarget) { t.Fatal("optional source parameter should accept required target calls") }
	if IsAssignable(requiredSource, optionalTarget) { t.Fatal("required source parameter cannot satisfy optional target calls") }
}

func TestIsAssignableStructuralCompatibilityMatrix(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	numberList := Type{Kind: TypeList, Item: typePointer(number)}
	anyList := Type{Kind: TypeList, Item: typePointer(AnyType())}
	numberRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "N", Type: number}}}
	textRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "N", Type: text}}}
	cases := []struct { name string; source, target Type; want bool }{
		{"list covariance", numberList, anyList, true},
		{"list mismatch", numberList, Type{Kind: TypeList, Item: typePointer(text)}, false},
		{"table row covariance", Type{Kind: TypeTable, Row: typePointer(numberRow)}, Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Open: true, Fields: numberRow.Fields})}, true},
		{"table row mismatch", Type{Kind: TypeTable, Row: typePointer(numberRow)}, Type{Kind: TypeTable, Row: typePointer(textRow)}, false},
		{"unknown source remains permissive", UnknownType(), number, true},
		{"unknown target remains permissive", number, UnknownType(), true},
		{"any source", AnyType(), number, true},
		{"nullable to nonnullable", Type{Kind: TypeNullable, Item: typePointer(number)}, number, false},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { if got := IsAssignable(tc.source, tc.target); got != tc.want { t.Fatalf("IsAssignable(%s, %s) = %v, want %v", tc.source.String(), tc.target.String(), got, tc.want) } }) }
}


func TestIsAssignableRejectsOptionalUnknownFieldsForClosedRecord(t *testing.T) {
	source := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Name", Type: primitive("text")},
		{Name: "Extra", Type: primitive("number"), Optional: true},
	}}
	target := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Name", Type: primitive("text")},
	}}
	if IsAssignable(source, target) {
		t.Fatal("a source that may contain an undeclared optional field cannot satisfy a closed record")
	}
	openTarget := Type{Kind: TypeRecord, Open: true, Fields: target.Fields}
	if !IsAssignable(source, openTarget) {
		t.Fatal("an open target should accept an optional additional source field")
	}
}

func TestIsAssignableTreatsMissingNestedTypesAsUnknown(t *testing.T) {
	unknownList := Type{Kind: TypeList}
	numberList := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	if !IsAssignable(unknownList, numberList) || !IsAssignable(numberList, unknownList) {
		t.Fatal("missing list item type should follow the permissive unknown-type rule")
	}
	unknownTable := Type{Kind: TypeTable}
	numberTable := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "N", Type: primitive("number")}}})}
	if !IsAssignable(unknownTable, numberTable) || !IsAssignable(numberTable, unknownTable) {
		t.Fatal("missing table row type should follow the permissive unknown-type rule")
	}
	unknownReturn := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}}
	numberReturn := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, Return: typePointer(primitive("number"))}
	if !IsAssignable(unknownReturn, numberReturn) || !IsAssignable(numberReturn, unknownReturn) {
		t.Fatal("missing function return type should follow the permissive unknown-type rule")
	}
}


func TestNullableTypeCanonicalizesTopTypesAndNestedWrappers(t *testing.T) {
	number := primitive("number")
	cases := []struct { name string; input Type; want string }{
		{name: "any", input: AnyType(), want: "any"},
		{name: "unknown", input: UnknownType(), want: "unknown"},
		{name: "null", input: Type{Kind: TypeNull}, want: "null"},
		{name: "never", input: NeverType(), want: "null"},
		{name: "number", input: number, want: "number?"},
		{name: "already nullable", input: NullableType(number), want: "number?"},
		{name: "nested nullable", input: Type{Kind: TypeNullable, Item: typePointer(NullableType(number))}, want: "number?"},
		{name: "nullable with missing item", input: Type{Kind: TypeNullable}, want: "unknown"},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { if got := NullableType(tc.input).String(); got != tc.want { t.Fatalf("NullableType(%s) = %q, want %q", tc.input.String(), got, tc.want) } }) }
}

func TestTypeFromASTCanonicalizesNullableTopTypes(t *testing.T) {
	cases := []struct { name string; inner ast.TypeExpr; want string }{
		{name: "nullable any", inner: &ast.PrimitiveType{Name: "any"}, want: "any"},
		{name: "nullable null", inner: &ast.PrimitiveType{Name: "null"}, want: "null"},
		{name: "nullable number", inner: &ast.PrimitiveType{Name: "number"}, want: "number?"},
		{name: "nested nullable number", inner: &ast.NullableType{Inner: &ast.PrimitiveType{Name: "number"}}, want: "number?"},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { got := TypeFromAST(&ast.NullableType{Inner: tc.inner}).String(); if got != tc.want { t.Fatalf("TypeFromAST = %q, want %q", got, tc.want) } }) }
}


func TestIsAssignableFunctionParameterAnyDomainIsContravariant(t *testing.T) {
	number := primitive("number")
	any := AnyType()
	function := func(parameter Type) Type { return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: parameter}}, Return: typePointer(number)} }
	if !IsAssignable(function(any), function(number)) {
		t.Fatal("a function accepting any value should satisfy a number-only parameter contract")
	}
	if IsAssignable(function(number), function(any)) {
		t.Fatal("a number-only function must not satisfy a contract whose callers may pass any value")
	}
	if !IsAssignable(function(number), function(UnknownType())) || !IsAssignable(function(UnknownType()), function(number)) {
		t.Fatal("unknown parameter types should remain permissive during incomplete inference")
	}
	nullableNumber := NullableType(number)
	if !IsAssignable(function(nullableNumber), function(number)) {
		t.Fatal("a function accepting nullable numbers should satisfy a number-only contract")
	}
	if IsAssignable(function(number), function(nullableNumber)) {
		t.Fatal("a number-only function must not satisfy a nullable-number contract")
	}
}


func TestIsAssignableFunctionReturnAnyIsCovariant(t *testing.T) {
	number := primitive("number")
	any := AnyType()
	function := func(result Type) Type { return Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(result)} }
	if !IsAssignable(function(number), function(any)) {
		t.Fatal("a function returning number should satisfy a contract allowing any return value")
	}
	if IsAssignable(function(any), function(number)) {
		t.Fatal("a function returning any must not promise a concrete number result")
	}
	if !IsAssignable(function(UnknownType()), function(number)) || !IsAssignable(function(number), function(UnknownType())) {
		t.Fatal("unknown return types should remain permissive during incomplete inference")
	}
	nullableNumber := NullableType(number)
	if !IsAssignable(function(number), function(nullableNumber)) {
		t.Fatal("a function returning number should satisfy a nullable-number result contract")
	}
	if IsAssignable(function(nullableNumber), function(number)) {
		t.Fatal("a function returning nullable number must not satisfy a non-null number result contract")
	}
}


func TestMergeTypesPublicStructuralAPI(t *testing.T) {
	number := Type{Kind: TypePrimitive, Name: "number"}
	text := Type{Kind: TypePrimitive, Name: "text"}
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "name", Type: text},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: NullableType(number)},
		{Name: "active", Type: Type{Kind: TypePrimitive, Name: "logical"}},
	}}
	joined := MergeTypes(left, right)
	if joined.Kind != TypeRecord { t.Fatalf("MergeTypes returned %s, want record", joined.String()) }
	if !IsAssignable(left, joined) || !IsAssignable(right, joined) {
		t.Fatalf("merged schema %s must accept both source records", joined.String())
	}
	fields := make(map[string]TypeField, len(joined.Fields))
	for _, field := range joined.Fields { fields[field.Name] = field }
	if got := fields["id"].Type.String(); got != "number?" { t.Fatalf("id type = %s, want number?", got) }
	if !fields["name"].Optional || !fields["active"].Optional {
		t.Fatal("fields absent from one input must be optional in the merged schema")
	}
}

func TestMergeTypesWideningAndNullability(t *testing.T) {
	number := Type{Kind: TypePrimitive, Name: "number"}
	cases := []struct { name string; left, right Type; want string }{
		{"same primitive", number, number, "number"},
		{"different primitive", number, Type{Kind: TypePrimitive, Name: "text"}, "any"},
		{"null with primitive", Type{Kind: TypeNull}, number, "number?"},
		{"any absorbs nullable", AnyType(), NullableType(number), "any"},
		{"unknown widens", UnknownType(), number, "any"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MergeTypes(tc.left, tc.right).String(); got != tc.want { t.Fatalf("MergeTypes = %s, want %s", got, tc.want) }
		})
	}
}


func TestMergeTypesCommonSupertypeAcrossStructuralFamilies(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")
	recordA := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "name", Type: text},
	}}
	recordB := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "active", Type: logical},
		{Name: "id", Type: NullableType(number)},
	}}
	openRecord := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: number},
	}}
	listA := Type{Kind: TypeList, Item: typePointer(recordA)}
	listB := Type{Kind: TypeList, Item: typePointer(recordB)}
	tableA := Type{Kind: TypeTable, Row: typePointer(recordA)}
	tableB := Type{Kind: TypeTable, Row: typePointer(recordB)}
	functionA := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: AnyType(), Optional: true},
	}, Return: typePointer(number)}
	functionB := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "input", Type: number},
	}, Return: typePointer(text)}

	values := []struct {
		name string
		typeInfo Type
	}{
		{"number", number},
		{"text", text},
		{"logical", logical},
		{"nullable number", NullableType(number)},
		{"null", Type{Kind: TypeNull}},
		{"any", AnyType()},
		{"unknown", UnknownType()},
		{"record A", recordA},
		{"record B", recordB},
		{"open record", openRecord},
		{"list A", listA},
		{"list B", listB},
		{"table A", tableA},
		{"table B", tableB},
		{"function A", functionA},
		{"function B", functionB},
	}

	for i := range values {
		for j := range values {
			left, right := values[i], values[j]
			t.Run(left.name+"__"+right.name, func(t *testing.T) {
				joined := MergeTypes(left.typeInfo, right.typeInfo)
				if !IsAssignable(left.typeInfo, joined) {
					t.Errorf("left %s is not assignable to merged %s", left.typeInfo.String(), joined.String())
				}
				if !IsAssignable(right.typeInfo, joined) {
					t.Errorf("right %s is not assignable to merged %s", right.typeInfo.String(), joined.String())
				}
			})
		}
	}
}

func TestMergeTypesIsCommutativeAndIdempotent(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")
	recordAB := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "name", Type: text},
	}}
	recordBA := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "name", Type: text},
		{Name: "id", Type: number},
	}}
	openRecord := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "id", Type: number}}}
	optionalFunction := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}}, Return: typePointer(text)}
	requiredNullableFunction := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: NullableType(number)}}, Return: typePointer(text)}
	values := []struct {
		name string
		typeInfo Type
	}{
		{"number", number},
		{"text", text},
		{"logical", logical},
		{"nullable number", NullableType(number)},
		{"null", Type{Kind: TypeNull}},
		{"any", AnyType()},
		{"unknown", UnknownType()},
		{"list", Type{Kind: TypeList, Item: typePointer(number)}},
		{"record AB", recordAB},
		{"record BA", recordBA},
		{"open record", openRecord},
		{"table", Type{Kind: TypeTable, Row: typePointer(recordAB)}},
		{"optional function", optionalFunction},
		{"required nullable function", requiredNullableFunction},
	}
	equivalent := func(left, right Type) bool {
		return IsAssignable(left, right) && IsAssignable(right, left)
	}
	for _, value := range values {
		t.Run("idempotent/"+value.name, func(t *testing.T) {
			joined := MergeTypes(value.typeInfo, value.typeInfo)
			if !equivalent(joined, value.typeInfo) {
				t.Fatalf("MergeTypes(T,T) = %s, not semantically equivalent to %s", joined, value.typeInfo)
			}
		})
	}
	for i := range values {
		for j := i + 1; j < len(values); j++ {
			left, right := values[i], values[j]
			t.Run("commutative/"+left.name+"/"+right.name, func(t *testing.T) {
				forward := MergeTypes(left.typeInfo, right.typeInfo)
				reverse := MergeTypes(right.typeInfo, left.typeInfo)
				if !equivalent(forward, reverse) {
					t.Fatalf("MergeTypes(%s,%s) = %s but reverse = %s; results are not semantically equivalent",
						left.typeInfo, right.typeInfo, forward, reverse)
				}
			})
		}
	}
}

func TestMergeTypesAssociativeAcrossStructuralFamilies(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")
	recordA := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "name", Type: text},
	}}
	recordB := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: NullableType(number)},
		{Name: "active", Type: logical},
	}}
	recordC := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "name", Type: text, Optional: true},
		{Name: "active", Type: logical},
	}}
	functionA := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "x", Type: AnyType()}},
		Return: typePointer(number),
	}
	functionB := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return: typePointer(NullableType(number)),
	}
	functionC := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: NullableType(number)}},
		Return: typePointer(text),
	}
	values := []struct {
		name string
		typeInfo Type
	}{
		{"number", number},
		{"text", text},
		{"logical", logical},
		{"nullable number", NullableType(number)},
		{"null", Type{Kind: TypeNull}},
		{"any", AnyType()},
		{"unknown", UnknownType()},
		{"list number", Type{Kind: TypeList, Item: typePointer(number)}},
		{"list nullable number", Type{Kind: TypeList, Item: typePointer(NullableType(number))}},
		{"record A", recordA},
		{"record B", recordB},
		{"record C", recordC},
		{"table A", Type{Kind: TypeTable, Row: typePointer(recordA)}},
		{"table B", Type{Kind: TypeTable, Row: typePointer(recordB)}},
		{"function A", functionA},
		{"function B", functionB},
		{"function C", functionC},
	}
	equivalent := func(left, right Type) bool {
		return IsAssignable(left, right) && IsAssignable(right, left)
	}
	for i := range values {
		for j := range values {
			for k := range values {
				a, b, c := values[i], values[j], values[k]
				t.Run(a.name+"/"+b.name+"/"+c.name, func(t *testing.T) {
					leftAssociated := MergeTypes(MergeTypes(a.typeInfo, b.typeInfo), c.typeInfo)
					rightAssociated := MergeTypes(a.typeInfo, MergeTypes(b.typeInfo, c.typeInfo))
					if !equivalent(leftAssociated, rightAssociated) {
						t.Fatalf("merge is not associative for (%s, %s, %s): left-associated=%s, right-associated=%s",
							a.typeInfo, b.typeInfo, c.typeInfo, leftAssociated, rightAssociated)
					}
				})
			}
		}
	}
}

func TestMergeTypesOpenAndClosedRecordCompatibility(t *testing.T) {
	number := primitive("number")
	closed := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
	}}
	open := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "extra", Type: primitive("text"), Optional: true},
	}}

	joined := MergeTypes(closed, open)
	if joined.Kind != TypeRecord || !joined.Open {
		t.Fatalf("merged type = %s, want open record", joined.String())
	}
	if !IsAssignable(closed, joined) || !IsAssignable(open, joined) {
		t.Fatalf("merged type %s must accept both closed and open inputs", joined.String())
	}
	fields := make(map[string]TypeField, len(joined.Fields))
	for _, field := range joined.Fields {
		fields[field.Name] = field
	}
	if field, ok := fields["extra"]; !ok || !field.Optional {
		t.Fatalf("extra field = %#v, exists=%v; want optional field", field, ok)
	}
}


func TestFunctionAssignableIgnoresFormalParameterNames(t *testing.T) {
	number := primitive("number")
	function := func(name string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: name, Type: number}},
			Return: typePointer(number),
		}
	}
	cases := [][2]Type{
		{function("value"), function("value")},
		{function("value"), function("input")},
		{function("value"), function("")},
		{function(""), function("value")},
	}
	for index, pair := range cases {
		if !IsAssignable(pair[0], pair[1]) {
			t.Fatalf("case %d: parameter names must not affect function conformance: %s -> %s", index, pair[0], pair[1])
		}
	}
}


func TestFunctionAssignableAppliesOptionalParameterNullability(t *testing.T) {
	number := primitive("number")
	nullableNumber := NullableType(number)
	optionalSource := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return: typePointer(number),
	}
	requiredNullableTarget := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: nullableNumber}},
		Return: typePointer(number),
	}
	if !IsAssignable(optionalSource, requiredNullableTarget) {
		t.Fatal("an optional number parameter must accept the implicit nullable-number domain")
	}

	requiredNullableSource := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: nullableNumber}},
		Return: typePointer(number),
	}
	optionalTarget := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: number, Optional: true}},
		Return: typePointer(number),
	}
	if IsAssignable(requiredNullableSource, optionalTarget) {
		t.Fatal("a required parameter must not satisfy an optional parameter contract")
	}
}

func TestMergeFunctionTypesUsesEffectiveOptionalParameterDomains(t *testing.T) {
	number := primitive("number")
	optional := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return: typePointer(number),
	}
	requiredNullable := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: NullableType(number)}},
		Return: typePointer(number),
	}
	joined := MergeTypes(optional, requiredNullable)
	if joined.Kind != TypeFunction || len(joined.Parameters) != 1 {
		t.Fatalf("joined type = %s, want function", joined)
	}
	if joined.Parameters[0].Optional {
		t.Fatal("the common function contract must require the parameter")
	}
	if got := joined.Parameters[0].Type.String(); got != "number?" {
		t.Fatalf("joined parameter domain = %s, want number?", got)
	}
	if !IsAssignable(optional, joined) || !IsAssignable(requiredNullable, joined) {
		t.Fatalf("joined function %s must accept both source signatures", joined)
	}
}

func TestFunctionAssignableVarianceMatrix(t *testing.T) {
	number := primitive("number")
	any := AnyType()
	text := primitive("text")
	fn := func(parameter Type, optional bool, result Type) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: parameter, Optional: optional}},
			Return: typePointer(result),
		}
	}
	cases := []struct {
		name string
		source, target Type
		want bool
	}{
		{"accepts broader parameter", fn(any, false, number), fn(number, false, any), true},
		{"rejects narrower parameter", fn(number, false, number), fn(any, false, number), false},
		{"returns narrower result", fn(number, false, number), fn(number, false, any), true},
		{"rejects broader result", fn(number, false, any), fn(number, false, number), false},
		{"optional source satisfies required target", fn(number, true, number), fn(number, false, number), true},
		{"required source rejects optional target", fn(number, false, number), fn(number, true, number), false},
		{"parameter names do not affect conformance", fn(number, false, number), Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: number}}, Return: typePointer(number)}, true},
		{"incompatible parameter type", fn(text, false, number), fn(number, false, number), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAssignable(tc.source, tc.target); got != tc.want {
				t.Fatalf("IsAssignable(%s, %s) = %v, want %v", tc.source, tc.target, got, tc.want)
			}
		})
	}
}

func TestTypeFromASTHandlesTypedNilNodes(t *testing.T) {
	var primitiveNode *ast.PrimitiveType
	var nullableNode *ast.NullableType
	var listNode *ast.ListType
	var recordNode *ast.RecordType
	var functionNode *ast.FunctionType
	var tableNode *ast.TableType

	cases := []struct {
		name string
		node ast.TypeExpr
	}{
		{name: "primitive", node: primitiveNode},
		{name: "nullable", node: nullableNode},
		{name: "list", node: listNode},
		{name: "record", node: recordNode},
		{name: "function", node: functionNode},
		{name: "table", node: tableNode},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TypeFromAST(tc.node); got.Kind != TypeUnknown {
				t.Fatalf("TypeFromAST(typed nil %s) = %s, want unknown", tc.name, got.String())
			}
		})
	}
}

func TestIsAssignableRejectsDuplicateRecordFields(t *testing.T) {
	number := primitive("number")
	valid := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "label", Type: primitive("text")},
	}}
	duplicateSource := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "id", Type: number},
	}}
	duplicateTarget := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "id", Type: number},
	}}
	if IsAssignable(duplicateSource, valid) {
		t.Fatal("record with duplicate source fields must not be assignable")
	}
	if IsAssignable(valid, duplicateTarget) {
		t.Fatal("record with duplicate target fields must not be assignable")
	}
	if IsAssignable(duplicateSource, duplicateTarget) {
		t.Fatal("records with duplicate fields on both sides must not be assignable")
	}
}


func TestCloneTypePreservesSharedAndRecursivePointerGraph(t *testing.T) {
	shared := &Type{Kind: TypeList}
	shared.Item = shared
	original := Type{
		Kind: TypeTable,
		Item: shared,
		Row: shared,
		Fields: []TypeField{{Name: "items", Type: Type{Kind: TypeList, Item: shared}}},
	}

	cloned := cloneType(original)
	if cloned.Item == nil || cloned.Row == nil {
		t.Fatal("clone lost shared pointer edges")
	}
	if cloned.Item != cloned.Row {
		t.Fatal("clone did not preserve shared pointer identity")
	}
	if cloned.Item == shared {
		t.Fatal("clone retained a pointer into the original graph")
	}
	if cloned.Item.Item != cloned.Item {
		t.Fatal("clone did not preserve the recursive self-edge")
	}
	if cloned.Fields[0].Type.Item != cloned.Item {
		t.Fatal("clone did not reuse the memoized node from a value field")
	}

	cloned.Item.Name = "mutated"
	if shared.Name != "" {
		t.Fatal("mutating clone changed the original graph")
	}
}

func TestCloneTypeCopiesIndependentAcyclicSubgraphs(t *testing.T) {
	original := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "left", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
			{Name: "right", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		},
		Return: typePointer(primitive("logical")),
	}
	cloned := cloneType(original)
	if cloned.String() != original.String() {
		t.Fatalf("clone = %s, want %s", cloned, original)
	}
	if cloned.Parameters[0].Type.Item == original.Parameters[0].Type.Item {
		t.Fatal("clone retained original first parameter item pointer")
	}
	if cloned.Parameters[0].Type.Item == cloned.Parameters[1].Type.Item {
		t.Fatal("independent original subgraphs were unexpectedly merged")
	}
}


func TestCloneTypeAndPublicCloneTypeShareGraphSemantics(t *testing.T) {
	shared := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}}
	source := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "left", Type: Type{Kind: TypeList, Item: &shared}},
			{Name: "right", Type: Type{Kind: TypeTable, Row: &shared}},
		},
		Return: &shared,
	}

	internal := cloneType(source)
	public := CloneType(source)
	for label, cloned := range map[string]Type{"internal": internal, "public": public} {
		left := cloned.Parameters[0].Type.Item
		right := cloned.Parameters[1].Type.Row
		if left == nil || left != right || left != cloned.Return {
			t.Fatalf("%s clone did not preserve shared node identity", label)
		}
		if left == &shared {
			t.Fatalf("%s clone retained source pointer", label)
		}
		left.Fields[0].Name = label
		if shared.Fields[0].Name != "value" {
			t.Fatalf("%s clone shares mutable field storage with source", label)
		}
	}
}

func TestIsAssignableFunctionVarianceBoundaries(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	any := AnyType()
	fn := func(parameter, result Type) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: parameter}},
			Return: typePointer(result),
		}
	}
	cases := []struct {
		name string
		source, target Type
		want bool
	}{
		// The source callable must accept at least every argument accepted
		// by the target callable (parameter contravariance).
		{"wide source parameter", fn(any, number), fn(number, any), true},
		{"narrow source parameter", fn(number, number), fn(any, number), false},
		{"same parameter", fn(number, number), fn(number, any), true},
		// The source callable must not promise a wider result than the target
		// contract allows (return covariance).
		{"narrow source result", fn(number, number), fn(number, any), true},
		{"wide source result", fn(number, any), fn(number, number), false},
		{"incompatible parameter", fn(text, number), fn(number, number), false},
		{"incompatible result", fn(number, text), fn(number, number), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAssignable(tc.source, tc.target); got != tc.want {
				t.Fatalf("IsAssignable(%s, %s) = %v, want %v", tc.source, tc.target, got, tc.want)
			}
		})
	}
}

func TestIsAssignableFunctionVarianceWithNullableDomains(t *testing.T) {
	number := primitive("number")
	nullableNumber := NullableType(number)
	makeFunction := func(parameter Type, optional bool, result Type) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: parameter, Optional: optional}},
			Return: typePointer(result),
		}
	}
	// A target caller may pass null, so the source function must accept null.
	acceptsNullable := makeFunction(nullableNumber, false, number)
	acceptsOnlyNumber := makeFunction(number, false, number)
	cases := []struct {
		name string
		source, target Type
		want bool
	}{
		{"source accepts nullable target domain", acceptsNullable, acceptsOnlyNumber, true},
		{"source rejects nullable target domain", acceptsOnlyNumber, acceptsNullable, false},
		{"optional source accepts required target", makeFunction(number, true, number), acceptsOnlyNumber, true},
		{"required source rejects optional target", acceptsOnlyNumber, makeFunction(number, true, number), false},
		{"optional parameter nullable effective domain", makeFunction(number, true, number), makeFunction(nullableNumber, false, number), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAssignable(tc.source, tc.target); got != tc.want {
				t.Fatalf("IsAssignable(%s, %s) = %v, want %v", tc.source, tc.target, got, tc.want)
			}
		})
	}
}

func TestGreatestLowerBoundComparableFunctionTypes(t *testing.T) {
	number := primitive("number")
	any := AnyType()
	wide := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "x", Type: any}},
		Return: typePointer(number),
	}
	narrow := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "x", Type: number}},
		Return: typePointer(any),
	}
	got := GreatestLowerBound(wide, narrow)
	if !IsAssignable(got, wide) || !IsAssignable(got, narrow) {
		t.Fatalf("function GLB %s is not assignable to both operands", got)
	}
	if !TypesEqual(got, wide) {
		t.Fatalf("function GLB = %s, want the narrower comparable operand %s", got, wide)
	}
}


func TestTypeFromASTPreservesExplicitGenericTypeVariable(t *testing.T) {
	got := TypeFromAST(&ast.TypeVariable{Name: "T"})
	if got.Kind != TypeVariable || got.Name != "T" {
		t.Fatalf("type = %#v, want type variable T", got)
	}
	if got.String() != "T" {
		t.Fatalf("type string = %q, want T", got.String())
	}
}
