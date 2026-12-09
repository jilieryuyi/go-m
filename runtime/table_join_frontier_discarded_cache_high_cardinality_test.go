package runtime

import "testing"

// Exercise the production maximum cache capacity with sustained unique
// signatures. The cache must remain bounded through multiple ring rotations,
// retain exactly the newest window, and preserve FIFO age when a retained
// representative is improved.
func TestJoinOrderDiscardedSignatureCacheHighCardinalityBound(t *testing.T) {
	const (
		frontierCapacity = 2048
		insertCount      = 20_000
	)
	limit := joinOrderDiscardedSignatureCacheLimit(frontierCapacity)
	if limit != 4096 {
		t.Fatalf("production cache limit=%d, want 4096", limit)
	}

	less := func(left, right joinOrderDPRankedState) bool {
		return left.state.work < right.state.work
	}
	cache := joinOrderDiscardedSignatureCache{limit: limit}
	remember := func(index int, work uint64) {
		cache.remember(joinOrderDPRankedState{
			signature: "signature-" + strconvItoa(index),
			state:     joinOrderDPState{work: work},
		}, less)
	}

	for index := 0; index < insertCount; index++ {
		remember(index, uint64(index+1))
		if len(cache.entries) > limit || len(cache.order) > limit {
			t.Fatalf("cache exceeded bound at insert %d: entries=%d order=%d limit=%d",
				index, len(cache.entries), len(cache.order), limit)
		}
	}

	oldestRetained := insertCount - limit
	if len(cache.entries) != limit || len(cache.order) != limit {
		t.Fatalf("final cache size entries=%d order=%d, want %d",
			len(cache.entries), len(cache.order), limit)
	}
	for index := 0; index < insertCount; index++ {
		_, exists := cache.get("signature-" + strconvItoa(index))
		want := index >= oldestRetained
		if exists != want {
			t.Fatalf("signature %d retained=%t, want %t (retained window %d..%d)",
				index, exists, want, oldestRetained, insertCount-1)
		}
	}

	// Improving a retained representative must not refresh its FIFO age.
	improvedIndex := oldestRetained + limit/2
	remember(improvedIndex, 1)
	if got := cache.order[cache.next]; got != "signature-"+strconvItoa(oldestRetained) {
		t.Fatalf("next eviction=%q, want oldest retained signature %d",
			got, oldestRetained)
	}
	item, exists := cache.get("signature-" + strconvItoa(improvedIndex))
	if !exists || item.state.work != 1 {
		t.Fatalf("improved representative=%+v exists=%t, want work=1", item, exists)
	}

	// One more unique signature evicts the original oldest entry, not the
	// improved middle entry.
	remember(insertCount, uint64(insertCount+1))
	if _, exists := cache.get("signature-" + strconvItoa(oldestRetained)); exists {
		t.Fatal("oldest retained signature survived the next FIFO eviction")
	}
	if item, exists := cache.get("signature-" + strconvItoa(improvedIndex)); !exists || item.state.work != 1 {
		t.Fatalf("improved signature was evicted or regressed: %+v exists=%t", item, exists)
	}
	if len(cache.entries) != limit || len(cache.order) != limit {
		t.Fatalf("post-eviction cache size entries=%d order=%d, want %d",
			len(cache.entries), len(cache.order), limit)
	}
}

// strconvItoa keeps this stress fixture independent of fmt formatting paths.
func strconvItoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[index:])
}
