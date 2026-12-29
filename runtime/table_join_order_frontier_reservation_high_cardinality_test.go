package runtime

import (
	"fmt"
	"testing"
)

func joinOrderReservationStableKeySampled(key string) bool {
	hash := uint64(14695981039346656037)
	for index := 0; index < len(key); index++ {
		hash ^= uint64(key[index])
		hash *= 1099511628211
	}
	return hash&joinOrderReservationCapacitySampleMask == 0
}

func joinOrderReservationHighCardinalityFixture(
	keyCount, overlapPercent int,
	distribution string,
) (map[string]uint64, map[string]uint64) {
	prefix := make(map[string]uint64, keyCount*20)
	histogram := make(map[string]uint64, keyCount)
	for index := 0; index < keyCount*20; index++ {
		prefix[fmt.Sprintf("prefix-%08d", index)] = uint64(index + 1)
	}
	overlapCount := keyCount * overlapPercent / 100
	selected := 0
	for index := 0; selected < overlapCount; index++ {
		key := fmt.Sprintf("prefix-%08d", index)
		sampled := joinOrderReservationStableKeySampled(key)
		if distribution == "sample-heavy" && !sampled {
			continue
		}
		if distribution == "sample-light" && sampled {
			continue
		}
		prefix[key] = uint64(index + 1)
		histogram[key] = uint64(index + 100)
		selected++
	}
	for index := 0; index < keyCount-overlapCount; index++ {
		key := fmt.Sprintf("histogram-only-%08d", index)
		histogram[key] = uint64(index + 100000)
	}
	return prefix, histogram
}

func TestJoinOrderReservationEstimatorErrorAgainstExactMissingKeys(t *testing.T) {
	for _, keyCount := range []int{1000, 10000, 50000} {
		for _, overlap := range []int{0, 50, 95, 100} {
			for _, distribution := range []string{"uniform", "sample-heavy", "sample-light"} {
				prefix, histogram := joinOrderReservationHighCardinalityFixture(keyCount, overlap, distribution)
				exactMissing := 0
				for key := range histogram {
					if _, exists := prefix[key]; !exists { exactMissing++ }
				}
				estimatedMissing := estimateJoinOrderReservationMissingKeys(prefix, histogram)
				absoluteError := estimatedMissing - exactMissing
				if absoluteError < 0 { absoluteError = -absoluteError }
				relativeError := float64(0)
				if exactMissing > 0 { relativeError = float64(absoluteError) / float64(exactMissing) } else if estimatedMissing != 0 { relativeError = 1 }
				t.Logf("keys=%d overlap=%d%% distribution=%s exact_missing=%d estimated_missing=%d absolute_error=%d relative_error=%.6f",
					keyCount, overlap, distribution, exactMissing, estimatedMissing, absoluteError, relativeError)
			}
		}
	}
}

func TestJoinOrderReservationEstimatorEmptySampleUsesUpperBound(t *testing.T) {
	prefix := map[string]uint64{"present": 1}
	histogram := make(map[string]uint64, 8)
	for index := 0; len(histogram) < 8; index++ {
		key := fmt.Sprintf("unsampled-%08d", index)
		if joinOrderReservationStableKeySampled(key) { continue }
		histogram[key] = uint64(index + 1)
	}
	if estimate := estimateJoinOrderReservationMissingKeys(prefix, histogram); estimate != len(histogram) {
		t.Fatalf("empty sample estimate = %d, want safe upper bound %d", estimate, len(histogram))
	}
}

func TestJoinOrderReservationHighCardinalityEstimatorBoundaries(t *testing.T) {
	for _, keyCount := range []int{1000, 10000, 50000} {
		for _, overlap := range []int{0, 50, 95, 100} {
			for _, distribution := range []string{"uniform", "sample-heavy", "sample-light"} {
				prefix, histogram := joinOrderReservationHighCardinalityFixture(keyCount, overlap, distribution)
				first := estimateJoinOrderReservationMissingKeys(prefix, histogram)
				second := estimateJoinOrderReservationMissingKeys(prefix, histogram)
				if first != second {
					t.Fatalf("keys=%d overlap=%d distribution=%s: nondeterministic estimates %d and %d",
						keyCount, overlap, distribution, first, second)
				}
				if first < 0 || first > len(histogram) {
					t.Fatalf("keys=%d overlap=%d distribution=%s: estimate %d outside [0,%d]",
						keyCount, overlap, distribution, first, len(histogram))
				}
				got := promoteJoinOrderReservationCapacityEstimated(prefix, histogram)
				if len(got) != len(prefix)+len(histogram)-overlap*keyCount/100 {
					t.Fatalf("keys=%d overlap=%d distribution=%s: promoted cardinality=%d",
						keyCount, overlap, distribution, len(got))
				}
			}
		}
	}
}

var joinOrderReservationHighCardinalityBenchmarkSink map[string]uint64

func BenchmarkJoinOrderReservationHighCardinality(b *testing.B) {
	for _, keyCount := range []int{10000, 50000, 100000} {
		for _, overlap := range []int{0, 50, 95, 100} {
			for _, distribution := range []string{"uniform", "sample-heavy", "sample-light"} {
				prefix, histogram := joinOrderReservationHighCardinalityFixture(keyCount, overlap, distribution)
				for _, strategy := range []string{"upper-bound-sum", "sampled-estimate"} {
					name := fmt.Sprintf("keys_%06d/overlap_%03d/%s/%s",
						keyCount, overlap, distribution, strategy)
					b.Run(name, func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for iteration := 0; iteration < b.N; iteration++ {
							if strategy == "upper-bound-sum" {
								joinOrderReservationHighCardinalityBenchmarkSink =
									promoteJoinOrderReservationCapacityFixture(
										prefix, histogram, joinOrderReservationPromotionUpperBound,
									)
							} else {
								joinOrderReservationHighCardinalityBenchmarkSink =
									promoteJoinOrderReservationCapacityEstimated(prefix, histogram)
							}
						}
					})
				}
			}
		}
	}
}
