package runtime

import "testing"

func TestJoinOrderDiscardedSignatureCacheFIFOUpdatesAndWraparound(t *testing.T) {
	less := func(left, right joinOrderDPRankedState) bool {
		return left.state.work < right.state.work
	}
	cache := joinOrderDiscardedSignatureCache{limit: 3}
	remember := func(signature string, work uint64) {
		cache.remember(joinOrderDPRankedState{
			signature: signature,
			state: joinOrderDPState{work: work},
		}, less)
	}
	assertWork := func(signature string, want uint64, wantExists bool) {
		t.Helper()
		item, exists := cache.get(signature)
		if exists != wantExists {
			t.Fatalf("signature %q exists=%v, want %v", signature, exists, wantExists)
		}
		if exists && item.state.work != want {
			t.Fatalf("signature %q work=%d, want %d", signature, item.state.work, want)
		}
	}

	remember("A", 10)
	remember("B", 20)
	remember("C", 30)
	remember("B", 5) // Improve in place; FIFO age must not change.
	if got := cache.order; len(got) != 3 || got[0] != "A" || got[1] != "B" || got[2] != "C" {
		t.Fatalf("duplicate update changed FIFO order: %v", got)
	}
	remember("D", 40) // Evicts A.
	assertWork("A", 0, false)
	assertWork("B", 5, true)
	assertWork("C", 30, true)
	assertWork("D", 40, true)

	remember("E", 50) // Evicts B despite its improved representative.
	assertWork("B", 0, false)
	assertWork("C", 30, true)
	remember("F", 60) // Evicts C; wraps the ring cursor to zero.
	assertWork("C", 0, false)
	if cache.next != 0 {
		t.Fatalf("ring cursor=%d after wrap, want 0", cache.next)
	}

	remember("G", 70) // Second cycle: evicts D.
	assertWork("D", 0, false)
	assertWork("E", 50, true)
	assertWork("F", 60, true)
	assertWork("G", 70, true)
	if len(cache.entries) != cache.limit || len(cache.order) != cache.limit {
		t.Fatalf("cache bounds exceeded: entries=%d order=%d limit=%d", len(cache.entries), len(cache.order), cache.limit)
	}
	if cache.next < 0 || cache.next >= cache.limit {
		t.Fatalf("ring cursor out of range: %d", cache.next)
	}
}

func TestJoinOrderDiscardedSignatureCacheLazilyAllocatesAndHonorsZeroLimit(t *testing.T) {
	less := func(left, right joinOrderDPRankedState) bool {
		return left.state.work < right.state.work
	}
	var zero joinOrderDiscardedSignatureCache
	zero.remember(joinOrderDPRankedState{signature: "ignored"}, less)
	if zero.entries != nil || zero.order != nil {
		t.Fatal("zero-limit cache allocated storage")
	}
	zeroItem, exists := zero.get("ignored")
	if exists || zeroItem.signature != "" {
		t.Fatal("zero-limit cache unexpectedly retained an entry")
	}

	cache := joinOrderDiscardedSignatureCache{limit: 8}
	cache.remember(joinOrderDPRankedState{signature: "one"}, less)
	if len(cache.entries) != 1 || len(cache.order) != 1 || cap(cache.order) > 8 {
		t.Fatalf("unexpected lazy allocation: entries=%d order=%d cap=%d", len(cache.entries), len(cache.order), cap(cache.order))
	}
}
