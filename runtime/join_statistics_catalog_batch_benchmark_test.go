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
