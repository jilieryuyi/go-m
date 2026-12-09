package runtime

import (
	"math/rand"
	"sort"
	"testing"
)

func TestMergeJoinFrequencyHistogramMatchesFullSort(t *testing.T) {
	rng := rand.New(rand.NewSource(1476))
	for caseIndex := 0; caseIndex < 500; caseIndex++ {
		distinct := rng.Intn(256)
		existing := make([]uint64, distinct)
		for i := range existing {
			existing[i] = uint64(rng.Intn(1000) + 1)
		}
		sort.Slice(existing, func(i, j int) bool { return existing[i] > existing[j] })

		changedCount := rng.Intn(distinct + 1)
		removed := make([]uint64, changedCount)
		added := make([]uint64, changedCount+rng.Intn(8))
		for i := range removed {
			removed[i] = existing[i]
		}
		for i := range added {
			added[i] = uint64(rng.Intn(1000) + 1)
		}

		removeCounts := make(map[uint64]int, len(removed))
		for _, frequency := range removed {
			removeCounts[frequency]++
		}
		reference := make([]uint64, 0, len(existing)-len(removed)+len(added))
		for _, frequency := range existing {
			if removeCounts[frequency] > 0 {
				removeCounts[frequency]--
				continue
			}
			reference = append(reference, frequency)
		}
		reference = append(reference, added...)
		sort.Slice(reference, func(i, j int) bool { return reference[i] > reference[j] })

		got := mergeJoinFrequencyHistogram(existing, removed, append([]uint64(nil), added...))
		if len(got) != len(reference) {
			t.Fatalf("case %d: got %d frequencies, want %d", caseIndex, len(got), len(reference))
		}
		for i := range reference {
			if got[i] != reference[i] {
				t.Fatalf("case %d index %d: got %v, want %v", caseIndex, i, got, reference)
			}
		}
	}
}

func TestMergeJoinFrequencyHistogramHandlesDuplicateFrequencies(t *testing.T) {
	existing := []uint64{9, 7, 7, 7, 3, 3, 1}
	got := mergeJoinFrequencyHistogram(existing, []uint64{7, 3, 7}, []uint64{8, 3, 8})
	want := []uint64{9, 8, 8, 7, 3, 3, 1}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if existing[0] != 9 || existing[1] != 7 {
		t.Fatalf("merge mutated existing histogram: %v", existing)
	}
}

func BenchmarkMergeJoinFrequencyHistogram(b *testing.B) {
	const distinct = 10000
	existing := make([]uint64, distinct)
	for i := range existing {
		existing[i] = uint64(distinct - i)
	}
	for _, changed := range []int{1, 8, 64, 512} {
		removed := append([]uint64(nil), existing[:changed]...)
		added := make([]uint64, changed)
		for i := range added {
			added[i] = uint64(distinct + changed - i)
		}
		b.Run("incremental/"+itoaJoinDeltaBenchmark(changed), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				mergeJoinFrequencyHistogram(existing, removed, append([]uint64(nil), added...))
			}
		})
		b.Run("full-sort/"+itoaJoinDeltaBenchmark(changed), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				histogram := append([]uint64(nil), existing[changed:]...)
				histogram = append(histogram, added...)
				sort.Slice(histogram, func(i, j int) bool { return histogram[i] > histogram[j] })
			}
		})
	}
}

func itoaJoinDeltaBenchmark(value int) string {
	const digits = "0123456789"
	if value == 0 { return "0" }
	var buffer [20]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = digits[value%10]
		value /= 10
	}
	return string(buffer[position:])
}
