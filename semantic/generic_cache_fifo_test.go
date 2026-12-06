package semantic

import "testing"

func TestGenericCacheFIFODeleteIsIndexedAndCompactsTombstones(t *testing.T) {
	order := make([]string, 0, 256)
	positions := make(map[string]int)
	head, tombstones := 0, 0
	for index := 0; index < 200; index++ {
		key := fmtGenericCacheTestKey(index)
		positions[key] = len(order)
		order = append(order, key)
	}
	for index := 0; index < 200; index++ {
		deleteGenericCacheFIFO(&order, &head, &tombstones, positions, fmtGenericCacheTestKey(index))
	}
	if len(positions) != 0 {
		t.Fatalf("positions retained %d deleted keys", len(positions))
	}
	if len(order) >= 64 || head != 0 || tombstones != 0 {
		t.Fatalf("queue was not compacted: len=%d head=%d tombstones=%d", len(order), head, tombstones)
	}
}

func TestGenericCacheFIFOPopSkipsDeletedEntriesAndPreservesOrder(t *testing.T) {
	order := []string{"a", "b", "c", "d"}
	positions := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}
	head, tombstones := 0, 0
	deleteGenericCacheFIFO(&order, &head, &tombstones, positions, "b")
	first, ok := popGenericCacheFIFO(&order, &head, &tombstones, positions)
	if !ok || first != "a" {
		t.Fatalf("first pop = %q, %v; want a", first, ok)
	}
	second, ok := popGenericCacheFIFO(&order, &head, &tombstones, positions)
	if !ok || second != "c" {
		t.Fatalf("second pop = %q, %v; want c", second, ok)
	}
	third, ok := popGenericCacheFIFO(&order, &head, &tombstones, positions)
	if !ok || third != "d" {
		t.Fatalf("third pop = %q, %v; want d", third, ok)
	}
	if len(positions) != 0 {
		t.Fatalf("positions retained %d popped keys", len(positions))
	}
}

func TestGenericInstantiationCacheRepeatedDeleteDoesNotGrowQueue(t *testing.T) {
	cache := NewGenericInstantiationCache(512)
	empty := map[string]Type{}
	for index := 0; index < 300; index++ {
		signature := Type{Kind: TypeVariable, Name: fmtGenericCacheTestKey(index)}
		cache.Store(signature, empty, primitive("number"))
		cache.Delete(signature, empty)
	}
	if len(cache.entries) != 0 || len(cache.orderIndex) != 0 {
		t.Fatalf("cache retained entries: entries=%d index=%d", len(cache.entries), len(cache.orderIndex))
	}
	if len(cache.order) >= 64 {
		t.Fatalf("FIFO queue retained too many tombstones: %d", len(cache.order))
	}
}

func TestGenericInferenceCacheRepeatedDeleteDoesNotGrowQueue(t *testing.T) {
	cache := NewGenericInferenceCache(512)
	for index := 0; index < 300; index++ {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBound("T", Type{Kind: TypePrimitive, Name: fmtGenericCacheTestKey(index)}); err != nil {
			t.Fatal(err)
		}
		cache.Store(constraints, nil)
		cache.Delete(constraints)
	}
	if len(cache.entries) != 0 || len(cache.orderIndex) != 0 {
		t.Fatalf("cache retained entries: entries=%d index=%d", len(cache.entries), len(cache.orderIndex))
	}
	if len(cache.order) >= 64 {
		t.Fatalf("FIFO queue retained too many tombstones: %d", len(cache.order))
	}
}

func fmtGenericCacheTestKey(index int) string {
	const digits = "0123456789"
	if index == 0 {
		return "k0"
	}
	value := index
	buffer := make([]byte, 0, 12)
	for value > 0 {
		buffer = append(buffer, digits[value%10])
		value /= 10
	}
	for left, right := 0, len(buffer)-1; left < right; left, right = left+1, right-1 {
		buffer[left], buffer[right] = buffer[right], buffer[left]
	}
	return "k" + string(buffer)
}


func TestGenericCachesSupportZeroValueFIFOIndexes(t *testing.T) {
	instantiation := &GenericInstantiationCache{}
	signature := Type{Kind: TypeVariable, Name: "T"}
	instantiation.Store(signature, nil, primitive("number"))
	if _, ok := instantiation.Get(signature, nil); !ok {
		t.Fatal("zero-value instantiation cache did not return stored entry")
	}
	instantiation.Delete(signature, nil)
	if len(instantiation.entries) != 0 {
		t.Fatalf("zero-value instantiation cache retained %d entries", len(instantiation.entries))
	}

	inference := &GenericInferenceCache{}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil {
		t.Fatal(err)
	}
	inference.Store(constraints, map[string]Type{"T": primitive("number")})
	if _, ok := inference.Get(constraints); !ok {
		t.Fatal("zero-value inference cache did not return stored entry")
	}
	inference.Delete(constraints)
	if len(inference.entries) != 0 {
		t.Fatalf("zero-value inference cache retained %d entries", len(inference.entries))
	}
}
