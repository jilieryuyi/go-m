package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func TestJoinStatisticsCatalogBatchRandomizedAgainstFullRebuild(t *testing.T) {
	const seed int64 = 1506
	rng := rand.New(rand.NewSource(seed))
	vectors := [][]string{{"key"}, {"tenant", "account"}, {"region", "product", "channel"}}
	vectorNames := make([]string, len(vectors))
	for i, vector := range vectors {
		vectorNames[i] = joinOrderKeyName(vector)
	}
	type row map[string]string
	newRow := func() row {
		result := make(row, len(vectorNames))
		for i, name := range vectorNames {
			result[name] = fmt.Sprintf("v%d-%d", i, rng.Intn(9))
		}
		return result
	}
	build := func(rows []row) TableJoinStatistics {
		stats := TableJoinStatistics{
			Relation: JoinOrderRelation{
				Name: "batch-randomized", Rows: uint64(len(rows)),
				DistinctKeys: make(map[string]uint64, len(vectors)),
				MaxKeyFrequency: make(map[string]uint64, len(vectors)),
				KeyFrequencyHistogram: make(map[string][]uint64, len(vectors)),
				KeyFrequencyByValue: make(map[string]map[string]uint64, len(vectors)),
			},
			CompleteKeyVectors: make([][]string, len(vectors)),
		}
		for i, vector := range vectors {
			stats.CompleteKeyVectors[i] = append([]string(nil), vector...)
			counts := make(map[string]uint64)
			for _, item := range rows { counts[item[vectorNames[i]]]++ }
			histogram := make([]uint64, 0, len(counts))
			for _, count := range counts { histogram = append(histogram, count) }
			sort.Slice(histogram, func(a, b int) bool { return histogram[a] > histogram[b] })
			var maximum uint64
			if len(histogram) > 0 { maximum = histogram[0] }
			name := vectorNames[i]
			stats.Relation.KeyFrequencyByValue[name] = counts
			stats.Relation.DistinctKeys[name] = uint64(len(counts))
			stats.Relation.MaxKeyFrequency[name] = maximum
			stats.Relation.KeyFrequencyHistogram[name] = histogram
		}
		return stats
	}
	makeDelta := func(added, removed []row) TableJoinStatisticsDelta {
		delta := TableJoinStatisticsDelta{
			RowsAdded: uint64(len(added)), RowsRemoved: uint64(len(removed)),
			AddedKeyFrequencyByValue: make(map[string]map[string]uint64, len(vectors)),
			RemovedKeyFrequencyByValue: make(map[string]map[string]uint64, len(vectors)),
		}
		for _, name := range vectorNames {
			delta.AddedKeyFrequencyByValue[name] = make(map[string]uint64)
			delta.RemovedKeyFrequencyByValue[name] = make(map[string]uint64)
			for _, item := range added { delta.AddedKeyFrequencyByValue[name][item[name]]++ }
			for _, item := range removed { delta.RemovedKeyFrequencyByValue[name][item[name]]++ }
		}
		return delta
	}

	for scenario := 0; scenario < 40; scenario++ {
		rows := make([]row, 3+rng.Intn(24))
		for i := range rows {
			rows[i] = row{
				vectorNames[0]: []string{"A", "A", "B"}[i%3],
				vectorNames[1]: []string{"tenant-A/account-1", "tenant-A/account-1", "tenant-B/account-2"}[i%3],
				vectorNames[2]: fmt.Sprintf("region-%d/product-%d/channel-%d", i%2, i%4, i%3),
			}
		}
		initial := build(rows)
		if err := ValidateTableJoinStatistics(initial); err != nil {
			t.Fatalf("seed=%d scenario=%d initial invalid: %v", seed, scenario, err)
		}
		deltas := make([]TableJoinStatisticsDelta, 0, 64)
		for step := 0; step < 64; step++ {
			removeCount := 0
			if len(rows) > 0 { removeCount = rng.Intn(min(len(rows), 3)+1) }
			permutation := rng.Perm(len(rows))
			removed := make([]row, removeCount)
			removedSet := make(map[int]struct{}, removeCount)
			for i := 0; i < removeCount; i++ {
				index := permutation[i]
				removedSet[index] = struct{}{}
				removed[i] = rows[index]
			}
			added := make([]row, rng.Intn(4))
			for i := range added { added[i] = newRow() }
			deltas = append(deltas, makeDelta(added, removed))
			nextRows := make([]row, 0, len(rows)-removeCount+len(added))
			for i, item := range rows {
				if _, remove := removedSet[i]; !remove { nextRows = append(nextRows, item) }
			}
			nextRows = append(nextRows, added...)
			rows = nextRows
		}

		expected := initial
		for i, delta := range deltas {
			var err error
			expected, err = ApplyTableJoinStatisticsDelta(expected, delta)
			if err != nil { t.Fatalf("seed=%d scenario=%d sequential delta=%d: %v", seed, scenario, i, err) }
		}
		want := build(rows)
		if !reflect.DeepEqual(expected, want) {
			t.Fatalf("seed=%d scenario=%d sequential oracle differs from row rebuild", seed, scenario)
		}

		catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
		if err != nil { t.Fatal(err) }
		revision, err := catalog.Publish("batch", uint64(scenario+1), initial)
		if err != nil { t.Fatal(err) }
		baseSnapshot, ok := catalog.snapshotByRevision("batch", revision)
		if !ok { t.Fatalf("seed=%d scenario=%d base snapshot missing before batch", seed, scenario) }
		nextRevision, published, err := catalog.ApplyDeltasAndPublish("batch", revision, uint64(scenario+2), deltas)
		if err != nil { t.Fatalf("seed=%d scenario=%d batch apply: %v", seed, scenario, err) }
		if !published { t.Fatalf("seed=%d scenario=%d batch lost CAS", seed, scenario) }
		actual, ok := catalog.GetByRevision("batch", nextRevision)
		if !ok { t.Fatalf("seed=%d scenario=%d published snapshot missing", seed, scenario) }
		if !reflect.DeepEqual(actual.Statistics, want) {
			t.Fatalf("seed=%d scenario=%d catalog batch differs from full rebuild", seed, scenario)
		}
		if err := ValidateTableJoinStatistics(actual.Statistics); err != nil {
			t.Fatalf("seed=%d scenario=%d batch snapshot invalid: %v", seed, scenario, err)
		}
		if !reflect.DeepEqual(baseSnapshot.Statistics, initial) {
			t.Fatalf("seed=%d scenario=%d batch mutated the retained base snapshot", seed, scenario)
		}
	}
}
