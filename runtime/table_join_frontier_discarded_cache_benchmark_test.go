package runtime

import (
	"fmt"
	"strings"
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
					joinOrderFrontierDiscardedCacheBenchmarkSink = cache
				}
			})
		}
	}
}

var joinOrderFrontierDiscardedCacheBenchmarkSink joinOrderDiscardedSignatureCache


// BenchmarkJoinOrderDiscardedSignatureCacheByteBudget measures how the
// discarded-signature cache behaves as encoded signature width grows. The
// cache must stop retaining keys at its byte budget even when entry capacity
// remains available.
func BenchmarkJoinOrderDiscardedSignatureCacheByteBudget(b *testing.B) {
	for _, width := range []int{16, 1024, 64 << 10} {
		signatures := make([]string, 256)
		for index := range signatures {
			signatures[index] = fmt.Sprintf("%08d", index) + strings.Repeat("x", width)
		}
		b.Run(fmt.Sprintf("signature_bytes_%d", width+8), func(b *testing.B) {
			less := func(left, right joinOrderDPRankedState) bool {
				return left.state.work < right.state.work
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				cache := joinOrderDiscardedSignatureCache{limit: 4096}
				for index, signature := range signatures {
					cache.remember(joinOrderDPRankedState{
						signature: signature,
						state: joinOrderDPState{
							work: uint64(index),
							order: []int{index % 16},
							distinct: map[string]uint64{"retained": uint64(index)},
						},
					}, less)
				}
				joinOrderFrontierDiscardedCacheBenchmarkSink = cache
			}
		})
	}
}
