package runtime

import "testing"

func BenchmarkJoinStatisticsCatalogApplyDeltaAndPublish(b *testing.B) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		b.Fatal(err)
	}
	revision, err := catalog.Publish("events", 1, deltaFixture())
	if err != nil {
		b.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"A": 1},
			composite: {"tenant-A/account-1": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {},
			composite: {},
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var published bool
		revision, published, err = catalog.ApplyDeltaAndPublish("events", revision, uint64(i+2), delta)
		if err != nil {
			b.Fatal(err)
		}
		if !published {
			b.Fatal("delta publication unexpectedly lost its revision")
		}
	}
}

func TestJoinStatisticsCatalogDeltaPublicationKeepsReturnedSnapshotsDetached(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 1, deltaFixture())
	if err != nil {
		t.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1},
			composite: {"tenant-C/account-3": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {},
			composite: {},
		},
	}
	next, published, err := catalog.ApplyDeltaAndPublish("events", revision, 2, delta)
	if err != nil || !published {
		t.Fatalf("delta publish: revision=%d published=%v err=%v", next, published, err)
	}
	// Public reads remain detached even though the private publication path
	// takes ownership of the fresh result returned by delta application.
	snapshot, ok := catalog.GetByRevision("events", next)
	if !ok {
		t.Fatal("published revision missing")
	}
	snapshot.Statistics.Relation.KeyFrequencyByValue[key]["C"] = 999
	snapshot.Statistics.Relation.KeyFrequencyHistogram[key][0] = 999
	again, ok := catalog.GetByRevision("events", next)
	if !ok || again.Statistics.Relation.KeyFrequencyByValue[key]["C"] != 1 ||
		again.Statistics.Relation.KeyFrequencyHistogram[key][0] == 999 {
		t.Fatalf("public revision read leaked mutation into catalog: %+v", again)
	}
}
