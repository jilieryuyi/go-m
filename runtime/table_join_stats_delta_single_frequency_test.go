package runtime

import (
	"math/rand"
	"reflect"
	"slices"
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

func TestJoinHistogramSingleFrequencyMergeBoundaryCases(t *testing.T) {
	tests := []struct {
		name string
		existing []uint64
		removed map[uint64]uint64
		added map[uint64]uint64
		want []uint64
	}{
		{name: "prepend above maximum", existing: []uint64{8, 5, 2}, added: map[uint64]uint64{11: 2}, want: []uint64{11, 11, 8, 5, 2}},
		{name: "insert between buckets", existing: []uint64{9, 5, 2}, added: map[uint64]uint64{7: 2}, want: []uint64{9, 7, 7, 5, 2}},
		{name: "append below minimum", existing: []uint64{9, 5, 2}, added: map[uint64]uint64{1: 2}, want: []uint64{9, 5, 2, 1, 1}},
		{name: "merge equal frequency", existing: []uint64{9, 5, 5, 2}, added: map[uint64]uint64{5: 2}, want: []uint64{9, 5, 5, 5, 5, 2}},
		{name: "remove all and replace", existing: []uint64{6, 6, 3}, removed: map[uint64]uint64{6: 2}, added: map[uint64]uint64{4: 3}, want: []uint64{4, 4, 4, 3}},
		{name: "empty source", added: map[uint64]uint64{4: 2}, want: []uint64{4, 4}},
		{name: "remove all", existing: []uint64{3, 3}, removed: map[uint64]uint64{3: 2}, want: []uint64{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := mergeJoinFrequencyHistogramCounts(test.existing, test.removed, test.added)
			if err != nil { t.Fatalf("merge failed: %v", err) }
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("merge = %v, want %v", got, test.want)
			}
			if len(test.existing) > 0 && len(got) > 0 {
				original := append([]uint64(nil), test.existing...)
				got[0] = 0
				if !reflect.DeepEqual(test.existing, original) {
					t.Fatal("result mutation changed the source histogram")
				}
			}
		})
	}
}


func FuzzJoinHistogramSingleFrequencyMergeMatchesReference(f *testing.F) {
	f.Add([]byte{3, 7, 2, 7, 1, 4, 4})
	f.Add([]byte{0, 0, 0})
	f.Add([]byte{15, 15, 15, 1, 1, 1, 8, 8})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 512 {
			data = data[:512]
		}
		existing := make([]uint64, len(data))
		for i, value := range data {
			existing[i] = uint64(value%16 + 1)
		}
		slices.SortFunc(existing, compareUint64Descending)

		removed := make(map[uint64]uint64, 1)
		added := make(map[uint64]uint64, 1)
		if len(data) > 0 {
			removeFrequency := uint64(data[0]%16 + 1)
			var available uint64
			for _, frequency := range existing {
				if frequency == removeFrequency { available++ }
			}
			if available > 0 && data[0]&1 == 1 {
				removed[removeFrequency] = uint64(data[0]>>1)%available + 1
			}
			if data[0]&2 != 0 {
				added[uint64((data[0]>>2)%16 + 1)] = uint64((data[0]>>4)%4 + 1)
			}
		}
		got, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
		if err != nil {
			t.Fatalf("specialized merge failed: %v", err)
		}
		removedEvents, err := expandJoinHistogramFrequencyCounts(removed)
		if err != nil { t.Fatal(err) }
		addedEvents, err := expandJoinHistogramFrequencyCounts(added)
		if err != nil { t.Fatal(err) }
		want := mergeJoinFrequencyHistogram(append([]uint64(nil), existing...), removedEvents, addedEvents)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("specialized merge mismatch: existing=%v removed=%v added=%v got=%v want=%v", existing, removed, added, got, want)
		}
	})
}
