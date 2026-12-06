package semantic

import "testing"

func TestInferFunctionTypeArgumentsUsesSignatureEvidenceAndCache(t *testing.T) {
	pattern := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "source", Type: genericList(genericVariable("T"))},
			{Name: "callback", Type: Type{
				Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "item", Type: genericVariable("T")}},
				Return: typePointer(genericVariable("U")),
			}},
		},
		Return: typePointer(genericList(genericVariable("U"))),
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "source", Type: genericList(primitive("number"))},
			{Name: "callback", Type: Type{
				Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}},
				Return: typePointer(primitive("text")),
			}},
		},
		Return: typePointer(genericList(primitive("text"))),
	}
	cache := NewGenericInferenceCache(8)
	got, err := InferFunctionTypeArguments(pattern, actual, cache)
	if err != nil { t.Fatal(err) }
	if got["T"].String() != "number" || got["U"].String() != "text" {
		t.Fatalf("unexpected substitutions: %#v", got)
	}
	got["T"] = primitive("logical")
	cached, err := InferFunctionTypeArguments(pattern, actual, cache)
	if err != nil { t.Fatal(err) }
	if cached["T"].String() != "number" {
		t.Fatalf("caller mutation escaped into cache: %#v", cached)
	}
	stats := cache.Stats()
	if stats.SolveCalls != 1 || stats.Hits != 1 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestCollectFunctionSignatureGenericConstraintsRejectsIncompatibleShapeAtomically(t *testing.T) {
	constraints := NewGenericConstraintSet()
	number := primitive("number")
	if err := constraints.AddLowerBoundAt("Existing", number, "existing"); err != nil { t.Fatal(err) }
	before := constraints.Fingerprint()
	pattern := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "value", Type: genericList(genericVariable("T"))},
			{Name: "record", Type: genericRecord(TypeField{Name: "Required", Type: primitive("number")})},
		},
		Return: typePointer(primitive("logical")),
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "value", Type: genericList(primitive("text"))},
			{Name: "record", Type: genericRecord()},
		},
		Return: typePointer(primitive("logical")),
	}
	if err := CollectFunctionSignatureGenericConstraints(pattern, actual, constraints); err == nil {
		t.Fatal("incompatible nested record shape should be rejected")
	}
	if got := constraints.Fingerprint(); got != before {
		t.Fatalf("failed collection changed caller constraints: before %s, after %s", before, got)
	}
}

func TestInferFunctionTypeArgumentsRejectsNonFunctionTypes(t *testing.T) {
	if _, err := InferFunctionTypeArguments(primitive("number"), primitive("number"), nil); err == nil {
		t.Fatal("non-function signature should be rejected")
	}
}
