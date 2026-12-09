package runtime

import "testing"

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
