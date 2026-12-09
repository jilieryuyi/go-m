package runtime

import (
	"math/rand"
	"reflect"
	"slices"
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


func TestJoinStatisticsCatalogBatchDefersHistogramAndCancelsIntermediateFrequencies(t *testing.T) {
	initial := deltaFixture()
	first := deltaForTokenChangesForTest(map[string]uint64{"C": 1}, map[string]uint64{"A": 1})
	second := deltaForTokenChangesForTest(map[string]uint64{"D": 1}, map[string]uint64{"C": 1})

	expected, err := ApplyTableJoinStatisticsDelta(initial, first)
	if err != nil {
		t.Fatal(err)
	}
	expected, err = ApplyTableJoinStatisticsDelta(expected, second)
	if err != nil {
		t.Fatal(err)
	}

	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 1, initial)
	if err != nil {
		t.Fatal(err)
	}
	next, published, err := catalog.ApplyDeltasAndPublish("events", revision, 2, []TableJoinStatisticsDelta{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if !published {
		t.Fatal("expected batch publication")
	}
	actual, ok := catalog.GetByRevision("events", next)
	if !ok {
		t.Fatal("published batch snapshot is missing")
	}
	if !reflect.DeepEqual(actual.Statistics, expected) {
		t.Fatalf("deferred histogram batch differs from sequential updates:\nactual:   %+v\nexpected: %+v", actual.Statistics.Relation, expected.Relation)
	}
	if err := ValidateTableJoinStatistics(actual.Statistics); err != nil {
		t.Fatalf("deferred batch result is invalid: %v", err)
	}
	if err := ValidateTableJoinStatistics(initial); err != nil {
		t.Fatalf("original published snapshot was mutated: %v", err)
	}
}

func TestCancelJoinFrequencyHistogramChanges(t *testing.T) {
	tests := []struct {
		name string
		removed []uint64
		added []uint64
		wantRemoved []uint64
		wantAdded []uint64
	}{
		{name: "cancel equal events", removed: []uint64{5, 3, 3, 1}, added: []uint64{4, 3, 2, 1}, wantRemoved: []uint64{5, 3}, wantAdded: []uint64{4, 2}},
		{name: "cancel duplicate multiplicity", removed: []uint64{7, 7, 2}, added: []uint64{7, 7, 7}, wantRemoved: []uint64{2}, wantAdded: []uint64{7}},
		{name: "only removals", removed: []uint64{5, 2}, wantRemoved: []uint64{5, 2}},
		{name: "only additions", added: []uint64{6, 4}, wantAdded: []uint64{6, 4}},
		{name: "complete cancellation", removed: []uint64{9, 4, 4}, added: []uint64{9, 4, 4}, wantRemoved: []uint64{}, wantAdded: []uint64{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			removed, added := cancelJoinFrequencyHistogramChanges(
				append([]uint64(nil), tc.removed...),
				append([]uint64(nil), tc.added...),
			)
			if !reflect.DeepEqual(removed, tc.wantRemoved) || !reflect.DeepEqual(added, tc.wantAdded) {
				t.Fatalf("cancellation got removed=%v added=%v; want removed=%v added=%v", removed, added, tc.wantRemoved, tc.wantAdded)
			}
		})
	}
}


func TestJoinHistogramFrequencyEventCompressionMatchesBatchCancellation(t *testing.T) {
	rng := rand.New(rand.NewSource(1495))
	for seed := 0; seed < 3000; seed++ {
		removedEvents := make([]uint64, rng.Intn(64))
		addedEvents := make([]uint64, rng.Intn(64))
		for i := range removedEvents {
			removedEvents[i] = uint64(rng.Intn(12) + 1)
		}
		for i := range addedEvents {
			addedEvents[i] = uint64(rng.Intn(12) + 1)
		}

		removedCounts := make(map[uint64]uint64)
		addedCounts := make(map[uint64]uint64)
		for _, frequency := range removedEvents {
			if err := recordJoinHistogramFrequencyEvent(removedCounts, addedCounts, frequency); err != nil {
				t.Fatalf("seed %d: record removal: %v", seed, err)
			}
		}
		for _, frequency := range addedEvents {
			if err := recordJoinHistogramFrequencyEvent(addedCounts, removedCounts, frequency); err != nil {
				t.Fatalf("seed %d: record addition: %v", seed, err)
			}
		}

		wantRemoved, wantAdded := cancelJoinFrequencyHistogramChanges(
			append([]uint64(nil), removedEvents...),
			append([]uint64(nil), addedEvents...),
		)
		gotRemoved, err := expandJoinHistogramFrequencyCounts(removedCounts)
		if err != nil { t.Fatalf("seed %d: expand removals: %v", seed, err) }
		gotAdded, err := expandJoinHistogramFrequencyCounts(addedCounts)
		if err != nil { t.Fatalf("seed %d: expand additions: %v", seed, err) }
		gotRemoved, gotAdded = cancelJoinFrequencyHistogramChanges(gotRemoved, gotAdded)
		// A one-sided event stream is intentionally returned without sorting;
		// normalize both representations before comparing their multisets.
		slices.Sort(wantRemoved)
		slices.Sort(wantAdded)
		slices.Sort(gotRemoved)
		slices.Sort(gotAdded)
		if !reflect.DeepEqual(gotRemoved, wantRemoved) || !reflect.DeepEqual(gotAdded, wantAdded) {
			t.Fatalf("seed %d: compressed events differ: got removed=%v added=%v; want removed=%v added=%v", seed, gotRemoved, gotAdded, wantRemoved, wantAdded)
		}
	}
}

func TestJoinHistogramFrequencyEventCompressionChecksOverflow(t *testing.T) {
	primary := map[uint64]uint64{5: ^uint64(0)}
	opposing := make(map[uint64]uint64)
	if err := recordJoinHistogramFrequencyEvent(primary, opposing, 5); err == nil {
		t.Fatal("expected histogram event counter overflow")
	}
	if primary[5] != ^uint64(0) {
		t.Fatalf("overflow changed existing counter: %d", primary[5])
	}
	// An opposing event cancels before the primary counter needs to grow.
	opposing[5] = 1
	if err := recordJoinHistogramFrequencyEvent(primary, opposing, 5); err != nil {
		t.Fatalf("opposing event should cancel without overflow: %v", err)
	}
	if primary[5] != ^uint64(0) || len(opposing) != 0 {
		t.Fatalf("unexpected counters after cancellation: primary=%v opposing=%v", primary, opposing)
	}
}


func TestExpandJoinHistogramFrequencyCountsExactCapacityAndOverflow(t *testing.T) {
	counts := map[uint64]uint64{9: 3, 4: 2, 1: 1}
	values, err := expandJoinHistogramFrequencyCounts(counts)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 6 || cap(values) != 6 {
		t.Fatalf("expanded slice len/cap = %d/%d, want 6/6", len(values), cap(values))
	}
	frequencies := make(map[uint64]int)
	for _, value := range values {
		frequencies[value]++
	}
	if !reflect.DeepEqual(frequencies, map[uint64]int{9: 3, 4: 2, 1: 1}) {
		t.Fatalf("expanded frequencies = %v", frequencies)
	}
	if empty, err := expandJoinHistogramFrequencyCounts(nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty expansion = %v, %v", empty, err)
	}
	if _, err := expandJoinHistogramFrequencyCounts(map[uint64]uint64{1: ^uint64(0)}); err == nil {
		t.Fatal("expected oversized histogram event count to be rejected")
	}
}


func TestJoinHistogramCompactCountMergeMatchesExpandedReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1497))
	for seed := 0; seed < 4000; seed++ {
		existing := make([]uint64, rng.Intn(96))
		for i := range existing {
			existing[i] = uint64(rng.Intn(16) + 1)
		}
		slices.SortFunc(existing, compareUint64Descending)
		available := make(map[uint64]uint64)
		for _, frequency := range existing {
			available[frequency]++
		}
		removed := make(map[uint64]uint64)
		removalBudget := rng.Intn(len(existing)+1)
		for i := 0; i < removalBudget; i++ {
			candidates := make([]uint64, 0, len(available))
			for frequency, count := range available {
				if count > 0 { candidates = append(candidates, frequency) }
			}
			slices.Sort(candidates)
			if len(candidates) == 0 { break }
			frequency := candidates[rng.Intn(len(candidates))]
			removed[frequency]++
			available[frequency]--
		}
		added := make(map[uint64]uint64)
		for i := 0; i < rng.Intn(48); i++ {
			added[uint64(rng.Intn(20)+1)]++
		}
		removedEvents, err := expandJoinHistogramFrequencyCounts(removed)
		if err != nil { t.Fatalf("seed %d: expand removals: %v", seed, err) }
		addedEvents, err := expandJoinHistogramFrequencyCounts(added)
		if err != nil { t.Fatalf("seed %d: expand additions: %v", seed, err) }
		want := mergeJoinFrequencyHistogram(append([]uint64(nil), existing...), removedEvents, addedEvents)
		got, err := mergeJoinFrequencyHistogramCounts(
			append([]uint64(nil), existing...),
			cloneUint64FrequencyCountsForTest(removed),
			cloneUint64FrequencyCountsForTest(added),
		)
		if err != nil { t.Fatalf("seed %d: compact merge: %v", seed, err) }
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: compact merge = %v, expanded reference = %v", seed, got, want)
		}
	}
}

