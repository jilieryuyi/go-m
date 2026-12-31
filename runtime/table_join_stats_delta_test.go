package runtime

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"sort"
	"testing"
)

func deltaFixture() TableJoinStatistics {
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	return TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "events", Rows: 3,
			DistinctKeys: map[string]uint64{key: 2, composite: 2},
			MaxKeyFrequency: map[string]uint64{key: 2, composite: 2},
			KeyFrequencyHistogram: map[string][]uint64{key: {2, 1}, composite: {2, 1}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				key: {"A": 2, "B": 1},
				composite: {"tenant-A/account-1": 2, "tenant-B/account-2": 1},
			},
		},
		CompleteKeyVectors: [][]string{{"key"}, {"tenant", "account"}},
	}
}

func TestApplyTableJoinStatisticsDeltaUpdatesSingleAndCompositeDistributions(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 2, RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 2},
			composite: {"tenant-C/account-3": 2},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"A": 1},
			composite: {"tenant-A/account-1": 1},
		},
	}
	updated, err := ApplyTableJoinStatisticsDelta(current, delta)
	if err != nil { t.Fatal(err) }
	if updated.Relation.Rows != 4 { t.Fatalf("rows = %d, want 4", updated.Relation.Rows) }
	for _, vectorKey := range []string{key, composite} {
		buckets := updated.Relation.KeyFrequencyByValue[vectorKey]
		if len(buckets) != 3 { t.Fatalf("%q bucket count = %d: %v", vectorKey, len(buckets), buckets) }
		if updated.Relation.DistinctKeys[vectorKey] != 3 || updated.Relation.MaxKeyFrequency[vectorKey] != 2 {
			t.Fatalf("%q derived stats not recomputed: %+v", vectorKey, updated.Relation)
		}
		histogram := updated.Relation.KeyFrequencyHistogram[vectorKey]
		if len(histogram) != 3 || histogram[0] != 2 || histogram[1] != 1 || histogram[2] != 1 {
			t.Fatalf("%q histogram = %v", vectorKey, histogram)
		}
	}
	if current.Relation.Rows != 3 || current.Relation.KeyFrequencyByValue[key]["A"] != 2 {
		t.Fatal("delta mutated original statistics")
	}
}

func TestApplyTableJoinStatisticsDeltaRejectsIncompleteAndImpossibleChanges(t *testing.T) {
	key := joinOrderKeyName([]string{"key"})
	tests := []struct {
		name string
		delta TableJoinStatisticsDelta
	}{
		{"missing add vector", TableJoinStatisticsDelta{RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}}},
		{"missing remove vector", TableJoinStatisticsDelta{AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}}},
		{"remove absent value", TableJoinStatisticsDelta{AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}, RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {"Z": 1}}}},
		{"zero add", TableJoinStatisticsDelta{RowsAdded: 1, AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {"C": 0}}, RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}}},
		{"wrong total", TableJoinStatisticsDelta{RowsAdded: 1, AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}, RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}}},
		{"unknown vector", TableJoinStatisticsDelta{AddedKeyFrequencyByValue: map[string]map[string]uint64{"other": {}}, RemovedKeyFrequencyByValue: map[string]map[string]uint64{"other": {}}}},
		{"row underflow", TableJoinStatisticsDelta{RowsRemoved: 4}},
		{"frequency overflow", TableJoinStatisticsDelta{RowsAdded: 1, AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {"A": math.MaxUint64}}, RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ApplyTableJoinStatisticsDelta(deltaFixture(), tc.delta); err == nil {
				t.Fatal("invalid delta unexpectedly accepted")
			}
		})
	}
}

func TestApplyTableJoinStatisticsDeltaHandlesZeroRows(t *testing.T) {
	key := joinOrderKeyName([]string{"key"})
	current := TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "empty", Rows: 0,
			DistinctKeys: map[string]uint64{key: 0},
			MaxKeyFrequency: map[string]uint64{key: 0},
			KeyFrequencyHistogram: map[string][]uint64{key: {}},
			KeyFrequencyByValue: map[string]map[string]uint64{key: {}},
		},
		CompleteKeyVectors: [][]string{{"key"}},
	}
	updated, err := ApplyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		RowsAdded: 2,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 2}},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}},
	})
	if err != nil { t.Fatal(err) }
	if updated.Relation.Rows != 2 || updated.Relation.DistinctKeys[key] != 1 || updated.Relation.MaxKeyFrequency[key] != 2 {
		t.Fatalf("unexpected empty-table delta result: %+v", updated.Relation)
	}
}

