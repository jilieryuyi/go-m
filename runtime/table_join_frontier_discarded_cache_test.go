package runtime

import (
	"slices"
	"strings"
	"testing"
)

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


func TestJoinOrderDiscardedSignatureCacheBoundsRetainedBytes(t *testing.T) {
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPStateRank(left.state, right.state, nil) < 0
	}
	cache := joinOrderDiscardedSignatureCache{
		limit: 8,
		maxBytes: 10,
	}
	oversized := strings.Repeat("x", 11)
	cache.remember(joinOrderDPRankedState{signature: oversized}, less)
	if cache.entries != nil || cache.order != nil || cache.retainedBytes != 0 {
		t.Fatalf("oversized signature allocated cache: entries=%d order=%d bytes=%d",
			len(cache.entries), len(cache.order), cache.retainedBytes)
	}

	cache.remember(joinOrderDPRankedState{signature: "123456"}, less)
	cache.remember(joinOrderDPRankedState{signature: "abcd"}, less)
	if cache.retainedBytes != 10 || len(cache.entries) != 2 {
		t.Fatalf("retained bytes=%d entries=%d, want 10 bytes and 2 entries",
			cache.retainedBytes, len(cache.entries))
	}

	// Replacing a representative must not double-count its key bytes.
	cache.remember(joinOrderDPRankedState{
		signature: "123456",
		state: joinOrderDPState{work: 1},
	}, less)
	if cache.retainedBytes != 10 {
		t.Fatalf("duplicate update changed retained bytes to %d, want 10", cache.retainedBytes)
	}

	// A new key cannot fit until FIFO eviction releases enough bytes.
	cache.remember(joinOrderDPRankedState{signature: "wxyz"}, less)
	if cache.retainedBytes != 8 || len(cache.entries) != 2 {
		t.Fatalf("post-eviction bytes=%d entries=%d, want 8 bytes and 2 entries",
			cache.retainedBytes, len(cache.entries))
	}
	if _, exists := cache.get("123456"); exists {
		t.Fatal("oldest key was not evicted")
	}
	if _, exists := cache.get("wxyz"); !exists {
		t.Fatal("new key was not retained after byte-budget eviction")
	}
}

func TestJoinOrderDiscardedSignatureCacheStoresOnlyRankingFields(t *testing.T) {
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPStateRank(left.state, right.state, nil) < 0
	}
	cache := joinOrderDiscardedSignatureCache{limit: 4}
	item := joinOrderDPRankedState{
		signature: "same",
		state: joinOrderDPState{
			work: 42,
			order: []int{2, 1, 0},
			distinct: map[string]uint64{"large-statistics": 100},
			maxFrequency: map[string]uint64{"skew": 50},
			valueFrequency: map[string]map[string]uint64{"histogram": {"x": 50}},
			coverageLineage: strings.Repeat("lineage", 100),
			history: &joinOrderDPHistory{rows: 99},
			lineage: &joinOrderDPLineage{},
		},
	}
	cache.remember(item, less)
	got, exists := cache.get("same")
	if !exists {
		t.Fatal("remembered entry not found")
	}
	if got.state.work != item.state.work || !slices.Equal(got.state.order, item.state.order) {
		t.Fatalf("ranking fields changed: got work=%d order=%v", got.state.work, got.state.order)
	}
	if got.state.distinct != nil || got.state.maxFrequency != nil ||
		got.state.valueFrequency != nil || got.state.coverageLineage != "" ||
		got.state.history != nil || got.state.lineage != nil {
		t.Fatal("discarded cache retained non-ranking DP state")
	}
}