func cloneUint64FrequencyCountsForTest(source map[uint64]uint64) map[uint64]uint64 {
	result := make(map[uint64]uint64, len(source))
	for frequency, count := range source { result[frequency] = count }
	return result
}

func TestJoinHistogramCompactCountMergeRejectsMissingRemovalFrequency(t *testing.T) {
	if _, err := mergeJoinFrequencyHistogramCounts([]uint64{8, 5, 2}, map[uint64]uint64{7: 1}, nil); err == nil {
		t.Fatal("expected removal of absent frequency to fail")
	}
	if _, err := mergeJoinFrequencyHistogramCounts([]uint64{8, 5, 2}, map[uint64]uint64{5: 2}, nil); err == nil {
		t.Fatal("expected excessive removal multiplicity to fail")
	}
}


func TestJoinStatisticsCatalogBatchFailureDoesNotPublishPartialWorkspace(t *testing.T) {
	initial := deltaFixture()
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("atomic", 10, initial)
	if err != nil { t.Fatal(err) }
	before, ok := catalog.GetByRevision("atomic", revision)
	if !ok { t.Fatal("initial snapshot missing") }

	first := deltaForTokenChangesForTest(map[string]uint64{"C": 1}, map[string]uint64{"A": 1})
	invalidSecond := deltaForTokenChangesForTest(map[string]uint64{"D": 1}, map[string]uint64{"B": 1})
	delete(invalidSecond.AddedKeyFrequencyByValue, joinOrderKeyName([]string{"tenant", "account"}))
	if _, published, err := catalog.ApplyDeltasAndPublish(
		"atomic", revision, 11, []TableJoinStatisticsDelta{first, invalidSecond},
	); err == nil {
		t.Fatal("expected second delta validation to fail")
	} else if published {
		t.Fatal("invalid batch unexpectedly published")
	}

	after, ok := catalog.GetByRevision("atomic", revision)
	if !ok { t.Fatal("original snapshot disappeared after failed batch") }
	if !reflect.DeepEqual(after, before) {
		t.Fatal("failed batch changed the original catalog snapshot")
	}
	if after.SourceVersion != 10 || after.Revision != revision {
		t.Fatalf("failed batch changed version/revision: source=%d revision=%d", after.SourceVersion, after.Revision)
	}
	if err := ValidateTableJoinStatistics(after.Statistics); err != nil {
		t.Fatalf("original snapshot became invalid: %v", err)
	}
}