func TestJoinStatisticsCatalogCASAndDeltaPublication(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	initial := deltaFixture()
	revision, err := catalog.Publish("events", 10, initial)
	if err != nil { t.Fatal(err) }
	key := joinOrderKeyName([]string{"key"})
	delta := TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {"C": 1}},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}},
		// Include the second complete vector too.
	}
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta.AddedKeyFrequencyByValue[composite] = map[string]uint64{"tenant-C/account-3": 1}
	delta.RemovedKeyFrequencyByValue[composite] = map[string]uint64{}
	next, published, err := catalog.ApplyDeltaAndPublish("events", revision, 11, delta)
	if err != nil { t.Fatal(err) }
	if !published || next <= revision { t.Fatalf("delta publish failed: revision=%d published=%v", next, published) }
	snapshot, ok := catalog.Get("events", 11)
	if !ok || snapshot.Statistics.Relation.Rows != 4 {
		t.Fatalf("updated snapshot missing: %+v", snapshot)
	}
	if _, published, err := catalog.PublishIfRevision("events", revision, 12, snapshot.Statistics); err != nil || published {
		t.Fatalf("stale CAS should fail without error: published=%v err=%v", published, err)
	}
	if _, published, err := catalog.PublishIfRevision("events", next, 12, snapshot.Statistics); err != nil || !published {
		t.Fatalf("current CAS should succeed: published=%v err=%v", published, err)
	}
}


func TestCollectTableJoinStatisticsDeltaUsesActualInsertedAndDeletedRows(t *testing.T) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	addedRows, err := NewTable(columns, []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("C")},
			RecordField{Name: "tenant", Value: TextValue("tenant-C")},
			RecordField{Name: "account", Value: TextValue("account-3")}),
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("C")},
			RecordField{Name: "tenant", Value: TextValue("tenant-C")},
			RecordField{Name: "account", Value: TextValue("account-3")}),
	})
	if err != nil { t.Fatal(err) }
	removedRows, err := NewTable(columns, []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("A")},
			RecordField{Name: "tenant", Value: TextValue("tenant-A")},
			RecordField{Name: "account", Value: TextValue("account-1")}),
	})
	if err != nil { t.Fatal(err) }
	vectors := [][]string{{"key"}, {"tenant", "account"}}
	delta, err := CollectTableJoinStatisticsDelta(addedRows, removedRows, vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	if delta.RowsAdded != 2 || delta.RowsRemoved != 1 ||
		delta.AddedKeyFrequencyByValue[key][tableKeyTokenForTest(t, addedRows, []string{"key"})] != 2 {
		t.Fatalf("unexpected collected delta: %+v", delta)
	}
	if len(delta.AddedKeyFrequencyByValue[composite]) != 1 || len(delta.RemovedKeyFrequencyByValue[composite]) != 1 {
		t.Fatalf("composite key delta missing: %+v", delta)
	}
	baseRows, err := NewTable(columns, []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("A")},
			RecordField{Name: "tenant", Value: TextValue("tenant-A")},
			RecordField{Name: "account", Value: TextValue("account-1")}),
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("A")},
			RecordField{Name: "tenant", Value: TextValue("tenant-A")},
			RecordField{Name: "account", Value: TextValue("account-1")}),
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("B")},
			RecordField{Name: "tenant", Value: TextValue("tenant-B")},
			RecordField{Name: "account", Value: TextValue("account-2")}),
	})
	if err != nil { t.Fatal(err) }
	current, err := CollectTableJoinStatistics(baseRows, "events", vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	updated, err := ApplyTableJoinStatisticsDelta(current, delta)
	if err != nil { t.Fatal(err) }
	if updated.Relation.Rows != 4 || updated.Relation.DistinctKeys[key] != 3 || updated.Relation.DistinctKeys[composite] != 3 {
		t.Fatalf("collected delta did not produce expected exact statistics: %+v", updated.Relation)
	}
}

