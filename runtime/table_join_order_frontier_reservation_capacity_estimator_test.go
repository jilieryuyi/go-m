package runtime

import (
	"fmt"
	"testing"
)

const joinOrderReservationCapacitySampleMask uint64 = 15

// estimateJoinOrderReservationMissingKeys samples histogram keys by a stable
// string hash. It scans the histogram map once but performs prefix membership
// probes only for the deterministic sample. A zero-sized sample deliberately
// falls back to the safe upper bound rather than guessing.
func estimateJoinOrderReservationMissingKeys(prefix, histogram map[string]uint64) int {
	if len(histogram) == 0 {
		return 0
	}
	sampled, sampledMissing := 0, 0
	for key := range histogram {
		hash := uint64(14695981039346656037)
		for index := 0; index < len(key); index++ {
			hash ^= uint64(key[index])
			hash *= 1099511628211
		}
		if hash&joinOrderReservationCapacitySampleMask != 0 {
			continue
		}
		sampled++
		if _, exists := prefix[key]; !exists {
			sampledMissing++
		}
	}
	if sampled == 0 {
		return len(histogram)
	}
	estimate := (sampledMissing*len(histogram) + sampled - 1) / sampled
	if estimate > len(histogram) {
		estimate = len(histogram)
	}
	return estimate
}

func promoteJoinOrderReservationCapacityEstimated(
	prefix, histogram map[string]uint64,
) map[string]uint64 {
	capacity := len(prefix) + estimateJoinOrderReservationMissingKeys(prefix, histogram)
	promoted := make(map[string]uint64, capacity)
	for key, value := range prefix {
		promoted[key] = value
	}
	for key, value := range histogram {
		promoted[key] = value
	}
	return promoted
}

func TestJoinOrderReservationCapacityEstimatorPreservesPromotion(t *testing.T) {
	for _, prefixCount := range []int{0, 1, 32, 256} {
		for _, histogramCount := range []int{1, 8, 32, 256} {
			for _, overlap := range []int{0, 25, 50, 75, 100} {
				prefix, histogram := joinOrderReservationPromotionFixture(prefixCount, histogramCount, overlap)
				want := promoteJoinOrderReservationCapacityFixture(
					prefix, histogram, joinOrderReservationPromotionUpperBound,
				)
				got := promoteJoinOrderReservationCapacityEstimated(prefix, histogram)
				if len(got) != len(want) {
					t.Fatalf("prefix=%d histogram=%d overlap=%d: got %d keys, want %d",
						prefixCount, histogramCount, overlap, len(got), len(want))
				}
				for key, value := range want {
					if got[key] != value {
						t.Fatalf("prefix=%d histogram=%d overlap=%d: key %q got %d want %d",
							prefixCount, histogramCount, overlap, key, got[key], value)
					}
				}
				estimatedMissing := estimateJoinOrderReservationMissingKeys(prefix, histogram)
				actualMissing := len(want) - len(prefix)
				if estimatedMissing < 0 || estimatedMissing > len(histogram) {
					t.Fatalf("prefix=%d histogram=%d overlap=%d: estimate %d outside [0,%d]",
						prefixCount, histogramCount, overlap, estimatedMissing, len(histogram))
				}
				if actualMissing > 0 && estimatedMissing == 0 {
					t.Fatalf("prefix=%d histogram=%d overlap=%d: estimate unexpectedly zero with %d missing keys",
						prefixCount, histogramCount, overlap, actualMissing)
				}
			}
		}
	}
}

var joinOrderReservationCapacityEstimatorBenchmarkSink map[string]uint64

func BenchmarkJoinOrderReservationCapacityEstimator(b *testing.B) {
	strategies := []string{"upper-bound-sum", "prefix-only", "exact-union-prescan", "sampled-estimate"}
	for _, prefixCount := range []int{32, 256, 1024} {
		for _, histogramCount := range []int{8, 64, 256} {
			for _, overlap := range []int{0, 25, 50, 75, 100} {
				prefix, histogram := joinOrderReservationPromotionFixture(prefixCount, histogramCount, overlap)
				for _, strategy := range strategies {
					name := fmt.Sprintf("prefix_%04d/histogram_%04d/overlap_%03d/%s",
						prefixCount, histogramCount, overlap, strategy)
					b.Run(name, func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for iteration := 0; iteration < b.N; iteration++ {
							var promoted map[string]uint64
							switch strategy {
							case "upper-bound-sum":
								promoted = promoteJoinOrderReservationCapacityFixture(
									prefix, histogram, joinOrderReservationPromotionUpperBound,
								)
							case "prefix-only":
								promoted = promoteJoinOrderReservationCapacityFixture(
									prefix, histogram, joinOrderReservationPromotionPrefixOnly,
								)
							case "exact-union-prescan":
								promoted = promoteJoinOrderReservationCapacityFixture(
									prefix, histogram, joinOrderReservationPromotionExactUnion,
								)
							case "sampled-estimate":
								promoted = promoteJoinOrderReservationCapacityEstimated(prefix, histogram)
							}
							joinOrderReservationCapacityEstimatorBenchmarkSink = promoted
						}
					})
				}
			}
		}
	}
}
