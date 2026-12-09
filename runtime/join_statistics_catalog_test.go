package runtime

import (
	"fmt"
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func catalogFixtureStatistics(name string, value string, frequency uint64) TableJoinStatistics {
	key := joinOrderKeyName([]string{"key"})
	return TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: name,
			Rows: frequency,
			DistinctKeys: map[string]uint64{key: 1},
			MaxKeyFrequency: map[string]uint64{key: frequency},
			KeyFrequencyHistogram: map[string][]uint64{key: {frequency}},
			KeyFrequencyByValue: map[string]map[string]uint64{key: {value: frequency}},
		},
		CompleteKeyVectors: [][]string{{"key"}},
	}
}

func TestJoinStatisticsCatalogRequiresPositiveBudgets(t *testing.T) {
	for _, tc := range []struct{ entries int; bytes int64 }{{0, 1000}, {1, 0}, {-1, 1000}, {1, -1}} {
		if _, err := NewJoinStatisticsCatalog(tc.entries, tc.bytes); err == nil {
			t.Fatalf("invalid catalog budget accepted: %+v", tc)
		}
	}
}

func TestJoinStatisticsCatalogPublishesVersionedDetachedSnapshots(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	source := catalogFixtureStatistics("orders", "A", 3)
	revision, err := catalog.Publish("orders", 7, source)
	if err != nil { t.Fatal(err) }
	if revision == 0 { t.Fatal("revision must be non-zero") }

	// Mutating caller-owned input after Publish must not mutate catalog state.
	key := joinOrderKeyName([]string{"key"})
	source.Relation.KeyFrequencyByValue[key]["A"] = 99
	source.Relation.KeyFrequencyHistogram[key][0] = 99
	source.CompleteKeyVectors[0][0] = "changed"

	snapshot, ok := catalog.Get("orders", 7)
	if !ok { t.Fatal("matching source version should hit") }
	if snapshot.Revision != revision || snapshot.Statistics.Relation.KeyFrequencyByValue[key]["A"] != 3 ||
		snapshot.Statistics.Relation.KeyFrequencyHistogram[key][0] != 3 ||
		snapshot.Statistics.CompleteKeyVectors[0][0] != "key" {
		t.Fatalf("published snapshot was not detached: %+v", snapshot)
	}
	// Mutating a returned snapshot must not mutate the catalog either.
	snapshot.Statistics.Relation.KeyFrequencyByValue[key]["A"] = 100
	again, ok := catalog.Get("orders", 7)
	if !ok || again.Statistics.Relation.KeyFrequencyByValue[key]["A"] != 3 {
		t.Fatalf("Get did not return a detached snapshot: %+v", again)
	}
	if _, ok := catalog.Get("orders", 8); ok {
		t.Fatal("stale source version must be a cache miss")
	}
}

func TestJoinStatisticsCatalogReplacementAndConditionalInvalidation(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(3, 1<<20)
	if err != nil { t.Fatal(err) }
	first, err := catalog.Publish("orders", 1, catalogFixtureStatistics("orders", "A", 2))
	if err != nil { t.Fatal(err) }
	second, err := catalog.Publish("orders", 2, catalogFixtureStatistics("orders", "B", 4))
	if err != nil { t.Fatal(err) }
	if second <= first { t.Fatalf("revision did not advance: %d -> %d", first, second) }
	if catalog.Invalidate("orders", 1) {
		t.Fatal("delayed invalidation for old version removed newer snapshot")
	}
	if _, ok := catalog.Get("orders", 2); !ok {
		t.Fatal("new version disappeared after stale invalidation")
	}
	if !catalog.Invalidate("orders", 2) {
		t.Fatal("matching version should invalidate")
	}
	if _, ok := catalog.Get("orders", 2); ok {
		t.Fatal("invalidated snapshot remained visible")
	}
}