func TestJoinStatisticsCatalogBatchRevisionConflictDoesNotPublish(t *testing.T) {
	initial := deltaFixture()
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	firstRevision, err := catalog.Publish("conflict", 1, initial)
	if err != nil { t.Fatal(err) }
	secondRevision, advanced, err := catalog.PublishIfRevision("conflict", firstRevision, 2, initial)
	if err != nil || !advanced {
		t.Fatalf("advance snapshot: revision=%d published=%v err=%v", secondRevision, advanced, err)
	}
	delta := deltaForTokenChangesForTest(map[string]uint64{"C": 1}, map[string]uint64{"A": 1})
	if _, published, err := catalog.ApplyDeltasAndPublish("conflict", firstRevision, 3, []TableJoinStatisticsDelta{delta}); err != nil {
		t.Fatalf("stale batch should be rejected without error: %v", err)
	} else if published {
		t.Fatal("stale batch unexpectedly published")
	}
	current, ok := catalog.GetByRevision("conflict", secondRevision)
	if !ok { t.Fatal("newer snapshot missing after stale batch") }
	if current.SourceVersion != 2 || current.Revision != secondRevision {
		t.Fatalf("stale batch changed current snapshot: source=%d revision=%d", current.SourceVersion, current.Revision)
	}
}


func TestJoinHistogramCompactCountMergePreservesInputsAndSingleFrequency(t *testing.T) {
	existing := []uint64{9, 9, 9, 4, 4, 1}
	removed := map[uint64]uint64{9: 2}
	added := map[uint64]uint64{7: 3}
	got, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
	if err != nil { t.Fatal(err) }
	want := []uint64{9, 7, 7, 7, 4, 4, 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("single-frequency merge = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(existing, []uint64{9, 9, 9, 4, 4, 1}) {
		t.Fatalf("merge mutated existing histogram: %v", existing)
	}
	if !reflect.DeepEqual(removed, map[uint64]uint64{9: 2}) {
		t.Fatalf("merge mutated removed counts: %v", removed)
	}
	if !reflect.DeepEqual(added, map[uint64]uint64{7: 3}) {
		t.Fatalf("merge mutated added counts: %v", added)
	}
}
