package runtime

import "testing"

var joinOrderCandidateMaskBenchmarkSink uint64

func BenchmarkJoinOrderCandidateEnumeration(b *testing.B) {
	for _, workload := range []struct {
		name string
		neighbors []uint16
		mask uint64
		order []int
	}{
		{
			name: "sparse-12",
			neighbors: []uint16{
				1 << 1, (1 << 0) | (1 << 2), (1 << 1) | (1 << 3),
				(1 << 2) | (1 << 4), (1 << 3) | (1 << 5), (1 << 4) | (1 << 6),
				(1 << 5) | (1 << 7), (1 << 6) | (1 << 8), (1 << 7) | (1 << 9),
				(1 << 8) | (1 << 10), (1 << 9) | (1 << 11), 1 << 10,
			},
			mask: 0b000000000111, order: []int{0, 1, 2},
		},
		{
			name: "dense-12",
			neighbors: []uint16{
				0x0ffe, 0x0ffd, 0x0ffb, 0x0ff7, 0x0fef, 0x0fdf,
				0x0fbf, 0x0f7f, 0x0eff, 0x0dff, 0x0bff, 0x07ff,
			},
			mask: 0b000000000111, order: []int{0, 1, 2},
		},
	} {
		b.Run(workload.name+"/scan", func(b *testing.B) {
			b.ReportAllocs()
			var result uint64
			for i := 0; i < b.N; i++ {
				var candidates uint64
				for candidate := range workload.neighbors {
					bit := uint64(1) << candidate
					if workload.mask&bit != 0 {
						continue
					}
					for _, prior := range workload.order {
						if workload.neighbors[prior]&uint16(1<<candidate) != 0 {
							candidates |= bit
							break
						}
					}
				}
				result ^= candidates
			}
			joinOrderCandidateMaskBenchmarkSink = result
		})
		b.Run(workload.name+"/mask", func(b *testing.B) {
			b.ReportAllocs()
			var result uint64
			for i := 0; i < b.N; i++ {
				result ^= joinOrderExpandableRelationMask(workload.mask, workload.neighbors)
			}
			joinOrderCandidateMaskBenchmarkSink = result
		})
		b.Run(workload.name+"/recompute-8-states", func(b *testing.B) {
			b.ReportAllocs()
			var result uint64
			for i := 0; i < b.N; i++ {
				for state := 0; state < 8; state++ {
					result ^= joinOrderExpandableRelationMask(workload.mask, workload.neighbors)
				}
			}
			joinOrderCandidateMaskBenchmarkSink = result
		})
		b.Run(workload.name+"/reuse-8-states", func(b *testing.B) {
			b.ReportAllocs()
			var result uint64
			for i := 0; i < b.N; i++ {
				candidates := joinOrderExpandableRelationMask(workload.mask, workload.neighbors)
				for state := 0; state < 8; state++ {
					result ^= candidates
				}
			}
			joinOrderCandidateMaskBenchmarkSink = result
		})
	}
}