func tableKeyTokenForTest(t *testing.T, table *Table, vector []string) string {
	t.Helper()
	statistics, err := CollectTableJoinStatistics(table, "token", [][]string{vector}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	for token := range statistics.Relation.KeyFrequencyByValue[joinOrderKeyName(vector)] { return token }
	t.Fatal("expected one key token")
	return ""
}


func TestApplyTableJoinStatisticsDeltaRejectsInvalidCurrentSnapshot(t *testing.T) {
	key := joinOrderKeyName([]string{"key"})
	tests := []struct {
		name string
		mutate func(*TableJoinStatistics)
	}{
		{
			name: "conflicting aggregate histogram",
			mutate: func(stats *TableJoinStatistics) {
				stats.Relation.DistinctKeys[key] = 99
			},
		},
		{
			name: "missing exact frequency map",
			mutate: func(stats *TableJoinStatistics) {
				delete(stats.Relation.KeyFrequencyByValue, key)
			},
		},
		{
			name: "reserved separator in vector",
			mutate: func(stats *TableJoinStatistics) {
				stats.CompleteKeyVectors = [][]string{{"tenant\x1faccount"}}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			current := deltaFixture()
			tc.mutate(&current)
			_, err := ApplyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{})
			if err == nil {
				t.Fatal("delta application accepted an invalid current snapshot")
			}
		})
	}
}

func TestApplyTableJoinStatisticsDeltaResultRemainsCatalogPublishable(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	updated, err := ApplyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1},
			composite: {"tenant-C/account-3": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {},
			composite: {},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateTableJoinStatistics(updated); err != nil {
		t.Fatalf("delta result failed catalog validation: %v", err)
	}
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Publish("events", 2, updated); err != nil {
		t.Fatalf("catalog rejected delta result: %v", err)
	}
}


func TestMergeJoinFrequencyHistogramSingleOutputMatchesReference(t *testing.T) {
	reference := func(existing, removed, added []uint64) []uint64 {
		sort.Slice(removed, func(i, j int) bool { return removed[i] > removed[j] })
		sort.Slice(added, func(i, j int) bool { return added[i] > added[j] })
		if len(removed) == 0 && len(added) == 0 {
			return existing
		}
		if len(removed) == len(added) {
			equal := true
			for i := range removed {
				if removed[i] != added[i] {
					equal = false
					break
				}
			}
			if equal {
				return existing
			}
		}
		retained := make([]uint64, 0, len(existing)-len(removed)+len(added))
		removeIndex := 0
		for _, frequency := range existing {
			if removeIndex < len(removed) && frequency == removed[removeIndex] {
				removeIndex++
				continue
			}
			retained = append(retained, frequency)
		}
		merged := make([]uint64, 0, len(retained)+len(added))
		i, j := 0, 0
		for i < len(retained) && j < len(added) {
			if retained[i] >= added[j] {
				merged = append(merged, retained[i])
				i++
			} else {
				merged = append(merged, added[j])
				j++
			}
		}
		merged = append(merged, retained[i:]...)
		merged = append(merged, added[j:]...)
		return merged
	}

	rng := rand.New(rand.NewSource(1486))
	for iteration := 0; iteration < 2000; iteration++ {
		bucketCount := rng.Intn(80)
		existing := make([]uint64, bucketCount)
		for i := range existing {
			existing[i] = uint64(rng.Intn(20) + 1)
		}
		sort.Slice(existing, func(i, j int) bool { return existing[i] > existing[j] })

		removed := make([]uint64, 0, bucketCount)
		for _, frequency := range existing {
			if rng.Intn(4) == 0 {
				removed = append(removed, frequency)
			}
		}
		added := make([]uint64, rng.Intn(30))
		for i := range added {
			added[i] = uint64(rng.Intn(20) + 1)
		}
		want := reference(append([]uint64(nil), existing...), append([]uint64(nil), removed...), append([]uint64(nil), added...))
		got := mergeJoinFrequencyHistogram(
			append([]uint64(nil), existing...),
			append([]uint64(nil), removed...),
			append([]uint64(nil), added...),
		)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("iteration %d mismatch: existing=%v removed=%v added=%v got=%v want=%v", iteration, existing, removed, added, got, want)
		}
	}
}


