package runtime

import (
	"math/rand"
	"reflect"
	"testing"
)

func TestJoinHistogramSingleFrequencyMergeDifferential(t *testing.T) {
	const seed = 1500
	rng := rand.New(rand.NewSource(seed))
	for iteration := 0; iteration < 2000; iteration++ {
		existing := make([]uint64, 0, 64)
		counts := make(map[uint64]uint64, 8)
		for i := 0; i < 1+rng.Intn(64); i++ {
			frequency := uint64(1 + rng.Intn(8))
			existing = append(existing, frequency)
			counts[frequency]++
		}
		// The input histogram is required to be descending.
		for i := 0; i < len(existing); i++ {
			for j := i + 1; j < len(existing); j++ {
				if existing[j] > existing[i] {
					existing[i], existing[j] = existing[j], existing[i]
				}
			}
		}
		removed := map[uint64]uint64{}
		if rng.Intn(2) == 0 {
			for frequency, count := range counts {
				if rng.Intn(2) == 0 {
					removed[frequency] = uint64(1 + rng.Intn(int(count)))
					break
				}
			}
		}
		added := map[uint64]uint64{}
		if rng.Intn(2) == 0 {
			added[uint64(1+rng.Intn(8))] = uint64(1 + rng.Intn(8))
		}
		originalExisting := append([]uint64(nil), existing...)
		originalRemoved := cloneUint64CountMapForTest(removed)
		originalAdded := cloneUint64CountMapForTest(added)

		got, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
		if err != nil {
			t.Fatalf("iteration %d: merge failed: %v", iteration, err)
		}
		removedEvents, err := expandJoinHistogramFrequencyCounts(removed)
		if err != nil { t.Fatal(err) }
		addedEvents, err := expandJoinHistogramFrequencyCounts(added)
		if err != nil { t.Fatal(err) }
		want := mergeJoinFrequencyHistogram(existing, removedEvents, addedEvents)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("iteration %d: merge = %v, want %v (existing=%v removed=%v added=%v)", iteration, got, want, existing, removed, added)
		}
		if !reflect.DeepEqual(existing, originalExisting) || !reflect.DeepEqual(removed, originalRemoved) || !reflect.DeepEqual(added, originalAdded) {
			t.Fatalf("iteration %d: merge mutated an input", iteration)
		}
	}
}

func cloneUint64CountMapForTest(source map[uint64]uint64) map[uint64]uint64 {
	result := make(map[uint64]uint64, len(source))
	for key, value := range source { result[key] = value }
	return result
}

func TestJoinHistogramSingleFrequencyMergeRejectsInvalidRemoval(t *testing.T) {
	tests := []struct {
		name string
		existing []uint64
		removed map[uint64]uint64
		added map[uint64]uint64
	}{
		{name: "absent frequency", existing: []uint64{5, 3, 1}, removed: map[uint64]uint64{4: 1}},
		{name: "excess multiplicity", existing: []uint64{5, 3, 1}, removed: map[uint64]uint64{3: 2}},
		{name: "zero removal", existing: []uint64{5, 3, 1}, removed: map[uint64]uint64{3: 0}},
		{name: "zero addition", existing: []uint64{5, 3, 1}, added: map[uint64]uint64{4: 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := mergeJoinFrequencyHistogramCounts(test.existing, test.removed, test.added); err == nil {
				t.Fatal("expected invalid single-frequency delta to fail")
			}
		})
	}
}
