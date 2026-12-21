package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderFrontierPreparedSignatureCacheRandomizedParity verifies that
// lazy source-index memoization is observationally equivalent to fresh
// canonical encoding across deterministic, heterogeneous candidate sets.
func TestJoinOrderFrontierPreparedSignatureCacheRandomizedParity(t *testing.T) {
	const candidateCount = 257
	states := make([]joinOrderDPState, candidateCount)
	for index := range states {
		states[index] = makeJoinOrderSignatureWorkspaceShapeState(
			index%37,
			index%9,
			(index*7)%23,
		)
		states[index].rows += uint64(index*19 + 1)
		states[index].work = uint64(index*31 + 3)
		states[index].order = []int{index % 17, (index * 5) % 17, index % 17}
		if index%13 == 0 {
			states[index].distinct = nil
		}
		if index%11 == 0 {
			states[index].maxFrequency = nil
		}
		if index%7 == 0 {
			states[index].valueFrequency = nil
		}
	}

	source := joinOrderFrontierCandidateSource{
		states: states,
		workspace: new(joinOrderSignatureWorkspace),
	}
	source.prepareSignatureCache()
	if len(source.signatureCache) != len(states) {
		t.Fatalf("cache length=%d, want %d", len(source.signatureCache), len(states))
	}

	// Walk in reverse order to avoid accidentally relying on sequential fills.
	for index := len(states) - 1; index >= 0; index-- {
		got := source.at(index).signature
		want := joinOrderStateSignature(states[index])
		if got != want {
			t.Fatalf("candidate %d cached signature differs from canonical encoder", index)
		}
		if source.signatureCache[index] != want {
			t.Fatalf("candidate %d was not memoized with its canonical signature", index)
		}
	}

	// Interleave unrelated workspace use, then revisit candidates in a
	// deterministic permutation. Cached values must be independent of scratch
	// buffer contents and access order.
	for iteration := 0; iteration < 4*candidateCount; iteration++ {
		index := (iteration*97 + 41) % candidateCount
		noise := makeJoinOrderSignatureWorkspaceShapeState(iteration%53, iteration%8, iteration%19)
		source.workspace.signature(noise)
		if got, want := source.at(index).signature, joinOrderStateSignature(states[index]); got != want {
			t.Fatalf("iteration %d candidate %d changed after workspace reuse", iteration, index)
		}
	}
}

// BenchmarkJoinOrderFrontierSignatureCacheColdAndWarm compares the cost of
// constructing a lazy cache for each planning pass with reusing a prepared
// cache across multiple passes. Candidate construction is outside timing.
func BenchmarkJoinOrderFrontierSignatureCacheColdAndWarm(b *testing.B) {
	for _, count := range []int{16, 64, 256, 1024} {
		states := make([]joinOrderDPState, count)
		for index := range states {
			states[index] = makeJoinOrderSignatureWorkspaceShapeState(5+index%19, 1+index%7, 2+index%11)
			states[index].rows += uint64(index + 1)
		}
		for _, passes := range []int{1, 2, 4, 8} {
			b.Run(fmt.Sprintf("candidates_%d/passes_%d", count, passes), func(b *testing.B) {
				b.Run("uncached", func(b *testing.B) {
					workspace := new(joinOrderSignatureWorkspace)
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
						for pass := 0; pass < passes; pass++ {
							for index := range states {
								joinOrderSignatureCacheBenchmarkSink = source.at(index).signature
							}
						}
					}
				})
				b.Run("lazy_cache_per_plan", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
						source.prepareSignatureCache()
						for pass := 0; pass < passes; pass++ {
							for index := range states {
								joinOrderSignatureCacheBenchmarkSink = source.at(index).signature
							}
						}
					}
				})
			})
		}
	}
}