func TestMergeJoinFrequencyHistogramOutputOwnershipAndNoOpReuse(t *testing.T) {
	existing := []uint64{9, 7, 7, 4, 2}
	unchanged := mergeJoinFrequencyHistogram(existing, []uint64{7, 2}, []uint64{7, 2})
	if len(unchanged) == 0 || &unchanged[0] != &existing[0] {
		t.Fatal("equal removal/addition multisets should reuse the existing histogram")
	}

	updated := mergeJoinFrequencyHistogram(existing, []uint64{7, 2}, []uint64{8, 3})
	if reflect.DeepEqual(updated, existing) {
		t.Fatal("expected histogram contents to change")
	}
	if len(updated) > 0 && &updated[0] == &existing[0] {
		t.Fatal("changed histogram must not alias the immutable existing snapshot")
	}
	if !reflect.DeepEqual(existing, []uint64{9, 7, 7, 4, 2}) {
		t.Fatalf("existing snapshot histogram was mutated: %v", existing)
	}
	if !reflect.DeepEqual(updated, []uint64{9, 8, 7, 4, 3}) {
		t.Fatalf("unexpected merged histogram: %v", updated)
	}
}


func TestIsUint64Descending(t *testing.T) {
	tests := []struct {
		name string
		values []uint64
		want bool
	}{
		{name: "empty", values: nil, want: true},
		{name: "single", values: []uint64{4}, want: true},
		{name: "descending with duplicates", values: []uint64{9, 7, 7, 2}, want: true},
		{name: "ascending", values: []uint64{1, 2, 3}, want: false},
		{name: "late inversion", values: []uint64{9, 8, 3, 4}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUint64Descending(tc.values); got != tc.want {
				t.Fatalf("isUint64Descending(%v) = %v, want %v", tc.values, got, tc.want)
			}
		})
	}
}


func TestMergeJoinFrequencyHistogramInPlaceMatchesAllocatingReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1493))
	for iteration := 0; iteration < 3000; iteration++ {
		bucketCount := rng.Intn(96)
		existing := make([]uint64, bucketCount)
		for i := range existing {
			existing[i] = uint64(rng.Intn(24) + 1)
		}
		sort.Slice(existing, func(i, j int) bool { return existing[i] > existing[j] })
		removed := make([]uint64, 0, bucketCount)
		for _, frequency := range existing {
			if rng.Intn(5) == 0 {
				removed = append(removed, frequency)
			}
		}
		added := make([]uint64, rng.Intn(40))
		for i := range added {
			added[i] = uint64(rng.Intn(24) + 1)
		}
		want := mergeJoinFrequencyHistogram(
			append([]uint64(nil), existing...),
			append([]uint64(nil), removed...),
			append([]uint64(nil), added...),
		)
		capacity := len(existing) + rng.Intn(len(added)+1)
		storage := make([]uint64, len(existing), capacity)
		copy(storage, existing)
		got := mergeJoinFrequencyHistogramInPlace(storage, append([]uint64(nil), removed...), append([]uint64(nil), added...))
		if !slices.Equal(got, want) {
			t.Fatalf("iteration %d mismatch: existing=%v removed=%v added=%v got=%v want=%v", iteration, existing, removed, added, got, want)
		}
	}
}

func TestJoinStatisticsDeltaWorkspaceReusesDetachedHistogramAcrossBatch(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	originalKeyHistogram := append([]uint64(nil), current.Relation.KeyFrequencyHistogram[key]...)
	originalCompositeHistogram := append([]uint64(nil), current.Relation.KeyFrequencyHistogram[composite]...)
	workspace := &tableJoinStatisticsDeltaWorkspace{}

	first := TableJoinStatisticsDelta{
		RowsAdded: 2, RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 2}, composite: {"tenant-C/account-3": 2},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"B": 1}, composite: {"tenant-B/account-2": 1},
		},
	}
	updated, err := applyTableJoinStatisticsDeltaWithWorkspace(current, first, true, workspace)
	if err != nil {
		t.Fatal(err)
	}
	firstHistogram := updated.Relation.KeyFrequencyHistogram[key]
	if !reflect.DeepEqual(firstHistogram, []uint64{2, 2}) {
		t.Fatalf("unexpected first histogram: %v", firstHistogram)
	}

	second := TableJoinStatisticsDelta{
		RowsAdded: 1, RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"D": 1}, composite: {"tenant-D/account-4": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1}, composite: {"tenant-C/account-3": 1},
		},
	}
	updated, err = applyTableJoinStatisticsDeltaWithWorkspace(updated, second, true, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Relation.KeyFrequencyHistogram[key]) == 0 || &updated.Relation.KeyFrequencyHistogram[key][0] != &firstHistogram[0] {
		t.Fatal("subsequent batch delta did not reuse the detached histogram backing array")
	}
	if !reflect.DeepEqual(updated.Relation.KeyFrequencyHistogram[key], []uint64{2, 1, 1}) {
		t.Fatalf("unexpected second histogram: %v", updated.Relation.KeyFrequencyHistogram[key])
	}
	if !reflect.DeepEqual(current.Relation.KeyFrequencyHistogram[key], originalKeyHistogram) ||
		!reflect.DeepEqual(current.Relation.KeyFrequencyHistogram[composite], originalCompositeHistogram) {
		t.Fatal("batch histogram reuse mutated the published source snapshot")
	}
	if err := ValidateTableJoinStatistics(updated); err != nil {
		t.Fatalf("workspace result is invalid: %v", err)
	}
}


