package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureCacheBenchmarkSink string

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
