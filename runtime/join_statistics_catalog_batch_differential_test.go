package runtime

import (
	"math/rand"
	"reflect"
	"testing"
)

func compositeTokenForBatchTest(token string) string {
	switch token {
	case "A":
		return "tenant-A/account-1"
	case "B":
		return "tenant-B/account-2"
	default:
		return "tenant-" + token + "/account-" + token
	}
}

func deltaForTokenChangesForTest(added, removed map[string]uint64) TableJoinStatisticsDelta {
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	copyCounts := func(source map[string]uint64) map[string]uint64 {
		result := make(map[string]uint64, len(source))
		for token, count := range source {
			result[token] = count
		}
		return result
	}
	addedComposite := make(map[string]uint64, len(added))
	for token, count := range added {
		addedComposite[compositeTokenForBatchTest(token)] = count
	}
	removedComposite := make(map[string]uint64, len(removed))
	for token, count := range removed {
		removedComposite[compositeTokenForBatchTest(token)] = count
	}
	var rowsAdded, rowsRemoved uint64
	for _, count := range added { rowsAdded += count }
	for _, count := range removed { rowsRemoved += count }
	return TableJoinStatisticsDelta{
		RowsAdded: rowsAdded,
		RowsRemoved: rowsRemoved,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: copyCounts(added), composite: addedComposite,
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: copyCounts(removed), composite: removedComposite,
		},
	}
}

func TestJoinStatisticsCatalogApplyDeltasAndPublishDeterministicDifferentialBatches(t *testing.T) {
	const firstSeed = 1483
	const seedCount = 32
	const batchSize = 96
	for seed := firstSeed; seed < firstSeed+seedCount; seed++ {
		t.Run(itoaJoinDeltaBenchmark(seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(seed)))
			tokens := []string{"A", "B", "C", "D", "E", "F", "G", "H"}
			rows := []string{"A", "A", "B"}
			deltas := make([]TableJoinStatisticsDelta, 0, batchSize)

			for step := 0; step < batchSize; step++ {
				// Include no-op deltas between mutations to verify that they
				// neither initialize nor corrupt the reusable batch workspace.
				if rng.Intn(10) == 0 {
					deltas = append(deltas, deltaForTokenChangesForTest(nil, nil))
					continue
				}
				addedToken := tokens[rng.Intn(len(tokens))]
				added := map[string]uint64{addedToken: 1}
				removed := map[string]uint64{}
				if len(rows) > 0 && rng.Intn(4) != 0 {
					index := rng.Intn(len(rows))
					removed[rows[index]] = 1
					rows[index] = rows[len(rows)-1]
					rows = rows[:len(rows)-1]
				}
				rows = append(rows, addedToken)
				deltas = append(deltas, deltaForTokenChangesForTest(added, removed))
			}

			initial := deltaFixture()
			expected := initial
			for index, delta := range deltas {
				var err error
				expected, err = ApplyTableJoinStatisticsDelta(expected, delta)
				if err != nil {
					t.Fatalf("seed %d: sequential delta %d failed: %v", seed, index, err)
				}
			}

			catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			revision, err := catalog.Publish("events", uint64(seed-1), initial)
			if err != nil {
				t.Fatal(err)
			}
			next, published, err := catalog.ApplyDeltasAndPublish("events", revision, uint64(seed), deltas)
			if err != nil {
				t.Fatalf("seed %d: batch publication failed: %v", seed, err)
			}
			if !published {
				t.Fatal("generated batch lost its expected-revision publication")
			}
			actual, ok := catalog.GetByRevision("events", next)
			if !ok {
				t.Fatal("generated batch snapshot is missing")
			}
			if !reflect.DeepEqual(actual.Statistics, expected) {
				t.Fatalf("seed %d: batch result differs from sequential reference", seed)
			}
			if err := ValidateTableJoinStatistics(actual.Statistics); err != nil {
				t.Fatalf("seed %d: batch result failed full validation: %v", seed, err)
			}
			if actual.Statistics.Relation.Rows != uint64(len(rows)) {
				t.Fatalf("seed %d: final rows = %d, generated source has %d", seed, actual.Statistics.Relation.Rows, len(rows))
			}
		})
	}
}
