package runtime

import ("fmt"; "math/rand"; "slices"; "testing")

func BenchmarkJoinStatisticsDeltaBatchVsSequential(b *testing.B) {
	deltas := make([]TableJoinStatisticsDelta, 16)
	for i := range deltas {
		token := string(rune('C' + i))
		deltas[i] = batchDeltaForTest(token)
	}
	initial := deltaFixture()

	b.Run("sequential-detached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			current := initial
			for _, delta := range deltas {
				var err error
				current, err = ApplyTableJoinStatisticsDelta(current, delta)
				if err != nil {
					b.Fatal(err)
				}
			}
			if current.Relation.Rows != initial.Relation.Rows+16 {
				b.Fatalf("unexpected row count: %d", current.Relation.Rows)
			}
		}
	})

	b.Run("catalog-ordered-batch", func(b *testing.B) {
		catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			revision, err := catalog.Publish("events", uint64(i*2+1), initial)
			if err != nil {
				b.Fatal(err)
			}
			_, published, err := catalog.ApplyDeltasAndPublish("events", revision, uint64(i*2+2), deltas)
			if err != nil {
				b.Fatal(err)
			}
			if !published {
				b.Fatal("batch publication unexpectedly lost its revision")
			}
		}
	})
}


func BenchmarkMergeJoinFrequencyHistogramCardinality(b *testing.B) {
	for _, size := range []int{256, 4096, 65536} {
		b.Run(fmt.Sprintf("buckets-%d", size), func(b *testing.B) {
			existing := make([]uint64, size)
			removed := make([]uint64, 0, size/8)
			added := make([]uint64, size/8)
			for i := range existing {
				// Descending frequencies with duplicates to model skewed joins.
				existing[i] = uint64(size-i) / 3 + 1
				if i%8 == 0 {
					removed = append(removed, existing[i])
				}
			}
			for i := range added {
				added[i] = uint64(size/2-i) / 3 + 1
			}
			// The merge helper sorts its inputs in place. They are already
			// descending, so benchmark iterations measure the merge path.
			b.ReportAllocs()
			b.SetBytes(int64(size * 8))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result := mergeJoinFrequencyHistogram(existing, removed, added)
				if len(result) != size {
					b.Fatalf("unexpected histogram length: got %d want %d", len(result), size)
				}
			}
		})
	}
}


func BenchmarkHistogramDeltaSortPreparation(b *testing.B) {
	for _, size := range []int{16, 256, 4096} {
		ordered := make([]uint64, size)
		for i := range ordered {
			ordered[i] = uint64(size - i)
		}
		unordered := append([]uint64(nil), ordered...)
		rand.New(rand.NewSource(int64(size))).Shuffle(len(unordered), func(i, j int) {
			unordered[i], unordered[j] = unordered[j], unordered[i]
		})

		b.Run(fmt.Sprintf("ordered/%d", size), func(b *testing.B) {
			values := make([]uint64, size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(values, ordered)
				if !isUint64Descending(values) {
					slices.SortFunc(values, compareUint64Descending)
				}
			}
		})
		b.Run(fmt.Sprintf("unordered/%d", size), func(b *testing.B) {
			values := make([]uint64, size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(values, unordered)
				if !isUint64Descending(values) {
					slices.SortFunc(values, compareUint64Descending)
				}
			}
		})
	}
}


// highCardinalityBatchFixture builds two complete frequency distributions
// with a large, stable base so the benchmark measures sparse updates against
// realistic retained catalog state rather than the tiny unit-test fixture.
func highCardinalityBatchFixture(cardinality int) TableJoinStatistics {
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	keyBuckets := make(map[string]uint64, cardinality)
	compositeBuckets := make(map[string]uint64, cardinality)
	histogram := make([]uint64, cardinality)
	for i := 0; i < cardinality; i++ {
		token := fmt.Sprintf("K%08d", i)
		keyBuckets[token] = 1
		compositeBuckets[compositeTokenForBatchTest(token)] = 1
		histogram[i] = 1
	}
	return TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "events", Rows: uint64(cardinality),
			DistinctKeys: map[string]uint64{key: uint64(cardinality), composite: uint64(cardinality)},
			MaxKeyFrequency: map[string]uint64{key: 1, composite: 1},
			KeyFrequencyHistogram: map[string][]uint64{key: histogram, composite: append([]uint64(nil), histogram...)},
			KeyFrequencyByValue: map[string]map[string]uint64{key: keyBuckets, composite: compositeBuckets},
		},
		CompleteKeyVectors: [][]string{{"key"}, {"tenant", "account"}},
	}
}

