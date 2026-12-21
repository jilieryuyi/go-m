package runtime

import (
	"strconv"
	"testing"
)

func catalogFixtureWithCompleteVectors(name string, count int) TableJoinStatistics {
	statistics := catalogFixtureStatistics(name, "A", 7)
	statistics.CompleteKeyVectors = make([][]string, count)
	statistics.Relation.DistinctKeys = make(map[string]uint64, count)
	statistics.Relation.MaxKeyFrequency = make(map[string]uint64, count)
	statistics.Relation.KeyFrequencyHistogram = make(map[string][]uint64, count)
	statistics.Relation.KeyFrequencyByValue = make(map[string]map[string]uint64, count)
	for i := range statistics.CompleteKeyVectors {
		column := "key"
		if i > 0 {
			column = "customer_id_" + strconv.Itoa(i)
		}
		key := joinOrderKeyName([]string{column})
		statistics.CompleteKeyVectors[i] = []string{column}
		statistics.Relation.DistinctKeys[key] = 1
		statistics.Relation.MaxKeyFrequency[key] = 7
		statistics.Relation.KeyFrequencyHistogram[key] = []uint64{7}
		statistics.Relation.KeyFrequencyByValue[key] = map[string]uint64{"A": 7}
	}
	return statistics
}

func TestJoinStatisticsCatalogGetRelationReturnsDetachedRelationOnly(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the unused portion deliberately nontrivial but valid: every complete
	// key vector must have a matching exact frequency distribution at Publish.
	statistics := catalogFixtureWithCompleteVectors("orders", 128)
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
	statistics := catalogFixtureWithCompleteVectors("orders", 512)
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
