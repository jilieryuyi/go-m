package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestJoinOrderDPStateDominanceRequiresAllModeledDimensions(t *testing.T) {
	exactBuckets := map[string]map[string]uint64{"orders.customer": {"cust-1": 7, "cust-2": 3}}
	best := joinOrderDPState{
		work: 10, rows: 10,
		distinct: map[string]uint64{"orders.customer": 100, "orders.region": 20},
		maxFrequency: map[string]uint64{"orders.customer": 2, "orders.region": 3},
		valueFrequency: exactBuckets,
	}
	worse := joinOrderDPState{
		work: 12, rows: 20,
		distinct: map[string]uint64{"orders.customer": 80, "orders.region": 10},
		maxFrequency: map[string]uint64{"orders.customer": 4, "orders.region": 5},
		valueFrequency: exactBuckets,
	}
	if !joinOrderDPStateDominates(best, worse) {
		t.Fatal("expected lower-work/lower-row/higher-NDV/lower-skew state to dominate")
	}
	if joinOrderDPStateDominates(worse, best) {
		t.Fatal("worse state unexpectedly dominates best state")
	}

	// A state can be cheaper and smaller but have less NDV; it is not
	// comparable because the NDV difference can change a later equality join.
	incomparable := joinOrderDPState{
		work: 8, rows: 5,
		distinct: map[string]uint64{"orders.customer": 50, "orders.region": 30},
		maxFrequency: map[string]uint64{"orders.customer": 1, "orders.region": 2},
		valueFrequency: exactBuckets,
	}
	if joinOrderDPStateDominates(best, incomparable) || joinOrderDPStateDominates(incomparable, best) {
		t.Fatal("trade-off state must remain Pareto-incomparable")
	}
}

func TestJoinOrderDPStateDominancePreservesDifferentEvidenceLineages(t *testing.T) {
	base := joinOrderDPState{
		work: 1, rows: 1,
		distinct: map[string]uint64{"k": 10},
		maxFrequency: map[string]uint64{"k": 1},
	}
	feedback := base
	feedback.feedbackApplied = true
	if joinOrderDPStateDominates(base, feedback) || joinOrderDPStateDominates(feedback, base) {
		t.Fatal("feedback and baseline lineages must not dominate each other")
	}
	heuristic := base
	heuristic.heuristic = true
	if joinOrderDPStateDominates(heuristic, base) {
		t.Fatal("heuristic state must not dominate an exact-accuracy state")
	}
	if !joinOrderDPStateDominates(base, heuristic) {
		t.Fatal("otherwise identical exact-accuracy state should dominate heuristic state")
	}
}

func TestPruneJoinOrderDominatedStatesKeepsParetoFrontier(t *testing.T) {
	buckets := map[string]map[string]uint64{"k": {"a": 5, "b": 5}}
	states := map[string]joinOrderDPState{
		"best": {
			work: 10, rows: 10,
			distinct: map[string]uint64{"k": 100},
			maxFrequency: map[string]uint64{"k": 2},
			valueFrequency: buckets,
		},
		"dominated": {
			work: 12, rows: 20,
			distinct: map[string]uint64{"k": 80},
			maxFrequency: map[string]uint64{"k": 4},
			valueFrequency: buckets,
		},
		"tradeoff": {
			work: 8, rows: 5,
			distinct: map[string]uint64{"k": 50},
			maxFrequency: map[string]uint64{"k": 1},
			valueFrequency: buckets,
		},
	}
	pruneJoinOrderDominatedStates(states)
	if _, ok := states["dominated"]; ok {
		t.Fatal("strictly dominated state was retained")
	}
	if _, ok := states["best"]; !ok {
		t.Fatal("Pareto-optimal state was removed")
	}
	if _, ok := states["tradeoff"]; !ok {
		t.Fatal("incomparable trade-off state was removed")
	}
}