// BenchmarkJoinStatisticsDeltaBatchHighCardinality compares repeated detached
// public updates with the private batch workspace over the same sparse changes.
// It intentionally reports allocations rather than asserting an unmeasured
// speedup; run with -benchmem on a functioning Go runner.
func BenchmarkJoinStatisticsDeltaBatchHighCardinality(b *testing.B) {
	const cardinality = 10000
	initial := highCardinalityBatchFixture(cardinality)
	if err := ValidateTableJoinStatistics(initial); err != nil {
		b.Fatal(err)
	}
	for _, batchSize := range []int{1, 8, 32} {
		deltas := make([]TableJoinStatisticsDelta, batchSize)
		for i := range deltas {
			deltas[i] = batchDeltaForTest(fmt.Sprintf("new-%08d", i))
		}
		b.Run(fmt.Sprintf("batch-%d/sequential-detached", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				current := initial
				for _, delta := range deltas {
					var err error
					current, err = ApplyTableJoinStatisticsDelta(current, delta)
					if err != nil {
						b.Fatal(err)
					}
				}
				if current.Relation.Rows != uint64(cardinality+batchSize) {
					b.Fatalf("unexpected row count: %d", current.Relation.Rows)
				}
			}
		})
		b.Run(fmt.Sprintf("batch-%d/reused-workspace", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				current := initial
				workspace := &tableJoinStatisticsDeltaWorkspace{}
				var err error
				for _, delta := range deltas {
					current, err = applyTableJoinStatisticsDeltaWithWorkspace(current, delta, true, workspace)
					if err != nil {
						b.Fatal(err)
					}
				}
				if current.Relation.Rows != uint64(cardinality+batchSize) {
					b.Fatalf("unexpected row count: %d", current.Relation.Rows)
				}
			}
		})
	}
}


// BenchmarkJoinHistogramPendingEventCompression compares retaining every
// frequency event with online multiplicity compression. The benchmark is
// allocation-reporting only; execute it on a functioning Go runner before
// drawing performance conclusions.
func BenchmarkJoinHistogramPendingEventCompression(b *testing.B) {
	for _, eventCount := range []int{128, 2048, 16384} {
		for _, cardinality := range []int{1, 8, 128} {
			frequencies := make([]uint64, eventCount)
			for i := range frequencies {
				frequencies[i] = uint64(i%cardinality + 1)
			}
			b.Run(fmt.Sprintf("events-%d/unique-%d/append", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					removed := make([]uint64, 0, eventCount)
					added := make([]uint64, 0, eventCount)
					for j, frequency := range frequencies {
						if j%2 == 0 {
							removed = append(removed, frequency)
						} else {
							added = append(added, frequency)
						}
					}
					if len(removed)+len(added) != eventCount {
						b.Fatal("event count mismatch")
					}
				}
			})
			b.Run(fmt.Sprintf("events-%d/unique-%d/compressed", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					removed := make(map[uint64]uint64, cardinality)
					added := make(map[uint64]uint64, cardinality)
					for j, frequency := range frequencies {
						var err error
						if j%2 == 0 {
							err = recordJoinHistogramFrequencyEvent(removed, added, frequency)
						} else {
							err = recordJoinHistogramFrequencyEvent(added, removed, frequency)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
					if len(removed)+len(added) > cardinality {
						b.Fatal("compressed event cardinality exceeded input range")
					}
				}
			})
		}
	}
}


