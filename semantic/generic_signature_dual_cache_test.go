package semantic

import "testing"

func TestGenericSignatureInstantiateWithIndependentCaches(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable}},
			Return: typePointer(variable),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("number")),
	}
	inferenceCache := NewGenericInferenceCache(8)
	instantiationCache := NewGenericInstantiationCache(8)

	first, firstSubstitution, err := signature.InstantiateWithCaches(actual, inferenceCache, instantiationCache)
	if err != nil {
		t.Fatalf("first InstantiateWithCaches() error = %v", err)
	}
	if firstSubstitution["T"].String() != primitive("number").String() {
		t.Fatalf("first substitution T = %s, want number", firstSubstitution["T"])
	}
	if first.Return == nil || first.Return.String() != primitive("number").String() {
		t.Fatalf("first instantiated return = %v, want number", first.Return)
	}
	if stats := inferenceCache.Stats(); stats.Misses != 1 || stats.Hits != 0 || stats.Entries != 1 {
		t.Fatalf("first inference cache stats = %+v", stats)
	}
	if stats := instantiationCache.Stats(); stats.Misses != 1 || stats.Hits != 0 || stats.Entries != 1 {
		t.Fatalf("first instantiation cache stats = %+v", stats)
	}

	// Mutating a returned type must not poison either cache.
	first.Parameters[0].Type.Name = "text"
	first.Return.Name = "text"
	mutated := firstSubstitution["T"]
	mutated.Name = "logical"
	firstSubstitution["T"] = mutated

	second, secondSubstitution, err := signature.InstantiateWithCaches(actual, inferenceCache, instantiationCache)
	if err != nil {
		t.Fatalf("second InstantiateWithCaches() error = %v", err)
	}
	if second.Parameters[0].Type.String() != primitive("number").String() ||
		second.Return == nil || second.Return.String() != primitive("number").String() {
		t.Fatalf("cached instantiated type was mutated through prior result: %s", second.String())
	}
	if secondSubstitution["T"].String() != primitive("number").String() {
		t.Fatalf("cached substitution T = %s, want number", secondSubstitution["T"])
	}
	if stats := inferenceCache.Stats(); stats.Misses != 1 || stats.Hits != 1 || stats.Entries != 1 {
		t.Fatalf("second inference cache stats = %+v", stats)
	}
	if stats := instantiationCache.Stats(); stats.Misses != 1 || stats.Hits != 1 || stats.Entries != 1 {
		t.Fatalf("second instantiation cache stats = %+v", stats)
	}
}

func TestGenericSignatureInstantiateWithOnlyInstantiationCache(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable}},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("text")}},
		Return: typePointer(primitive("text")),
	}
	cache := NewGenericInstantiationCache(4)
	got, substitution, err := signature.InstantiateWithCaches(actual, nil, cache)
	if err != nil {
		t.Fatalf("InstantiateWithCaches() with nil inference cache: %v", err)
	}
	if got.Return == nil || got.Return.String() != primitive("text").String() ||
		substitution["T"].String() != primitive("text").String() {
		t.Fatalf("instantiated=%s substitution=%v", got.String(), substitution)
	}
	if stats := cache.Stats(); stats.Misses != 1 || stats.Entries != 1 {
		t.Fatalf("instantiation cache stats = %+v", stats)
	}
}


func TestGenericSignatureInstantiateWithCachesPropagatesNestedDependentBounds(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	listU := Type{Kind: TypeList, Item: typePointer(uVariable)}
	bound := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: listU},
	}}
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", UpperBound: &bound},
			{Name: "U"},
		},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "record", Type: tVariable},
				{Name: "element", Type: uVariable},
			},
			Return: typePointer(tVariable),
		},
	}
	numberList := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: numberList},
	}}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "record", Type: actualRecord},
			{Name: "element", Type: primitive("number")},
		},
		Return: typePointer(actualRecord),
	}
	inferenceCache := NewGenericInferenceCache(8)
	instantiationCache := NewGenericInstantiationCache(8)
	got, substitution, err := signature.InstantiateWithCaches(actual, inferenceCache, instantiationCache)
	if err != nil {
		t.Fatalf("InstantiateWithCaches() with nested dependent bound: %v", err)
	}
	if substitution["U"].String() != primitive("number").String() {
		t.Fatalf("substitution U = %s, want number", substitution["U"])
	}
	if got.Return == nil || got.Return.String() != actualRecord.String() {
		t.Fatalf("instantiated return = %v, want %s", got.Return, actualRecord.String())
	}
	if inferenceCache.Stats().Entries == 0 {
		t.Fatal("nested dependent-bound inference did not populate inference cache")
	}
	if instantiationCache.Stats().Entries != 1 {
		t.Fatalf("instantiation cache entries = %d, want 1", instantiationCache.Stats().Entries)
	}
}
