package runtime

import (
	"reflect"
	"testing"
)

func batchDeltaForTest(tokens ...string) TableJoinStatisticsDelta {
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	added := map[string]map[string]uint64{
		key: {},
		composite: {},
	}
	for _, token := range tokens {
		added[key][token]++
		added[composite]["tenant-"+token+"/account-"+token]++
	}
	return TableJoinStatisticsDelta{
		RowsAdded: uint64(len(tokens)),
		AddedKeyFrequencyByValue: added,
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {},
			composite: {},
		},
	}
}

func TestJoinStatisticsCatalogApplyDeltasAndPublishMatchesSequentialApplication(t *testing.T) {
	initial := deltaFixture()
	deltas := []TableJoinStatisticsDelta{
		batchDeltaForTest("C"),
		batchDeltaForTest("D", "D"),
		batchDeltaForTest("E"),
	}
	expected := initial
	for i, delta := range deltas {
		var err error
		expected, err = ApplyTableJoinStatisticsDelta(expected, delta)
		if err != nil {
			t.Fatalf("apply expected delta %d: %v", i, err)
		}
	}

	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 40, initial)
	if err != nil {
		t.Fatal(err)
	}
	next, published, err := catalog.ApplyDeltasAndPublish("events", revision, 41, deltas)
	if err != nil {
		t.Fatal(err)
	}
	if !published || next <= revision {
		t.Fatalf("batch publication failed: revision=%d published=%v", next, published)
	}
	got, ok := catalog.GetByRevision("events", next)
	if !ok {
		t.Fatal("published batch snapshot missing")
	}
	if got.SourceVersion != 41 || !reflect.DeepEqual(got.Statistics, expected) {
		t.Fatalf("batch result differs from sequential application:\ngot=%+v\nwant=%+v", got, expected)
	}
	if err := ValidateTableJoinStatistics(got.Statistics); err != nil {
		t.Fatalf("published batch statistics invalid: %v", err)
	}
}

func TestJoinStatisticsCatalogApplyDeltasAndPublishIsAtomicOnInvalidBatch(t *testing.T) {
	initial := deltaFixture()
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 50, initial)
	if err != nil {
		t.Fatal(err)
	}
	valid := batchDeltaForTest("C")
	invalid := batchDeltaForTest("D")
	invalid.RowsAdded++ // Deliberately disagree with every complete vector's exact total.

	if _, published, err := catalog.ApplyDeltasAndPublish("events", revision, 51, []TableJoinStatisticsDelta{valid, invalid}); err == nil || published {
		t.Fatalf("invalid batch should abort: published=%v err=%v", published, err)
	}
	current, ok := catalog.GetByRevision("events", revision)
	if !ok || current.SourceVersion != 50 || !reflect.DeepEqual(current.Statistics, initial) {
		t.Fatalf("failed batch mutated catalog: %+v", current)
	}
}

func TestJoinStatisticsCatalogApplyDeltasAndPublishRejectsEmptyAndStaleBatches(t *testing.T) {
	initial := deltaFixture()
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 60, initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, published, err := catalog.ApplyDeltasAndPublish("events", revision, 61, nil); err == nil || published {
		t.Fatalf("empty batch should be rejected: published=%v err=%v", published, err)
	}
	if _, published, err := catalog.ApplyDeltasAndPublish("events", revision-1, 61, []TableJoinStatisticsDelta{batchDeltaForTest("C")}); err != nil || published {
		t.Fatalf("stale batch should lose CAS cleanly: published=%v err=%v", published, err)
	}
	if _, published, err := catalog.ApplyDeltasAndPublish("events", revision, 60, []TableJoinStatisticsDelta{batchDeltaForTest("C")}); err == nil || published {
		t.Fatalf("non-increasing source version should be rejected: published=%v err=%v", published, err)
	}
}