// BenchmarkJoinHistogramEventExpansion compares geometric append growth with
// the exact-capacity expansion used by batch finalization.
func BenchmarkJoinHistogramEventExpansion(b *testing.B) {
	for _, eventCount := range []int{128, 2048, 16384} {
		for _, cardinality := range []int{8, 128} {
			counts := make(map[uint64]uint64, cardinality)
			for i := 0; i < eventCount; i++ {
				counts[uint64(i%cardinality+1)]++
			}
			b.Run(fmt.Sprintf("events-%d/unique-%d/append-growth", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var values []uint64
					for frequency, count := range counts {
						for j := uint64(0); j < count; j++ {
							values = append(values, frequency)
						}
					}
					if len(values) != eventCount { b.Fatalf("expanded %d events, want %d", len(values), eventCount) }
				}
			})
			b.Run(fmt.Sprintf("events-%d/unique-%d/exact-capacity", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					values, err := expandJoinHistogramFrequencyCounts(counts)
					if err != nil { b.Fatal(err) }
					if len(values) != eventCount || cap(values) != eventCount {
						b.Fatalf("expanded len/cap = %d/%d, want %d/%d", len(values), cap(values), eventCount, eventCount)
					}
				}
			})
		}
	}
}


// BenchmarkJoinHistogramCompactCountMergeNoop isolates the unchanged-histogram
// path used when a batch has no net frequency events.
func BenchmarkJoinHistogramCompactCountMergeNoop(b *testing.B) {
	for _, size := range []int{0, 1, 128, 4096} {
		existing := make([]uint64, size)
		for i := range existing {
			existing[i] = uint64(size - i)
		}
		b.Run(fmt.Sprintf("buckets-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := mergeJoinFrequencyHistogramCounts(existing, nil, nil)
				if err != nil {
					b.Fatal(err)
				}
				if len(result) != size {
					b.Fatalf("result length = %d, want %d", len(result), size)
				}
			}
		})
	}
}

// BenchmarkJoinHistogramCompactCountMergeFullyCanceled measures batches whose
// removed and added frequency multiplicities cancel exactly.
func BenchmarkJoinHistogramCompactCountMergeFullyCanceled(b *testing.B) {
	for _, cardinality := range []int{1, 8, 128, 1024} {
		existing := make([]uint64, cardinality*4)
		removed := make(map[uint64]uint64, cardinality)
		added := make(map[uint64]uint64, cardinality)
		for i := range existing {
			frequency := uint64(cardinality - i%cardinality)
			existing[i] = frequency
			removed[frequency]++
			added[frequency]++
		}
		b.Run(fmt.Sprintf("unique-frequencies-%d", cardinality), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
				if err != nil {
					b.Fatal(err)
				}
				if len(result) != len(existing) {
					b.Fatalf("result length = %d, want %d", len(result), len(existing))
				}
			}
		})
	}
}

// BenchmarkJoinHistogramCompactCountMerge compares direct multiplicity-map
// merging with expansion into per-event slices followed by the legacy merge.
func BenchmarkJoinHistogramCompactCountMerge(b *testing.B) {
	for _, eventCount := range []int{128, 2048, 16384} {
		for _, cardinality := range []int{8, 128} {
			existing := make([]uint64, eventCount)
			removed := make(map[uint64]uint64, cardinality)
			added := make(map[uint64]uint64, cardinality)
			for i := range existing {
				existing[i] = uint64(i%cardinality + 1)
			}
			slices.SortFunc(existing, compareUint64Descending)
			for i := 0; i < eventCount/2; i++ { removed[existing[i]]++ }
			for i := 0; i < eventCount/2; i++ { added[uint64((i*3)%cardinality+1)]++ }
			b.Run(fmt.Sprintf("events-%d/unique-%d/expanded", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					removedEvents, err := expandJoinHistogramFrequencyCounts(removed)
					if err != nil { b.Fatal(err) }
					addedEvents, err := expandJoinHistogramFrequencyCounts(added)
					if err != nil { b.Fatal(err) }
					result := mergeJoinFrequencyHistogram(existing, removedEvents, addedEvents)
					if len(result) != eventCount { b.Fatalf("result length = %d, want %d", len(result), eventCount) }
				}
			})
			b.Run(fmt.Sprintf("events-%d/unique-%d/compact", eventCount, cardinality), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					result, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
					if err != nil { b.Fatal(err) }
					if len(result) != eventCount { b.Fatalf("result length = %d, want %d", len(result), eventCount) }
				}
			})
		}
	}
}