func TestJoinStatisticsCatalogEvictsOldestAndEnforcesBudgets(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	if _, err := catalog.Publish("a", 1, catalogFixtureStatistics("a", "A", 1)); err != nil { t.Fatal(err) }
	if _, err := catalog.Publish("b", 1, catalogFixtureStatistics("b", "B", 1)); err != nil { t.Fatal(err) }
	if _, ok := catalog.Get("a", 1); !ok { t.Fatal("expected first snapshot") }
	if _, err := catalog.Publish("c", 1, catalogFixtureStatistics("c", "C", 1)); err != nil { t.Fatal(err) }
	if _, ok := catalog.Get("a", 1); ok { t.Fatal("oldest snapshot should be evicted") }
	if _, ok := catalog.Get("b", 1); !ok { t.Fatal("newer snapshot should remain") }
	if got := catalog.SortedNames(); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("unexpected sorted catalog names: %v", got)
	}

	usage := catalog.Usage()
	if usage.Entries != 2 || usage.RetainedBytes <= 0 || usage.RetainedBytes > usage.MaxBytes {
		t.Fatalf("catalog usage outside budget: %+v", usage)
	}
	before := catalog.Usage()
	if _, err := catalog.Publish("oversized", 1, catalogFixtureStatistics("oversized", string(make([]byte, 2<<20)), 1)); err == nil {
		t.Fatal("oversized snapshot unexpectedly published")
	}
	after := catalog.Usage()
	if before != after {
		t.Fatalf("rejected publication changed catalog: before=%+v after=%+v", before, after)
	}
}

func TestJoinStatisticsCatalogConcurrentPublishGetAndInvalidate(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(8, 1<<20)
	if err != nil { t.Fatal(err) }
	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			name := string(rune('a' + worker))
			for version := uint64(1); version <= 50; version++ {
				if _, err := catalog.Publish(name, version, catalogFixtureStatistics(name, name, version)); err != nil {
					t.Errorf("Publish: %v", err)
					return
				}
				catalog.Get(name, version)
				catalog.Invalidate(name, version-1)
			}
		}(worker)
	}
	workers.Wait()
	usage := catalog.Usage()
	if usage.Entries > usage.MaxEntries || usage.RetainedBytes > usage.MaxBytes {
		t.Fatalf("concurrent catalog exceeded capacity: %+v", usage)
	}
}

func TestJoinStatisticsCatalogRemoveAndNilReceiver(t *testing.T) {
	var nilCatalog *JoinStatisticsCatalog
	if _, ok := nilCatalog.Get("x", 1); ok || nilCatalog.Remove("x") || nilCatalog.Invalidate("x", 1) {
		t.Fatal("nil catalog receiver should be a safe miss")
	}
	catalog, err := NewJoinStatisticsCatalog(1, 1<<20)
	if err != nil { t.Fatal(err) }
	if catalog.Remove("missing") { t.Fatal("removed nonexistent entry") }
	if _, err := catalog.Publish("x", 1, catalogFixtureStatistics("x", "X", 1)); err != nil { t.Fatal(err) }
	if !catalog.Remove("x") || catalog.Usage().RetainedBytes != 0 {
		t.Fatalf("Remove did not release retained estimate: %+v", catalog.Usage())
	}
}


