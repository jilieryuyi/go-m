package runtime

import "testing"

func TestJoinOrderParetoCompatibilityGroupsEmptyAndSingleton(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		groups := buildJoinOrderParetoCompatibilityGroups(nil)
		if groups.byKey == nil {
			t.Fatal("empty grouping must return an initialized lookup map")
		}
		if len(groups.byKey) != 0 || len(groups.ordered) != 0 {
			t.Fatalf("empty grouping produced groups: map=%d ordered=%d", len(groups.byKey), len(groups.ordered))
		}

		stats := new(joinOrderParetoPruneStats)
		measured := buildJoinOrderParetoCompatibilityGroupsMeasured(nil, stats)
		if len(measured.byKey) != 0 || len(measured.ordered) != 0 {
			t.Fatalf("measured empty grouping produced groups: map=%d ordered=%d", len(measured.byKey), len(measured.ordered))
		}
		if stats.FingerprintEntries != 0 || stats.FingerprintBuckets != 0 || stats.SortComparisons != 0 {
			t.Fatalf("empty grouping recorded work: %+v", *stats)
		}
	})

	t.Run("singleton", func(t *testing.T) {
		states := map[string]joinOrderDPState{
			"only": {
				distinct: map[string]uint64{"customer": 12, "region": 4},
				maxFrequency: map[string]uint64{"customer": 3},
				valueFrequency: map[string]map[string]uint64{
					"customer": {"alice": 2, "bob": 1},
				},
			},
		}

		plain := buildJoinOrderParetoCompatibilityGroups(states)
		stats := new(joinOrderParetoPruneStats)
		measured := buildJoinOrderParetoCompatibilityGroupsMeasured(states, stats)

		if len(plain.byKey) != 1 || len(plain.ordered) != 1 {
			t.Fatalf("plain singleton grouping has map=%d ordered=%d, want 1 and 1", len(plain.byKey), len(plain.ordered))
		}
		if len(measured.byKey) != 1 || len(measured.ordered) != 1 {
			t.Fatalf("measured singleton grouping has map=%d ordered=%d, want 1 and 1", len(measured.byKey), len(measured.ordered))
		}
		group := plain.ordered[0]
		if got := plain.byKey[group]; len(got) != 1 || got[0] != "only" {
			t.Fatalf("plain singleton group keys=%v, want [only]", got)
		}
		if got := measured.byKey[measured.ordered[0]]; len(got) != 1 || got[0] != "only" {
			t.Fatalf("measured singleton group keys=%v, want [only]", got)
		}
		if stats.FingerprintEntries != 6 || stats.FingerprintBuckets != 2 {
			t.Fatalf("fingerprint counters entries=%d buckets=%d, want 6 and 2", stats.FingerprintEntries, stats.FingerprintBuckets)
		}
		if stats.SortComparisons != 0 {
			t.Fatalf("singleton grouping performed %d sort comparisons, want 0", stats.SortComparisons)
		}
	})
}
