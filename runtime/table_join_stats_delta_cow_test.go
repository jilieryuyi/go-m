package runtime

import (
	"fmt"
	"testing"
)

func TestApplyTableJoinStatisticsDeltaCopyOnWriteDetachesChangedVector(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1},
			// The row replacement keeps this complete vector's value unchanged.
			composite: {"tenant-A/account-1": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"B": 1},
			composite: {"tenant-A/account-1": 1},
		},
	}
	updated, err := applyTableJoinStatisticsDelta(current, delta, true)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Relation.KeyFrequencyByValue[key]["B"] != 0 ||
		updated.Relation.KeyFrequencyByValue[key]["C"] != 1 {
		t.Fatalf("changed vector not updated: %v", updated.Relation.KeyFrequencyByValue[key])
	}
	if current.Relation.KeyFrequencyByValue[key]["B"] != 1 ||
		current.Relation.KeyFrequencyByValue[key]["C"] != 0 {
		t.Fatal("copy-on-write modified the source distribution")
	}
	if updated.Relation.KeyFrequencyByValue[composite]["tenant-A/account-1"] != 2 ||
		current.Relation.KeyFrequencyByValue[composite]["tenant-A/account-1"] != 2 {
		t.Fatal("unchanged vector was not preserved")
	}
	if updated.Relation.KeyFrequencyHistogram[key][0] != 2 ||
		current.Relation.KeyFrequencyHistogram[key][0] != 2 {
		t.Fatal("changed histogram was not detached and recomputed")
	}
	if err := ValidateTableJoinStatistics(updated); err != nil {
		t.Fatalf("copy-on-write result is invalid: %v", err)
	}
}

func TestApplyTableJoinStatisticsDeltaCopyOnWriteSupportsNoOpDelta(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	empty := map[string]map[string]uint64{key: {}, composite: {}}
	updated, err := applyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		AddedKeyFrequencyByValue: empty,
		RemovedKeyFrequencyByValue: empty,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Relation.Rows != current.Relation.Rows ||
		updated.Relation.DistinctKeys[key] != current.Relation.DistinctKeys[key] ||
		updated.Relation.MaxKeyFrequency[composite] != current.Relation.MaxKeyFrequency[composite] {
		t.Fatalf("no-op delta changed aggregate statistics: %+v", updated.Relation)
	}
	if err := ValidateTableJoinStatistics(updated); err != nil {
		t.Fatalf("no-op copy-on-write result invalid: %v", err)
	}
}


func TestApplyTableJoinStatisticsDeltaCopyOnWriteRejectsUnchangedVectorWhenRowsChange(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	empty := map[string]map[string]uint64{key: {}, composite: {}}
	_, err := applyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: empty,
		RemovedKeyFrequencyByValue: empty,
	}, true)
	if err == nil {
		t.Fatal("copy-on-write accepted a row-count change with unchanged distributions")
	}
}


func TestApplyTableJoinStatisticsDeltaRejectsPerVectorRowDeltaMismatch(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	_, err := ApplyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1},
			composite: {},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {},
			composite: {},
		},
	})
	if err == nil {
		t.Fatal("delta with inconsistent per-vector row totals was accepted")
	}
}

func TestApplyTableJoinStatisticsDeltaCopyOnWriteRejectsUnchangedVectorForZeroNetRowDelta(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	_, err := applyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		RowsAdded: 1,
		RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1},
			composite: {},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"B": 1},
			composite: {},
		},
	}, true)
	if err == nil {
		t.Fatal("trusted delta accepted an unchanged vector despite non-zero row additions/removals")
	}
}

func TestMergeJoinFrequencyHistogramReturnsExistingForEqualFrequencyMultiset(t *testing.T) {
	existing := []uint64{8, 5, 5, 2}
	removed := []uint64{5, 8}
	added := []uint64{8, 5}
	got := mergeJoinFrequencyHistogram(existing, removed, added)
	if len(got) != len(existing) {
		t.Fatalf("got %v, want existing histogram %v", got, existing)
	}
	for i := range existing {
		if got[i] != existing[i] {
			t.Fatalf("got %v, want %v", got, existing)
		}
	}
	if &got[0] != &existing[0] {
		t.Fatal("equal frequency multiset should reuse existing histogram storage")
	}
	if existing[0] != 8 || existing[1] != 5 {
		t.Fatalf("existing histogram mutated: %v", existing)
	}
}

func benchmarkJoinStatisticsDeltaFixture(vectorCount int) (TableJoinStatistics, TableJoinStatisticsDelta) {
	stats := TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "bench",
			Rows: 8,
			DistinctKeys: make(map[string]uint64, vectorCount),
			MaxKeyFrequency: make(map[string]uint64, vectorCount),
			KeyFrequencyHistogram: make(map[string][]uint64, vectorCount),
			KeyFrequencyByValue: make(map[string]map[string]uint64, vectorCount),
		},
		CompleteKeyVectors: make([][]string, vectorCount),
	}
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		RowsRemoved: 1,
		AddedKeyFrequencyByValue: make(map[string]map[string]uint64, vectorCount),
		RemovedKeyFrequencyByValue: make(map[string]map[string]uint64, vectorCount),
	}
	for i := 0; i < vectorCount; i++ {
		vector := []string{fmt.Sprintf("key_%04d", i)}
		key := joinOrderKeyName(vector)
		stats.CompleteKeyVectors[i] = vector
		stats.Relation.DistinctKeys[key] = 4
		stats.Relation.MaxKeyFrequency[key] = 2
		stats.Relation.KeyFrequencyHistogram[key] = []uint64{2, 2, 2, 2}
		stats.Relation.KeyFrequencyByValue[key] = map[string]uint64{
			"A": 2, "B": 2, "C": 2, "D": 2,
		}
		delta.AddedKeyFrequencyByValue[key] = map[string]uint64{}
		delta.RemovedKeyFrequencyByValue[key] = map[string]uint64{}
	}
	first := joinOrderKeyName(stats.CompleteKeyVectors[0])
	delta.AddedKeyFrequencyByValue[first] = map[string]uint64{"E": 1}
	delta.RemovedKeyFrequencyByValue[first] = map[string]uint64{"D": 1}
	return stats, delta
}

func BenchmarkApplyTableJoinStatisticsDeltaCopyStrategy(b *testing.B) {
	for _, vectorCount := range []int{16, 256, 2048} {
		current, delta := benchmarkJoinStatisticsDeltaFixture(vectorCount)
		b.Run(fmt.Sprintf("full-clone/%d-vectors", vectorCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := ApplyTableJoinStatisticsDelta(current, delta); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("copy-on-write/%d-vectors", vectorCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := applyTableJoinStatisticsDelta(current, delta, true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
