package runtime

import "testing"

func TestJoinStatisticsCatalogGetRelationReturnsDetachedRelationOnly(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	statistics := catalogFixtureStatistics("orders", "A", 7)
	// Make the unused portion deliberately nontrivial: GetRelation must not
	// need to copy these vectors merely to return the optimizer relation.
	statistics.CompleteKeyVectors = make([][]string, 128)
	for i := range statistics.CompleteKeyVectors {
		statistics.CompleteKeyVectors[i] = []string{"customer_id", "region_id", "partition_id"}
	}
	if _, err := catalog.Publish("orders", 3, statistics); err != nil {
		t.Fatal(err)
	}

	relation, ok := catalog.GetRelation("orders", 3)
	if !ok {
		t.Fatal("expected matching relation")
	}
	key := joinOrderKeyName([]string{"key"})
	relation.DistinctKeys[key] = 999
	relation.MaxKeyFrequency[key] = 999
	relation.KeyFrequencyHistogram[key][0] = 999
	relation.KeyFrequencyByValue[key]["A"] = 999

	again, ok := catalog.GetRelation("orders", 3)
	if !ok {
		t.Fatal("expected relation after detached mutation")
	}
	if again.DistinctKeys[key] != 1 || again.MaxKeyFrequency[key] != 7 ||
		again.KeyFrequencyHistogram[key][0] != 7 ||
		again.KeyFrequencyByValue[key]["A"] != 7 {
		t.Fatalf("GetRelation leaked mutable catalog state: %+v", again)
	}
	if snapshot, ok := catalog.Get("orders", 3); !ok || len(snapshot.Statistics.CompleteKeyVectors) != 128 {
		t.Fatal("relation lookup damaged complete key vectors")
	}
	if _, ok := catalog.GetRelation("orders", 4); ok {
		t.Fatal("wrong source version should be a miss")
	}
}

func BenchmarkJoinStatisticsCatalogGetRelation(b *testing.B) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		b.Fatal(err)
	}
	statistics := catalogFixtureStatistics("orders", "A", 7)
	statistics.CompleteKeyVectors = make([][]string, 512)
	for i := range statistics.CompleteKeyVectors {
		statistics.CompleteKeyVectors[i] = []string{"customer_id", "region_id", "partition_id"}
	}
	if _, err := catalog.Publish("orders", 3, statistics); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := catalog.GetRelation("orders", 3); !ok {
			b.Fatal("published relation missing")
		}
	}
}