func TestJoinHistogramCompactCountMergeNoopReturnsDetachedCopy(t *testing.T) {
	existing := []uint64{12, 9, 9, 3}
	got, err := mergeJoinFrequencyHistogramCounts(existing, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, existing) {
		t.Fatalf("no-op merge = %v, want %v", got, existing)
	}
	if len(got) > 0 && &got[0] == &existing[0] {
		t.Fatal("no-op merge returned the original backing array")
	}
	got[0] = 99
	if existing[0] != 12 {
		t.Fatalf("mutating no-op result changed input: %v", existing)
	}

	if empty, err := mergeJoinFrequencyHistogramCounts(nil, nil, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty no-op merge = %v, %v", empty, err)
	}
}


func TestJoinHistogramCompactCountMergeFullyCanceledEvents(t *testing.T) {
	existing := []uint64{15, 12, 12, 8, 4}
	removed := map[uint64]uint64{12: 2, 4: 1}
	added := map[uint64]uint64{4: 1, 12: 2}

	got, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, existing) {
		t.Fatalf("fully canceled merge = %v, want %v", got, existing)
	}
	if len(got) > 0 && &got[0] == &existing[0] {
		t.Fatal("fully canceled merge shared the input backing array")
	}
	got[0] = 99
	if existing[0] != 15 {
		t.Fatalf("mutating result changed input: %v", existing)
	}
}

func TestJoinHistogramCompactCountMergeFullyCanceledRejectsZeroMultiplicity(t *testing.T) {
	cases := []struct {
		name string
		removed map[uint64]uint64
		added map[uint64]uint64
	}{
		{name: "zero removal", removed: map[uint64]uint64{7: 0}, added: map[uint64]uint64{7: 0}},
		{name: "zero addition", removed: map[uint64]uint64{7: 1}, added: map[uint64]uint64{7: 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mergeJoinFrequencyHistogramCounts([]uint64{7}, tc.removed, tc.added); err == nil {
				t.Fatal("expected zero multiplicity error")
			}
		})
	}
}


func TestFinalizeJoinStatisticsDeltaWorkspaceSkipsEmptyHistogramEvents(t *testing.T) {
	statistics := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	histogram := statistics.Relation.KeyFrequencyHistogram[key]
	if len(histogram) == 0 {
		t.Fatal("fixture histogram must be non-empty")
	}
	maximum := statistics.Relation.MaxKeyFrequency[key]
	workspace := &tableJoinStatisticsDeltaWorkspace{
		deferHistograms: true,
		pendingRemovedHistogramCounts: map[string]map[uint64]uint64{
			key: {},
		},
		pendingAddedHistogramCounts: map[string]map[uint64]uint64{
			key: {},
		},
	}
	if err := finalizeTableJoinStatisticsDeltaWorkspaceHistograms(&statistics, workspace); err != nil {
		t.Fatal(err)
	}
	updated := statistics.Relation.KeyFrequencyHistogram[key]
	if len(updated) == 0 || &updated[0] != &histogram[0] {
		t.Fatal("empty pending events should preserve the immutable histogram backing array")
	}
	if statistics.Relation.MaxKeyFrequency[key] != maximum {
		t.Fatalf("maximum frequency changed from %d to %d", maximum, statistics.Relation.MaxKeyFrequency[key])
	}
	if err := ValidateTableJoinStatistics(statistics); err != nil {
		t.Fatalf("statistics became invalid: %v", err)
	}
}