func TestJoinOrderParetoGroupingReusesStatisticKeyFingerprints(t *testing.T) {
	states := map[string]joinOrderDPState{
		"first": {
			distinct: map[string]uint64{"a": 1, "b": 2},
			maxFrequency: map[string]uint64{"x": 3},
			valueFrequency: map[string]map[string]uint64{"h": {"v": 4}},
		},
		"second": {
			distinct: map[string]uint64{"a": 2, "b": 3},
			maxFrequency: map[string]uint64{"x": 4},
			valueFrequency: map[string]map[string]uint64{"h": {"v": 5}},
		},
	}
	stats := &joinOrderParetoPruneStats{}
	flat := buildJoinOrderParetoFlatCompatibilityGroups(states, stats)
	if len(flat.entries) != len(states) {
		t.Fatalf("flat entries=%d, want %d", len(flat.entries), len(states))
	}
	if stats.SummaryDistinctKeysFingerprinted != 0 || stats.SummaryMaxFrequencyKeysFingerprinted != 0 {
		t.Fatalf("group construction redundantly fingerprinted statistic keys in summary: distinct=%d max-frequency=%d",
			stats.SummaryDistinctKeysFingerprinted, stats.SummaryMaxFrequencyKeysFingerprinted)
	}
	wantEntries := 0
	for _, state := range states {
		wantEntries += len(state.distinct) + len(state.maxFrequency)
	}
	if stats.FingerprintEntries != wantEntries+4 {
		t.Fatalf("fingerprint entries=%d, want %d (statistic keys plus histogram maps/buckets)",
			stats.FingerprintEntries, wantEntries+4)
	}
	for _, entry := range flat.entries {
		want := summarizeJoinOrderDPState(entry.state)
		if entry.summary.distinctKeySum != want.distinctKeySum ||
			entry.summary.distinctKeyXOR != want.distinctKeyXOR ||
			entry.summary.maxFrequencyKeySum != want.maxFrequencyKeySum ||
			entry.summary.maxFrequencyKeyXOR != want.maxFrequencyKeyXOR {
			t.Fatalf("cached statistic key fingerprints differ for candidate %q", entry.key)
		}
	}
}

func TestJoinOrderParetoFlatPartitionedCompactsFrontierInPlace(t *testing.T) {
	states := make(map[string]joinOrderDPState, 20)
	key := 0
	for group := uint64(1); group <= 4; group++ {
		width := int(group * 2)
		for item := 0; item < width; item++ {
			// Compatibility keys fingerprint the statistics key *shape*, not
			// its values, so groups must differ along a lineage dimension.
			// Confidence lineage is a dominance precondition, so four distinct
			// values yield four incomparable groups.
			// Within a group, item zero has strictly less work and rows than
			// every peer, so exactly one representative must survive.
			states[fmt.Sprintf("g%d-%02d", group, item)] = joinOrderDPState{
				work: 10 + uint64(item), rows: 10 + uint64(item),
				confidenceLineage: uint16(group),
				distinct: map[string]uint64{"group": group * 10},
				maxFrequency: map[string]uint64{"group": 1},
			}
			key++
		}
	}
	if key <= joinOrderParetoPartitionThreshold { t.Fatalf("fixture has %d states; want more than threshold %d", key, joinOrderParetoPartitionThreshold) }
	flat := buildJoinOrderParetoFlatCompatibilityGroups(states, nil)
	for _, entry := range flat.entries {
		original, ok := states[entry.key]
		if !ok { t.Fatalf("flat entry references missing candidate %q", entry.key) }
		if !reflect.DeepEqual(entry.state, original) {
			t.Fatalf("cached state for %q differs from source map state", entry.key)
		}
	}
	stats := &joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesFlatPartitioned(states, stats)
	if stats.Groups != 4 { t.Fatalf("compatibility groups=%d, want 4", stats.Groups) }
	if stats.FrontierBufferAllocations != 0 { t.Fatalf("frontier buffer allocations=%d, want 0 for in-place compaction", stats.FrontierBufferAllocations) }
	if len(states) != 4 { t.Fatalf("retained states=%d, want one representative per compatibility group", len(states)) }
}
