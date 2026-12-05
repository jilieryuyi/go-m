package semantic

import "testing"

func TestGenericInstantiationCacheUsesCanonicalSemanticTypeIdentity(t *testing.T) {
    cache := NewGenericInstantiationCache()
    number := primitive("number")
    recordA := Type{Kind: TypeRecord, Fields: []TypeField{
        {Name: "z", Type: primitive("text")},
        {Name: "a", Type: number},
    }}
    recordB := Type{Kind: TypeRecord, Fields: []TypeField{
        {Name: "a", Type: number},
        {Name: "z", Type: primitive("text")},
    }}
    signatureA := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
        {Name: "firstName", Type: recordA},
    }, Return: typePointer(number)}
    signatureB := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
        {Name: "differentName", Type: recordB},
    }, Return: typePointer(number)}

    if string(encodeTypeFingerprint(signatureA)) != string(encodeTypeFingerprint(signatureB)) {
        t.Fatal("fixture signatures should have identical semantic fingerprints")
    }
    cache.Store(signatureA, nil, primitive("logical"))
    if got, ok := cache.Get(signatureB, nil); !ok || got.Kind != TypePrimitive || got.Name != "logical" {
        t.Fatalf("canonical equivalent signature missed cache: got %#v, hit=%v", got, ok)
    }
    if stats := cache.Stats(); stats.Entries != 1 || stats.Hits != 1 {
        t.Fatalf("equivalent signatures created separate cache entries: %+v", stats)
    }
}