// BenchmarkJoinHistogramFinalizeEmptyPendingEvents measures the finalization
// path after all pending frequency events have canceled online.
func BenchmarkJoinHistogramFinalizeEmptyPendingEvents(b *testing.B) {
	for _, cardinality := range []int{1, 8, 128, 1024} {
		statistics := TableJoinStatistics{
			Relation: JoinOrderRelation{
				Rows: uint64(cardinality),
				KeyFrequencyHistogram: make(map[string][]uint64, cardinality),
				MaxKeyFrequency: make(map[string]uint64, cardinality),
			},
		}
		removed := make(map[string]map[uint64]uint64, cardinality)
		added := make(map[string]map[uint64]uint64, cardinality)
		for i := 0; i < cardinality; i++ {
			key := fmt.Sprintf("key-%d", i)
			statistics.Relation.KeyFrequencyHistogram[key] = []uint64{1}
			statistics.Relation.MaxKeyFrequency[key] = 1
			removed[key] = map[uint64]uint64{}
			added[key] = map[uint64]uint64{}
		}
		workspace := &tableJoinStatisticsDeltaWorkspace{
			deferHistograms: true,
			pendingRemovedHistogramCounts: removed,
			pendingAddedHistogramCounts: added,
		}
		b.Run(fmt.Sprintf("vectors-%d", cardinality), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := finalizeTableJoinStatisticsDeltaWorkspaceHistograms(&statistics, workspace); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


// BenchmarkApplyTableJoinStatisticsDeltaNoop measures the public detached
// no-op path across increasing complete-key-vector counts.
func BenchmarkApplyTableJoinStatisticsDeltaNoop(b *testing.B) {
	for _, vectorCount := range []int{1, 8, 64} {
		vectors := make([][]string, vectorCount)
		added := make(map[string]map[string]uint64, vectorCount)
		removed := make(map[string]map[string]uint64, vectorCount)
		stats := TableJoinStatistics{
			Relation: JoinOrderRelation{
				Name: "noop-benchmark", Rows: 1,
				DistinctKeys: make(map[string]uint64, vectorCount),
				MaxKeyFrequency: make(map[string]uint64, vectorCount),
				KeyFrequencyHistogram: make(map[string][]uint64, vectorCount),
				KeyFrequencyByValue: make(map[string]map[string]uint64, vectorCount),
			},
		}
		for i := 0; i < vectorCount; i++ {
			vector := []string{fmt.Sprintf("key-%d", i)}
			vectors[i] = vector
			key := joinOrderKeyName(vector)
			added[key] = map[string]uint64{}
			removed[key] = map[string]uint64{}
			stats.Relation.DistinctKeys[key] = 1
			stats.Relation.MaxKeyFrequency[key] = 1
			stats.Relation.KeyFrequencyHistogram[key] = []uint64{1}
			stats.Relation.KeyFrequencyByValue[key] = map[string]uint64{"value": 1}
		}
		stats.CompleteKeyVectors = vectors
		delta := TableJoinStatisticsDelta{
			AddedKeyFrequencyByValue: added,
			RemovedKeyFrequencyByValue: removed,
		}
		if err := ValidateTableJoinStatistics(stats); err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("vectors-%d", vectorCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := ApplyTableJoinStatisticsDelta(stats, delta)
				if err != nil {
					b.Fatal(err)
				}
				if result.Relation.Rows != stats.Relation.Rows {
					b.Fatalf("rows = %d, want %d", result.Relation.Rows, stats.Relation.Rows)
				}
			}
		})
	}
}

