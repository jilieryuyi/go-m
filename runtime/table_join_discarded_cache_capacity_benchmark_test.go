package runtime

import (
	"fmt"
	"testing"
)

var joinOrderDiscardedCacheBenchmarkSink int

func joinOrderDiscardedCacheCapacityBenchmarkLess(left, right joinOrderDPRankedState) bool {
	return left.state.work < right.state.work
}

// BenchmarkJoinOrderDiscardedCacheCapacity isolates the allocation trade-off
// of the capacity hint from signature construction and Top-K heap work.
// Unique signatures stress map growth; repeated signatures measure the
// over-reservation cost when the cache sees a small working set.
func BenchmarkJoinOrderDiscardedCacheCapacity(b *testing.B) {
	const cacheLimit = 1024
	for _, candidateCount := range []int{64, 256, 512, 2048, 8192} {
		for _, uniqueCount := range []int{8, 64, 1024} {
			if uniqueCount > candidateCount {
				continue
			}
			items := make([]joinOrderDPRankedState, candidateCount)
			for index := range items {
				key := index % uniqueCount
				items[index] = joinOrderDPRankedState{
					signature: fmt.Sprintf("discarded-signature-%04d", key),
					state: joinOrderDPState{work: uint64(candidateCount - index)},
				}
			}
			for _, hinted := range []bool{false, true} {
				name := "default-eight"
				if hinted {
					name = "candidate-hint"
				}
				b.Run(fmt.Sprintf("candidates_%05d/unique_%04d/%s", candidateCount, uniqueCount, name), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						initialCapacity := 0
						if hinted {
							initialCapacity = joinOrderDiscardedSignatureCacheInitialCapacity(candidateCount, cacheLimit)
						}
						cache := joinOrderDiscardedSignatureCache{
							limit: cacheLimit,
							initialCapacity: initialCapacity,
						}
						for _, item := range items {
							cache.remember(item, joinOrderDiscardedCacheCapacityBenchmarkLess)
						}
						joinOrderDiscardedCacheBenchmarkSink = len(cache.entries) + len(cache.order)
					}
				})
			}
		}
	}
}
