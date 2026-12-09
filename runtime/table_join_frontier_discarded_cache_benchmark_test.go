package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkJoinOrderDiscardedSignatureCache(b *testing.B) {
	const candidateCount = 8192
	for _, cacheLimit := range []int{64, 256, 4096} {
		for _, duplicatePercent := range []int{0, 50, 90} {
			name := fmt.Sprintf("limit_%d/duplicates_%d", cacheLimit, duplicatePercent)
			signatures := make([]string, candidateCount)
			for index := range signatures {
				uniqueCount := candidateCount * (100 - duplicatePercent) / 100
				if uniqueCount < 1 {
					uniqueCount = 1
				}
				signatures[index] = fmt.Sprintf("signature-%05d", index%uniqueCount)
			}
			b.Run(name, func(b *testing.B) {
				less := func(left, right joinOrderDPRankedState) bool {
					return left.state.work < right.state.work
				}
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					cache := joinOrderDiscardedSignatureCache{limit: cacheLimit}
					for index, signature := range signatures {
						candidate := joinOrderDPRankedState{
							signature: signature,
							state: joinOrderDPState{work: uint64(candidateCount - index)},
						}
						if previous, exists := cache.get(signature); exists {
							if less(candidate, previous) {
								cache.remember(candidate, less)
							}
							continue
						}
						cache.remember(candidate, less)
					}
					joinOrderDiscardedCacheBenchmarkSink = cache
				}
			})
		}
	}
}

var joinOrderDiscardedCacheBenchmarkSink joinOrderDiscardedSignatureCache
