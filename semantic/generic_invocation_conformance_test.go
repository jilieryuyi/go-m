package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func genericTransformSignature() Type {
	t := Type{Kind: TypeVariable, Name: "T"}
	u := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(t)}
	listU := Type{Kind: TypeList, Item: typePointer(u)}
	mapper := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: t}},
		Return: typePointer(u),
	}
	return Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "values", Type: listT},
			{Name: "mapper", Type: mapper},
		},
		Return: typePointer(listU),
	}
}

func TestInferTypesGenericInvocationBindsNamedArgumentsOutOfOrder(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform(mapper = (item) => "mapped", values = {1, 2})`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-named-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
		t.Fatalf("named generic invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("named generic invocation diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInvocationWithBoundCallbackValue(t *testing.T) {
	program, diagnostics := parser.Parse(`let mapper = (item as number) => "mapped" in Transform({1, 2}, mapper)`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-bound-callback-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
		t.Fatalf("bound callback invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("bound callback invocation diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInstantiationDoesNotMutateRegisteredSignature(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item) => "mapped")`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-isolation-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	for run := 0; run < 2; run++ {
		inferred := InferTypes(program, ResolveWithRegistry(program, registry))
		if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
			t.Fatalf("run %d result = %s; diagnostics=%#v", run, got.String(), inferred.Diagnostics)
		}
		if len(inferred.Diagnostics) != 0 {
			t.Fatalf("run %d diagnostics = %#v", run, inferred.Diagnostics)
		}
	}
	if signature.String() != "function(values: list<T>, mapper: function(item: T) as U) as list<U>" {
		t.Fatalf("inference mutated caller-owned signature: %s", signature.String())
	}
}
