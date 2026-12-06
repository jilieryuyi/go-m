package semantic

import "testing"

func TestGenericInstantiationCachePreservesNestedFunctionParameterNames(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	makeSignature := func(parameterName string) Type {
		callback := Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: variable}},
			Return: typePointer(variable),
		}
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: callback}},
			Return: typePointer(callback),
		}
	}
	substitution := map[string]Type{"T": primitive("number")}
	cache := NewGenericInstantiationCache(8)

	left := InstantiateGenericTypeCached(makeSignature("leftName"), substitution, cache)
	right := InstantiateGenericTypeCached(makeSignature("rightName"), substitution, cache)
	if got := left.Parameters[0].Type.Parameters[0].Name; got != "leftName" {
		t.Fatalf("left nested parameter name = %q, want leftName", got)
	}
	if got := right.Parameters[0].Type.Parameters[0].Name; got != "rightName" {
		t.Fatalf("right nested parameter name = %q, want rightName; cached result leaked across signatures", got)
	}
	if stats := cache.Stats(); stats.Misses != 2 || stats.Hits != 0 || stats.Entries != 2 {
		t.Fatalf("different named-argument contracts shared a cache entry: %+v", stats)
	}
}

func TestGenericInstantiationCacheStillCanonicalizesRecordFieldOrder(t *testing.T) {
	makeSignature := func(fields []TypeField) Type {
		record := Type{Kind: TypeRecord, Fields: fields}
		return Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "record", Type: record}},
			Return: typePointer(primitive("logical")),
		}
	}
	first := makeSignature([]TypeField{
		{Name: "z", Type: primitive("text")},
		{Name: "a", Type: primitive("number")},
	})
		second := makeSignature([]TypeField{
		{Name: "a", Type: primitive("number")},
		{Name: "z", Type: primitive("text")},
	})
	cache := NewGenericInstantiationCache(4)
	cache.Store(first, nil, primitive("logical"))
	if _, ok := cache.Get(second, nil); !ok {
		t.Fatal("record field declaration order should not change instantiation cache identity")
	}
	if stats := cache.Stats(); stats.Entries != 1 || stats.Hits != 1 {
		t.Fatalf("canonical record signatures did not reuse cache entry: %+v", stats)
	}
}
