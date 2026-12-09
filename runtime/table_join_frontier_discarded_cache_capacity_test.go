package runtime

import "testing"

func TestJoinOrderDiscardedSignatureCacheInitialCapacity(t *testing.T) {
	tests := []struct {
		name string
		candidates int
		frontier int
		cacheLimit int
		want int
	}{
		{name: "disabled", candidates: 4096, frontier: 256, cacheLimit: 0, want: 0},
		{name: "duplicate-heavy before heap fills", candidates: 128, frontier: 256, cacheLimit: 1024, want: 256},
		{name: "small input keeps minimum", candidates: 4, frontier: 256, cacheLimit: 1024, want: 8},
		{name: "two insertions per candidate", candidates: 265, frontier: 256, cacheLimit: 1024, want: 530},
		{name: "estimate capped at cache limit", candidates: 512, frontier: 256, cacheLimit: 1024, want: 1024},
		{name: "estimate capped", candidates: 4096, frontier: 256, cacheLimit: 1024, want: 1024},
		{name: "negative cache limit", candidates: 4096, frontier: 256, cacheLimit: -1, want: 0},
		{name: "saturates before overflow", candidates: int(^uint(0) >> 1), frontier: 1, cacheLimit: 4096, want: 4096},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderDiscardedSignatureCacheInitialCapacity(
				test.candidates, test.frontier, test.cacheLimit,
			); got != test.want {
				t.Fatalf("initial capacity=%d, want %d", got, test.want)
			}
		})
	}
}

func TestJoinOrderDiscardedSignatureCacheInitialCapacityIsLazy(t *testing.T) {
	cache := joinOrderDiscardedSignatureCache{
		limit: 1024,
		initialCapacity: 512,
	}
	if cache.entries != nil || cache.order != nil {
		t.Fatal("capacity hint eagerly allocated cache storage")
	}
	cache.remember(joinOrderDPRankedState{
		signature: "first",
		state: joinOrderDPState{work: 1},
	}, func(left, right joinOrderDPRankedState) bool {
		return left.state.work < right.state.work
	})
	if len(cache.entries) != 1 || len(cache.order) != 1 {
		t.Fatalf("first insertion sizes entries=%d order=%d, want 1",
			len(cache.entries), len(cache.order))
	}
	if cap(cache.order) != 512 {
		t.Fatalf("FIFO capacity=%d, want hinted capacity 512", cap(cache.order))
	}
}