func TestCollectAndPublishTableJoinStatisticsFeedsOptimizer(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	if _, err := CollectAndPublishTableJoinStatistics(catalog, "left", 11, left, "left", [][]string{{"key"}}, NewEvaluationContext()); err != nil { t.Fatal(err) }
	if _, err := CollectAndPublishTableJoinStatistics(catalog, "right", 22, right, "right", [][]string{{"key"}}, NewEvaluationContext()); err != nil { t.Fatal(err) }
	leftRelation, ok := catalog.GetRelation("left", 11)
	if !ok { t.Fatal("left relation snapshot missing") }
	rightRelation, ok := catalog.GetRelation("right", 22)
	if !ok { t.Fatal("right relation snapshot missing") }
	plan, err := OptimizeInnerJoinOrder([]JoinOrderRelation{leftRelation, rightRelation}, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "key", RightKey: "key",
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 7 || plan.UsedHeuristic {
		t.Fatalf("catalog statistics should preserve exact estimates: %+v", plan)
	}
}

func TestCollectAndPublishFailureDoesNotReplaceExistingSnapshot(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	original := catalogFixtureStatistics("stable", "A", 2)
	if _, err := catalog.Publish("stable", 1, original); err != nil { t.Fatal(err) }
	if _, err := CollectAndPublishTableJoinStatistics(catalog, "stable", 2, nil, "stable", [][]string{{"key"}}, NewEvaluationContext()); err == nil {
		t.Fatal("nil table should fail collection")
	}
	snapshot, ok := catalog.Get("stable", 1)
	if !ok || snapshot.Statistics.Relation.KeyFrequencyByValue[joinOrderKeyName([]string{"key"})]["A"] != 2 {
		t.Fatalf("failed collection replaced existing snapshot: %+v", snapshot)
	}
}


func TestJoinStatisticsCatalogEvictsByEstimatedByteBudget(t *testing.T) {
	probe, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	if _, err := probe.Publish("a", 1, catalogFixtureStatistics("a", "A", 1)); err != nil { t.Fatal(err) }
	oneSnapshotBytes := probe.Usage().RetainedBytes
	if oneSnapshotBytes <= 0 { t.Fatalf("invalid snapshot estimate: %d", oneSnapshotBytes) }

	catalog, err := NewJoinStatisticsCatalog(10, oneSnapshotBytes)
	if err != nil { t.Fatal(err) }
	if _, err := catalog.Publish("a", 1, catalogFixtureStatistics("a", "A", 1)); err != nil { t.Fatal(err) }
	if _, err := catalog.Publish("b", 1, catalogFixtureStatistics("b", "B", 1)); err != nil { t.Fatal(err) }
	if _, ok := catalog.Get("a", 1); ok { t.Fatal("byte budget should evict the earlier snapshot") }
	if _, ok := catalog.Get("b", 1); !ok { t.Fatal("new snapshot should fit the byte budget") }
	if usage := catalog.Usage(); usage.Entries != 1 || usage.RetainedBytes > usage.MaxBytes {
		t.Fatalf("byte budget violated: %+v", usage)
	}
}


func TestJoinStatisticsCatalogRevisionGuardedInvalidation(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	first, err := catalog.Publish("orders", 5, catalogFixtureStatistics("orders", "A", 2))
	if err != nil { t.Fatal(err) }
	second, err := catalog.Publish("orders", 5, catalogFixtureStatistics("orders", "B", 3))
	if err != nil { t.Fatal(err) }
	if catalog.InvalidateRevision("orders", first) {
		t.Fatal("stale revision invalidation removed a newer snapshot with the same source version")
	}
	if _, ok := catalog.Get("orders", 5); !ok {
		t.Fatal("newer snapshot disappeared after stale revision invalidation")
	}
	if !catalog.InvalidateRevision("orders", second) {
		t.Fatal("current revision should invalidate")
	}
	if catalog.Usage().RetainedBytes != 0 {
		t.Fatalf("revision invalidation did not release bytes: %+v", catalog.Usage())
	}
}


func TestJoinStatisticsCatalogRejectsSourceVersionRegression(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("orders", 10, catalogFixtureStatistics("orders", "A", 2))
	if err != nil { t.Fatal(err) }
	if _, err := catalog.Publish("orders", 9, catalogFixtureStatistics("orders", "B", 3)); err == nil {
		t.Fatal("Publish accepted a stale source version")
	}
	if _, published, err := catalog.PublishIfRevision("orders", revision, 8, catalogFixtureStatistics("orders", "C", 4)); err == nil || published {
		t.Fatalf("CAS accepted a stale source version: published=%v err=%v", published, err)
	}
	snapshot, ok := catalog.Get("orders", 10)
	if !ok || snapshot.Revision != revision || snapshot.Statistics.Relation.KeyFrequencyByValue[joinOrderKeyName([]string{"key"})]["A"] != 2 {
		t.Fatalf("source version regression changed catalog: %+v", snapshot)
	}
}


func TestJoinStatisticsCatalogCollectDeltaAndPublishMatchesFullRescan(t *testing.T) {
	columns := []TableColumn{{Name: "key"}}
	makeTable := func(values ...string) *Table {
		rows := make([]Value, 0, len(values))
		for _, value := range values {
			rows = append(rows, mustRecord(t, RecordField{Name: "key", Value: TextValue(value)}))
		}
		table, err := NewTable(columns, rows)
		if err != nil { t.Fatal(err) }
		return table
	}
	initialTable := makeTable("A", "A", "B")
	addedRows := makeTable("C", "C")
	removedRows := makeTable("A")
	finalTable := makeTable("A", "B", "C", "C")
	vectors := [][]string{{"key"}}
	initial, err := CollectTableJoinStatistics(initialTable, "orders", vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("orders", 100, initial)
	if err != nil { t.Fatal(err) }
	nextRevision, published, err := catalog.CollectDeltaAndPublish("orders", revision, 101, addedRows, removedRows, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !published || nextRevision <= revision { t.Fatalf("delta publication failed: %d %v", nextRevision, published) }
	incremental, ok := catalog.Get("orders", 101)
	if !ok { t.Fatal("incremental snapshot missing") }
	full, err := CollectTableJoinStatistics(finalTable, "orders", vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(incremental.Statistics, full) {
		t.Fatalf("incremental stats differ from full rescan:\nincremental=%+v\nfull=%+v", incremental.Statistics, full)
	}
}


func TestJoinStatisticsCatalogRejectsInconsistentExactStatistics(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	initial := catalogFixtureStatistics("orders", "A", 3)
	revision, err := catalog.Publish("orders", 1, initial)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		mutate func(*TableJoinStatistics)
	}{
		{"row total mismatch", func(s *TableJoinStatistics) { s.Relation.Rows++ }},
		{"distinct mismatch", func(s *TableJoinStatistics) { s.Relation.DistinctKeys[joinOrderKeyName([]string{"key"})]++ }},
		{"maximum mismatch", func(s *TableJoinStatistics) { s.Relation.MaxKeyFrequency[joinOrderKeyName([]string{"key"})]++ }},
		{"histogram mismatch", func(s *TableJoinStatistics) { s.Relation.KeyFrequencyHistogram[joinOrderKeyName([]string{"key"})][0]++ }},
		{"zero bucket", func(s *TableJoinStatistics) { s.Relation.KeyFrequencyByValue[joinOrderKeyName([]string{"key"})]["A"] = 0 }},
		{"missing vector map", func(s *TableJoinStatistics) { delete(s.Relation.KeyFrequencyByValue, joinOrderKeyName([]string{"key"})) }},
		{"unknown vector map", func(s *TableJoinStatistics) { s.Relation.DistinctKeys["unknown"] = 0 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneTableJoinStatistics(initial)
			tc.mutate(&candidate)
			if _, err := catalog.Publish("orders", 2, candidate); err == nil {
				t.Fatal("inconsistent statistics unexpectedly published")
			}
			if _, published, err := catalog.PublishIfRevision("orders", revision, 2, candidate); err == nil || published {
				t.Fatalf("CAS accepted inconsistent statistics: published=%v err=%v", published, err)
			}
			snapshot, ok := catalog.Get("orders", 1)
			if !ok || snapshot.Revision != revision {
				t.Fatal("rejected statistics changed the existing snapshot")
			}
		})
	}
}

func TestJoinStatisticsCatalogGetByRevisionAndRelationAreDetached(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	revision, err := catalog.Publish("orders", 3, catalogFixtureStatistics("orders", "A", 4))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, ok := catalog.GetByRevision("orders", revision)
	if !ok {
		t.Fatal("GetByRevision missed current snapshot")
	}
	snapshot.Statistics.Relation.KeyFrequencyByValue[key]["A"] = 99
	snapshot.Statistics.Relation.KeyFrequencyHistogram[key][0] = 99
	snapshot.Statistics.CompleteKeyVectors[0][0] = "mutated"
	relation, ok := catalog.GetRelation("orders", 3)
	if !ok {
		t.Fatal("GetRelation missed current snapshot")
	}
	relation.KeyFrequencyByValue[key]["A"] = 77
	relation.KeyFrequencyHistogram[key][0] = 77
	again, ok := catalog.Get("orders", 3)
	if !ok || again.Statistics.Relation.KeyFrequencyByValue[key]["A"] != 4 ||
		again.Statistics.Relation.KeyFrequencyHistogram[key][0] != 4 ||
		again.Statistics.CompleteKeyVectors[0][0] != "key" {
		t.Fatalf("read API leaked mutable catalog storage: %+v", again)
	}
}


func TestJoinStatisticsCatalogConcurrentDeltaPublicationHasSingleWinner(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	initial := catalogFixtureStatistics("orders", "A", 3)
	revision, err := catalog.Publish("orders", 100, initial)
	if err != nil {
		t.Fatal(err)
	}

	const writers = 24
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	publishedCount := 0
	errs := make([]error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			key := joinOrderKeyName([]string{"key"})
			delta := TableJoinStatisticsDelta{
				RowsAdded: 1,
				AddedKeyFrequencyByValue: map[string]map[string]uint64{
					key: {fmt.Sprintf("writer-%02d", i): 1},
				},
				RemovedKeyFrequencyByValue: map[string]map[string]uint64{
					key: {},
				},
			}
			_, published, err := catalog.ApplyDeltaAndPublish(
				"orders", revision, uint64(101+i), delta,
			)
			if err != nil {
				errs[i] = err
				return
			}
			if published {
				mu.Lock()
				publishedCount++
				mu.Unlock()
			}
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d failed: %v", i, err)
		}
	}
	if publishedCount != 1 {
		t.Fatalf("successful publishers = %d, want exactly one", publishedCount)
	}
	snapshot, ok := catalog.GetByRevision("orders", revision+1)
	if !ok {
		t.Fatal("winning revision not found")
	}
	if snapshot.Statistics.Relation.Rows != 4 {
		t.Fatalf("published row count = %d, want 4", snapshot.Statistics.Relation.Rows)
	}
	buckets := snapshot.Statistics.Relation.KeyFrequencyByValue[joinOrderKeyName([]string{"key"})]
	if len(buckets) != 2 {
		t.Fatalf("published frequency buckets = %v, want original plus one writer", buckets)
	}
}

func TestJoinStatisticsCatalogDeltaRejectsStaleRevisionWithoutMutation(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	first, err := catalog.Publish("orders", 10, catalogFixtureStatistics("orders", "A", 2))
	if err != nil {
		t.Fatal(err)
	}
	second, err := catalog.Publish("orders", 11, catalogFixtureStatistics("orders", "B", 3))
	if err != nil {
		t.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {"C": 1}},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}},
	}
	if _, published, err := catalog.ApplyDeltaAndPublish("orders", first, 12, delta); err != nil || published {
		t.Fatalf("stale revision delta result: published=%v err=%v", published, err)
	}
	snapshot, ok := catalog.GetByRevision("orders", second)
	if !ok || snapshot.SourceVersion != 11 || snapshot.Statistics.Relation.Rows != 3 {
		t.Fatalf("stale delta changed current snapshot: %+v", snapshot)
	}
}