func TestApplyTableJoinStatisticsDeltaNoopReturnsDetachedSnapshot(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	delta := TableJoinStatisticsDelta{
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {}, composite: {},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {}, composite: {},
		},
	}
	updated, err := ApplyTableJoinStatisticsDelta(current, delta)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(updated, current) {
		t.Fatal("no-op result differs from current statistics")
	}
	updated.Relation.KeyFrequencyByValue[key]["A"]++
	updated.Relation.KeyFrequencyHistogram[key][0]++
	updated.CompleteKeyVectors[0][0] = "mutated"
	if current.Relation.KeyFrequencyByValue[key]["A"] == updated.Relation.KeyFrequencyByValue[key]["A"] {
		t.Fatal("no-op result shares mutable frequency distribution")
	}
	if current.Relation.KeyFrequencyHistogram[key][0] == updated.Relation.KeyFrequencyHistogram[key][0] {
		t.Fatal("no-op result shares mutable histogram backing array")
	}
	if current.CompleteKeyVectors[0][0] == updated.CompleteKeyVectors[0][0] {
		t.Fatal("no-op result shares mutable complete-key-vector slice")
	}
}

func TestApplyTableJoinStatisticsDeltaNoopRejectsUnknownVector(t *testing.T) {
	key := joinOrderKeyName([]string{"key"})
	delta := TableJoinStatisticsDelta{
		AddedKeyFrequencyByValue: map[string]map[string]uint64{key: {}, "unknown": {}},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{key: {}, "unknown": {}},
	}
	if _, err := ApplyTableJoinStatisticsDelta(deltaFixture(), delta); err == nil {
		t.Fatal("no-op delta with an unknown vector was accepted")
	}
}


func TestJoinStatisticsCatalogDeltaBatchFailureIsAtomic(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	initial := deltaFixture()
	revision, err := catalog.Publish("events", 10, initial)
	if err != nil {
		t.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	valid := TableJoinStatisticsDelta{
		RowsAdded: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"C": 1}, composite: {"tenant-C/account-3": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {}, composite: {},
		},
	}
	// The first vector is valid and mutates the private batch workspace. The
	// second vector then fails, forcing the batch to discard partial work.
	invalid := TableJoinStatisticsDelta{
		RowsAdded: 1, RowsRemoved: 1,
		AddedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"D": 1}, composite: {"tenant-D/account-4": 1},
		},
		RemovedKeyFrequencyByValue: map[string]map[string]uint64{
			key: {"A": 1}, composite: {"missing-token": 1},
		},
	}
	if _, published, err := catalog.ApplyDeltasAndPublish("events", revision, 12, []TableJoinStatisticsDelta{valid, invalid}); err == nil || published {
		t.Fatalf("invalid batch should abort without publication: published=%v err=%v", published, err)
	}
	after, ok := catalog.GetByRevision("events", revision)
	if !ok {
		t.Fatal("original revision disappeared after failed batch")
	}
	if after.SourceVersion != 10 || !reflect.DeepEqual(after.Statistics, initial) {
		t.Fatalf("failed batch changed catalog snapshot: %+v", after)
	}
	if _, ok := catalog.Get("events", 12); ok {
		t.Fatal("failed batch published the requested source version")
	}

	// A fresh valid batch against the same revision must still succeed.
	newRevision, published, err := catalog.ApplyDeltasAndPublish("events", revision, 11, []TableJoinStatisticsDelta{valid})
	if err != nil || !published || newRevision <= revision {
		t.Fatalf("catalog was not reusable after aborted batch: revision=%d published=%v err=%v", newRevision, published, err)
	}
	updated, ok := catalog.Get("events", 11)
	if !ok || updated.Statistics.Relation.Rows != 4 {
		t.Fatalf("valid retry missing after aborted batch: %+v", updated)
	}
}


