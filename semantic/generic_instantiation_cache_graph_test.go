package semantic

import "testing"

func TestGenericInstantiationCacheKeyHandlesRecursiveTypeGraphs(t *testing.T) {
	first := Type{Kind: TypeList}
	first.Item = &first
	second := Type{Kind: TypeList}
	second.Item = &second

	firstKey := genericInstantiationKey(first, nil)
	secondKey := genericInstantiationKey(second, nil)
	if firstKey == "" {
		t.Fatal("recursive type graph produced an empty cache key")
	}
	if firstKey != secondKey {
		t.Fatalf("equivalent recursive type graphs have different keys: %s != %s", firstKey, secondKey)
	}
}

func TestGenericInstantiationCacheKeyDistinguishesCycleShape(t *testing.T) {
	listCycle := Type{Kind: TypeList}
	listCycle.Item = &listCycle
	nullableCycle := Type{Kind: TypeNullable}
	nullableCycle.Item = &nullableCycle

	if genericInstantiationKey(listCycle, nil) == genericInstantiationKey(nullableCycle, nil) {
		t.Fatal("different recursive type graph shapes shared a cache key")
	}
}

func TestGenericInstantiationCacheKeyAllowsSharedAcyclicSubtrees(t *testing.T) {
	shared := primitive("number")
	sharedPtr := &shared
	withSharing := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: Type{Kind: TypeList, Item: sharedPtr}},
		{Name: "right", Type: Type{Kind: TypeList, Item: sharedPtr}},
	}}
	withoutSharing := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "right", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
	}}

	if genericInstantiationKey(withSharing, nil) != genericInstantiationKey(withoutSharing, nil) {
		t.Fatal("shared acyclic subtrees changed structural cache identity")
	}
}


func TestGenericInstantiationCacheClonesRecursiveStoredValuesSafely(t *testing.T) {
	cache := NewGenericInstantiationCache(2)
	signature := primitive("cache-key")
	source := Type{Kind: TypeList, Name: "cycle"}
	source.Item = &source

	cache.Store(signature, nil, source)
	first, ok := cache.Get(signature, nil)
	if !ok {
		t.Fatal("expected stored recursive value")
	}
	if first.Item == nil || first.Item.Item != first.Item {
		t.Fatal("stored cycle was not preserved in detached cache value")
	}

	first.Item.Name = "mutated"
	second, ok := cache.Get(signature, nil)
	if !ok {
		t.Fatal("expected second cache hit")
	}
	if second.Item == nil || second.Item.Item != second.Item {
		t.Fatal("second cache value lost its cycle")
	}
	if second.Item.Name != "cycle" {
		t.Fatalf("caller mutation escaped into cache: got %q", second.Item.Name)
	}
}
