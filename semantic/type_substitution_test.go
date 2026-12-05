package semantic

import "testing"

func genericTestVariable(name string) Type { return Type{Kind: TypeVariable, Name: name} }

func TestSubstituteTypeAcrossNestedTypeShapes(t *testing.T) {
	source := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(genericTestVariable("T"))}},
			{Name: "row", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
				{Name: "value", Type: Type{Kind: TypeNullable, Item: typePointer(genericTestVariable("U"))}},
				{Name: "extra", Type: genericTestVariable("T"), Optional: true},
			}})}},
		},
		Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "result", Type: genericTestVariable("T")},
		}}),
	}
	substitution := map[string]Type{
		"T": primitive("number"),
		"U": primitive("text"),
	}
	got := SubstituteType(source, substitution)
	if got.String() != "function(items: list<number>, row: table<record{value: text?, optional extra: number, ...}>) as record{result: number}" {
		t.Fatalf("unexpected instantiated signature: %s", got.String())
	}
	if source.Parameters[0].Type.Item == nil { t.Fatal("source unexpectedly mutated") }
	if source.Parameters[0].Type.String() != "list<T>" { t.Fatalf("source type changed: %s", source.Parameters[0].Type.String()) }
}

func TestSubstituteTypePreservesShapeAndUnknownVariables(t *testing.T) {
	source := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "known", Type: genericTestVariable("T"), Optional: true},
		{Name: "unknown", Type: genericTestVariable("Missing")},
	}}
	got := SubstituteType(source, map[string]Type{"T": primitive("logical")})
	if !got.Open || len(got.Fields) != 2 || !got.Fields[0].Optional {
		t.Fatalf("record metadata was not preserved: %+v", got)
	}
	if got.Fields[0].Type.String() != "logical" { t.Fatalf("known field = %s", got.Fields[0].Type) }
	if got.Fields[1].Type.Kind != TypeVariable || got.Fields[1].Type.Name != "Missing" {
		t.Fatalf("unmapped variable changed: %+v", got.Fields[1].Type)
	}
}

func TestSubstituteTypeUsesSimultaneousReplacementAndCopies(t *testing.T) {
	source := Type{Kind: TypeList, Item: typePointer(genericTestVariable("T"))}
	replacement := Type{Kind: TypeList, Item: typePointer(genericTestVariable("U"))}
	got := SubstituteType(source, map[string]Type{"T": replacement, "U": primitive("number")})
	if got.String() != "list<U>" { t.Fatalf("replacement was recursively rewritten: %s", got.String()) }
	*replacement.Item = primitive("text")
	if got.String() != "list<U>" { t.Fatalf("result shares replacement storage: %s", got.String()) }
}

func TestInstantiateGenericTypeIsDetached(t *testing.T) {
	signature := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: genericTestVariable("T")},
	}, Return: typePointer(genericTestVariable("T"))}
	got := InstantiateGenericType(signature, map[string]Type{"T": Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: primitive("number")},
	}}})
	if got.Parameters[0].Type.String() != "record{id: number}" || got.Return.String() != "record{id: number}" {
		t.Fatalf("unexpected instantiated function: %s", got.String())
	}
	got.Parameters[0].Type.Fields[0].Name = "changed"
	if signature.Parameters[0].Type.Kind != TypeVariable { t.Fatal("signature was mutated") }
	if got.Return.Fields[0].Name != "id" { t.Fatal("instantiated parameter and return share mutable fields") }
}