func TestApplyTableJoinStatisticsDeltaRandomizedAgainstFullRebuild(t *testing.T) {
	const seed int64 = 1505
	rng := rand.New(rand.NewSource(seed))
	vectors := [][]string{{"key"}, {"tenant", "account"}, {"region", "product", "channel"}}
	vectorKeys := make([]string, len(vectors))
	for i, vector := range vectors {
		vectorKeys[i] = joinOrderKeyName(vector)
	}
	type generatedRow map[string]string
	newRow := func() generatedRow {
		row := make(generatedRow, len(vectorKeys))
		for vectorIndex, key := range vectorKeys {
			// Include both repeated and newly appearing values.
			row[key] = fmt.Sprintf("v%d-%d", vectorIndex, rng.Intn(7))
		}
		return row
	}
	buildStatistics := func(rows []generatedRow) TableJoinStatistics {
		stats := TableJoinStatistics{
			Relation: JoinOrderRelation{
				Name: "randomized", Rows: uint64(len(rows)),
				DistinctKeys: make(map[string]uint64, len(vectorKeys)),
				MaxKeyFrequency: make(map[string]uint64, len(vectorKeys)),
				KeyFrequencyHistogram: make(map[string][]uint64, len(vectorKeys)),
				KeyFrequencyByValue: make(map[string]map[string]uint64, len(vectorKeys)),
			},
			CompleteKeyVectors: make([][]string, len(vectors)),
		}
		for i, vector := range vectors {
			stats.CompleteKeyVectors[i] = append([]string(nil), vector...)
			key := vectorKeys[i]
			counts := make(map[string]uint64)
			for _, row := range rows {
				counts[row[key]]++
			}
			histogram := make([]uint64, 0, len(counts))
			var maximum uint64
			for _, count := range counts {
				histogram = append(histogram, count)
				if count > maximum { maximum = count }
			}
			sort.Slice(histogram, func(a, b int) bool { return histogram[a] > histogram[b] })
			stats.Relation.KeyFrequencyByValue[key] = counts
			stats.Relation.DistinctKeys[key] = uint64(len(counts))
			stats.Relation.MaxKeyFrequency[key] = maximum
			stats.Relation.KeyFrequencyHistogram[key] = histogram
		}
		return stats
	}
	buildDelta := func(added, removed []generatedRow) TableJoinStatisticsDelta {
		delta := TableJoinStatisticsDelta{
			RowsAdded: uint64(len(added)), RowsRemoved: uint64(len(removed)),
			AddedKeyFrequencyByValue: make(map[string]map[string]uint64, len(vectorKeys)),
			RemovedKeyFrequencyByValue: make(map[string]map[string]uint64, len(vectorKeys)),
		}
		for _, key := range vectorKeys {
			delta.AddedKeyFrequencyByValue[key] = make(map[string]uint64)
			delta.RemovedKeyFrequencyByValue[key] = make(map[string]uint64)
			for _, row := range added { delta.AddedKeyFrequencyByValue[key][row[key]]++ }
			for _, row := range removed { delta.RemovedKeyFrequencyByValue[key][row[key]]++ }
		}
		return delta
	}

	for scenario := 0; scenario < 120; scenario++ {
		rows := make([]generatedRow, rng.Intn(30)+1)
		for i := range rows { rows[i] = newRow() }
		current := buildStatistics(rows)
		if err := ValidateTableJoinStatistics(current); err != nil {
			t.Fatalf("seed=%d scenario=%d initial stats invalid: %v", seed, scenario, err)
		}
		for step := 0; step < 12; step++ {
			removeCount := 0
			if len(rows) > 0 { removeCount = rng.Intn(len(rows)+1) }
			permutation := rng.Perm(len(rows))
			removed := make([]generatedRow, removeCount)
			removedIndexes := make(map[int]struct{}, removeCount)
			for i := 0; i < removeCount; i++ {
				index := permutation[i]
				removedIndexes[index] = struct{}{}
				removed[i] = rows[index]
			}
			added := make([]generatedRow, rng.Intn(9))
			for i := range added { added[i] = newRow() }

			delta := buildDelta(added, removed)
			updated, err := ApplyTableJoinStatisticsDelta(current, delta)
			if err != nil {
				t.Fatalf("seed=%d scenario=%d step=%d apply failed: %v", seed, scenario, step, err)
			}
			nextRows := make([]generatedRow, 0, len(rows)-removeCount+len(added))
			for i, row := range rows {
				if _, remove := removedIndexes[i]; !remove { nextRows = append(nextRows, row) }
			}
			nextRows = append(nextRows, added...)
			want := buildStatistics(nextRows)
			if !reflect.DeepEqual(updated, want) {
				t.Fatalf("seed=%d scenario=%d step=%d incremental result differs from full rebuild\n got: %#v\nwant: %#v", seed, scenario, step, updated, want)
			}
			if err := ValidateTableJoinStatistics(updated); err != nil {
				t.Fatalf("seed=%d scenario=%d step=%d result invalid: %v", seed, scenario, step, err)
			}
			rows, current = nextRows, updated
		}
	}
}