func TestJoinStatisticsCatalogConcurrentLifecyclePreservesAccounting(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(6, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 18
	const iterations = 80
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			name := fmt.Sprintf("relation-%02d", worker)
			for version := uint64(1); version <= iterations; version++ {
				_, publishErr := catalog.Publish(name, version, catalogFixtureStatistics(name, name, version))
				if publishErr != nil {
					t.Errorf("worker %d publish version %d: %v", worker, version, publishErr)
					return
				}
				catalog.Get(name, version)
				catalog.GetByRevision(name, version)
				catalog.Usage()
				if version%3 == 0 {
					catalog.Invalidate(name, version-1)
				}
				if version%5 == 0 {
					catalog.Remove(name)
				}
			}
		}(worker)
	}
	wg.Wait()

	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	var accountedBytes int64
	for name, entry := range catalog.entries {
		if entry.snapshot.Name != name {
			t.Errorf("entry key %q disagrees with snapshot name %q", name, entry.snapshot.Name)
		}
		if err := ValidateTableJoinStatistics(entry.snapshot.Statistics); err != nil {
			t.Errorf("entry %q contains invalid statistics: %v", name, err)
		}
		if entry.snapshot.EstimatedBytes <= 0 {
			t.Errorf("entry %q has non-positive estimate %d", name, entry.snapshot.EstimatedBytes)
		}
		accountedBytes += entry.snapshot.EstimatedBytes
	}
	if accountedBytes != catalog.retainedBytes {
		t.Errorf("retained byte accounting = %d, sum of entries = %d", catalog.retainedBytes, accountedBytes)
	}
	if len(catalog.entries) > catalog.maxEntries {
		t.Errorf("entry count %d exceeds limit %d", len(catalog.entries), catalog.maxEntries)
	}
	if catalog.retainedBytes > catalog.maxBytes {
		t.Errorf("retained bytes %d exceeds limit %d", catalog.retainedBytes, catalog.maxBytes)
	}
}


