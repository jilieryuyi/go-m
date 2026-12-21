package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureCacheBenchmarkSink string
var joinOrderSignatureCacheEntryBenchmarkSink int

// BenchmarkJoinOrderFrontierSignatureCacheAccessPatterns separates the cost of
// repeated source-index lookups from signature generation. Candidate fixtures
// and cache warm-up are outside the timed region.
func BenchmarkJoinOrderFrontierSignatureCacheAccessPatterns(b *testing.B) {
	for _, count := range []int{16, 64, 256, 1024, 4096} {
		states := make([]joinOrderDPState, count)
		for index := range states {
			states[index] = makeJoinOrderSignatureWorkspaceShapeState(4+index%13, 1+index%4, 2+index%7)
			states[index].rows += uint64(index * 17)
			states[index].work = uint64(index*31 + 1)
		}
		for _, pattern := range []string{"hot", "round_robin"} {
			for _, cached := range []bool{false, true} {
				mode := "uncached"
				if cached { mode = "cached" }
				b.Run(fmt.Sprintf("candidates_%d/%s/%s", count, pattern, mode), func(b *testing.B) {
					source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
					if cached {
						source.prepareSignatureCache()
						for index := range states { source.at(index) }
					}
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						index := 0
						if pattern == "round_robin" { index = iteration % count }
						joinOrderSignatureCacheBenchmarkSink = source.at(index).signature
					}
				})
			}
		}
	}
}


// BenchmarkJoinOrderFrontierSignatureCacheEntryLimit measures the allocation
// cost at and beyond the cache-index entry ceiling. The above-limit cases must
// take the uncached path and avoid allocating a per-candidate []string index.
func BenchmarkJoinOrderFrontierSignatureCacheEntryLimit(b *testing.B) {
	for _, count := range []int{
		joinOrderFrontierSignatureCacheMaxEntries - 1,
		joinOrderFrontierSignatureCacheMaxEntries,
		joinOrderFrontierSignatureCacheMaxEntries + 1,
		joinOrderFrontierSignatureCacheMaxEntries * 2,
	} {
		states := make([]joinOrderDPState, count)
		for index := range states {
			states[index] = joinOrderDPState{rows: uint64(index + 1), order: []int{index % 31}}
		}
		b.Run(fmt.Sprintf("candidates_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				source := joinOrderFrontierCandidateSource{states: states}
				source.prepareSignatureCache()
				joinOrderSignatureCacheEntryBenchmarkSink = len(source.signatureCache)
			}
		})
	}
}
