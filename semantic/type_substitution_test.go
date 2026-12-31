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
	if got.String() != "list<list<U>>" { t.Fatalf("simultaneous replacement changed: %s", got.String()) }
	*replacement.Item = primitive("text")
	if got.String() != "list<list<U>>" { t.Fatalf("result shares replacement storage: %s", got.String()) }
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


func TestSubstituteTypeHandlesDeeplyNestedTypes(t *testing.T) {
	const depth = 20000
	source := genericTestVariable("T")
	for index := 0; index < depth; index++ {
		child := source
		source = Type{Kind: TypeList, Item: &child}
	}

	got := SubstituteType(source, map[string]Type{"T": primitive("number")})
	for index := 0; index < depth; index++ {
		if got.Kind != TypeList || got.Item == nil {
			t.Fatalf("substitution stopped at depth %d", index)
		}
		got = *got.Item
	}
	if got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution leaf = %#v, want primitive number", got)
	}
}

func TestSubstituteTypePreservesSharedPointerSubgraphs(t *testing.T) {
	shared := Type{Kind: TypeList, Item: typePointer(genericTestVariable("T"))}
	source := Type{
		Kind: TypeFunction,
		Item: &shared,
		Row: &shared,
		Return: &shared,
	}
	got := SubstituteType(source, map[string]Type{"T": primitive("number")})
	if got.Item == nil || got.Item != got.Row || got.Item != got.Return {
		t.Fatal("substitution did not preserve shared pointer-node identity")
	}
	if got.Item.String() != "list<number>" {
		t.Fatalf("shared substituted node = %s", got.Item.String())
	}
}