func TestEstimateTableJoinStatisticsBytesIncludesNestedPayloads(t *testing.T) {
	base := catalogFixtureStatistics("orders", "A", 3)
	baseBytes, err := estimateTableJoinStatisticsBytes("orders", base)
	if err != nil {
		t.Fatal(err)
	}

	expanded := cloneTableJoinStatistics(base)
	key := joinOrderKeyName([]string{"key"})
	expanded.CompleteKeyVectors = append(expanded.CompleteKeyVectors, []string{"tenant", "account"})
	expanded.Relation.DistinctKeys[key+"-extra"] = 2
	expanded.Relation.MaxKeyFrequency[key+"-extra"] = 2
	expanded.Relation.KeyFrequencyHistogram[key+"-extra"] = []uint64{1, 2, 3, 4}
	expanded.Relation.KeyFrequencyByValue[key+"-extra"] = map[string]uint64{
		"long-value-one": 1,
		"long-value-two": 2,
	}
	expandedBytes, err := estimateTableJoinStatisticsBytes("orders", expanded)
	if err != nil {
		t.Fatal(err)
	}
	if expandedBytes <= baseBytes {
		t.Fatalf("nested payload growth was not reflected: base=%d expanded=%d", baseBytes, expandedBytes)
	}

	longNameBytes, err := estimateTableJoinStatisticsBytes("orders-with-a-longer-name", base)
	if err != nil {
		t.Fatal(err)
	}
	if longNameBytes <= baseBytes {
		t.Fatalf("snapshot name bytes were not reflected: base=%d longer=%d", baseBytes, longNameBytes)
	}
}
