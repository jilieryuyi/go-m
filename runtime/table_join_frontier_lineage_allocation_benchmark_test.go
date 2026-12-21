package runtime

import "testing"

var joinOrderLineageAllocationBenchmarkSink *joinOrderDPLineage

func BenchmarkJoinOrderDPLineageSnapshot(b *testing.B) {
	parent := &joinOrderDPLineage{relationIndex: 1}
	predicates := []int{1, 3, 5, 7}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		joinOrderLineageAllocationBenchmarkSink = newJoinOrderDPLineage(
			"representative-signature", i, predicates, uint64(i+1), uint64(i+10), parent,
		)
	}
}

// This comparison models a large duplicate-signature batch: eager construction
// snapshots every candidate although only the final representative is kept.
func BenchmarkJoinOrderDPLineageDuplicateBatch(b *testing.B) {
	const candidates = 128
	parent := &joinOrderDPLineage{relationIndex: 1}
	predicates := []int{1, 3, 5, 7}
	b.Run("eager_all_candidates", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			for candidate := 0; candidate < candidates; candidate++ {
				joinOrderLineageAllocationBenchmarkSink = newJoinOrderDPLineage(
					"same-signature", candidate, predicates, 100, uint64(candidate), parent,
				)
			}
		}
	})
	b.Run("deferred_winner_only", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			winner := candidates - 1
			joinOrderLineageAllocationBenchmarkSink = newJoinOrderDPLineage(
				"same-signature", winner, predicates, 100, uint64(winner), parent,
			)
		}
	})
}
