package runtime

import (
	"fmt"
	"testing"
)

var joinOrderReservationPromotionCapacityBenchmarkSink map[string]uint64

type joinOrderReservationPromotionCapacityStrategy string

const (
	joinOrderReservationPromotionUpperBound joinOrderReservationPromotionCapacityStrategy = "upper-bound-sum"
	joinOrderReservationPromotionPrefixOnly joinOrderReservationPromotionCapacityStrategy = "prefix-only"
	joinOrderReservationPromotionExactUnion joinOrderReservationPromotionCapacityStrategy = "exact-union-prescan"
)

func joinOrderReservationPromotionFixture(prefixCount, histogramCount, overlapPercent int) (map[string]uint64, map[string]uint64) {
	prefix := make(map[string]uint64, prefixCount)
	histogram := make(map[string]uint64, histogramCount)
	for index := 0; index < prefixCount; index++ {
		prefix[fmt.Sprintf("prefix-key-%06d", index)] = uint64(index + 1)
	}
	overlapCount := histogramCount * overlapPercent / 100
	if overlapCount > prefixCount {
		overlapCount = prefixCount
	}
	for index := 0; index < histogramCount; index++ {
		key := fmt.Sprintf("histogram-key-%06d", index)
		if index < overlapCount {
			key = fmt.Sprintf("prefix-key-%06d", index)
		}
		histogram[key] = uint64(index + 100)
	}
	return prefix, histogram
}

func promoteJoinOrderReservationCapacityFixture(
	prefix, histogram map[string]uint64,
	strategy joinOrderReservationPromotionCapacityStrategy,
) map[string]uint64 {
	capacity := len(prefix) + len(histogram)
	switch strategy {
	case joinOrderReservationPromotionPrefixOnly:
		capacity = len(prefix)
	case joinOrderReservationPromotionExactUnion:
		capacity = len(prefix)
		for key := range histogram {
			if _, exists := prefix[key]; !exists {
				capacity++
			}
		}
	}
	promoted := make(map[string]uint64, capacity)
	for key, value := range prefix {
		promoted[key] = value
	}
	for key, value := range histogram {
		promoted[key] = value
	}
	return promoted
}

func TestJoinOrderReservationPromotionCapacityStrategiesMatch(t *testing.T) {
	for _, prefixCount := range []int{0, 1, 32, 256} {
		for _, histogramCount := range []int{1, 32, 256} {
			for _, overlap := range []int{0, 25, 50, 75, 100} {
				prefix, histogram := joinOrderReservationPromotionFixture(prefixCount, histogramCount, overlap)
				want := promoteJoinOrderReservationCapacityFixture(prefix, histogram, joinOrderReservationPromotionUpperBound)
				for _, strategy := range []joinOrderReservationPromotionCapacityStrategy{
					joinOrderReservationPromotionPrefixOnly,
					joinOrderReservationPromotionExactUnion,
				} {
					got := promoteJoinOrderReservationCapacityFixture(prefix, histogram, strategy)
					if len(got) != len(want) {
						t.Fatalf("prefix=%d histogram=%d overlap=%d strategy=%s: got %d keys, want %d",
							prefixCount, histogramCount, overlap, strategy, len(got), len(want))
					}
					for key, value := range want {
						if got[key] != value {
							t.Fatalf("prefix=%d histogram=%d overlap=%d strategy=%s: key %q got %d want %d",
								prefixCount, histogramCount, overlap, strategy, key, got[key], value)
						}
					}
				}
			}
		}
	}
}

// BenchmarkJoinOrderReservationPromotionCapacity isolates map promotion from
// winner comparison. It compares the current safe sum capacity with a
// prefix-sized allocation and an exact-union pre-scan. Fixture creation is
// outside the timed region; all strategies produce the same final map.
func BenchmarkJoinOrderReservationPromotionCapacity(b *testing.B) {
	strategies := []joinOrderReservationPromotionCapacityStrategy{
		joinOrderReservationPromotionUpperBound,
		joinOrderReservationPromotionPrefixOnly,
		joinOrderReservationPromotionExactUnion,
	}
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
							joinOrderReservationPromotionCapacityBenchmarkSink =
								promoteJoinOrderReservationCapacityFixture(prefix, histogram, strategy)
						}
					})
				}
			}
		}
	}
}
