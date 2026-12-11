package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
)

func cloneJoinOrderParetoTestStates(source map[string]joinOrderDPState) map[string]joinOrderDPState {
	clone := make(map[string]joinOrderDPState, len(source))
	for key, state := range source {
		if state.distinct != nil {
			state.distinct = cloneJoinOrderParetoUint64Map(state.distinct)
		}
		if state.maxFrequency != nil {
			state.maxFrequency = cloneJoinOrderParetoUint64Map(state.maxFrequency)
		}
		if state.valueFrequency != nil {
			histogram := make(map[string]map[string]uint64, len(state.valueFrequency))
			for field, buckets := range state.valueFrequency {
				if buckets == nil {
					histogram[field] = nil
					continue
				}
				histogram[field] = cloneJoinOrderParetoUint64Map(buckets)
			}
			state.valueFrequency = histogram
		}
		clone[key] = state
	}
	return clone
}

func cloneJoinOrderParetoUint64Map(source map[string]uint64) map[string]uint64 {
	clone := make(map[string]uint64, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

func TestJoinOrderParetoTestStateCloneIsolatesNestedStatistics(t *testing.T) {
	source := map[string]joinOrderDPState{
		"nil_histogram": {},
		"empty_histogram": {
			distinct: map[string]uint64{"customer": 4},
			maxFrequency: map[string]uint64{"customer": 2},
			valueFrequency: map[string]map[string]uint64{},
		},
		"nil_nested": {
			valueFrequency: map[string]map[string]uint64{"customer": nil},
		},
		"populated": {
			distinct: map[string]uint64{"customer": 4},
			maxFrequency: map[string]uint64{"customer": 2},
			valueFrequency: map[string]map[string]uint64{
				"customer": {"north": 7, "south": 3},
			},
		},
	}

	clone := cloneJoinOrderParetoTestStates(source)
	clone["empty_histogram"].distinct["customer"] = 99
	clone["empty_histogram"].maxFrequency["customer"] = 99
	clone["populated"].valueFrequency["customer"]["north"] = 99
	clone["populated"].valueFrequency["customer"]["west"] = 1
	clone["populated"].valueFrequency["new_field"] = map[string]uint64{"east": 1}

	if source["empty_histogram"].distinct["customer"] != 4 {
		t.Fatal("clone shares the distinct map with its source")
	}
	if source["empty_histogram"].maxFrequency["customer"] != 2 {
		t.Fatal("clone shares the maxFrequency map with its source")
	}
	if source["populated"].valueFrequency["customer"]["north"] != 7 {
		t.Fatal("clone shares a nested histogram bucket map with its source")
	}
	if _, ok := source["populated"].valueFrequency["customer"]["west"]; ok {
		t.Fatal("adding a cloned bucket changed the source histogram")
	}
	if _, ok := source["populated"].valueFrequency["new_field"]; ok {
		t.Fatal("adding a cloned histogram field changed the source")
	}
	if source["nil_histogram"].valueFrequency != nil {
		t.Fatal("cloning changed a nil outer histogram")
	}
	if source["empty_histogram"].valueFrequency == nil || len(source["empty_histogram"].valueFrequency) != 0 {
		t.Fatal("cloning changed an empty outer histogram")
	}
	if source["nil_nested"].valueFrequency["customer"] != nil {
		t.Fatal("cloning changed a nil nested histogram")
	}
}

func joinOrderParetoTestSignatures(states map[string]joinOrderDPState) []string {
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestJoinOrderAdaptiveParetoDispatcherMatchesPairwiseReference(t *testing.T) {
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}

	for seed := uint64(1); seed <= 120; seed++ {
		rng := seed
		count := 2 + int(next(&rng)%63)
		input := make(map[string]joinOrderDPState, count)
		for i := 0; i < count; i++ {
			// Rotate compatibility shapes so generated batches exercise
			// homogeneous and partitionable frontiers.
			shape := int(next(&rng) % 4)
			keyCount := 1 + shape%3
			distinct := make(map[string]uint64, keyCount)
			maxFrequency := make(map[string]uint64, keyCount)
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("k%d", keyIndex)
				distinct[key] = 1 + next(&rng)%100
				maxFrequency[key] = 1 + next(&rng)%30
			}
			valueFrequency := map[string]map[string]uint64(nil)
			if shape%2 == 0 {
				valueFrequency = map[string]map[string]uint64{
					"exact": {"a": 7, "b": 3},
				}
			}
			state := joinOrderDPState{
				rows: 1 + next(&rng)%1000,
				work: 1 + next(&rng)%5000,
				feedbackApplied: shape == 3 || next(&rng)%3 == 0,
				heuristic: next(&rng)%4 == 0,
				distinct: distinct,
				maxFrequency: maxFrequency,
				valueFrequency: valueFrequency,
			}
			input[fmt.Sprintf("seed_%03d_state_%03d", seed, i)] = state
		}

		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)

		got := cloneJoinOrderParetoTestStates(input)
		strategy := pruneJoinOrderDominatedStatesAdaptive(got, nil)
		if actual, expected := joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want); !reflect.DeepEqual(actual, expected) {
			t.Fatalf("seed=%d strategy=%d: adaptive frontier differs from pairwise reference: got=%v want=%v",
				seed, strategy, actual, expected)
		}
	}
}

func TestJoinOrderParetoImplementationsMatchPairwiseOracle(t *testing.T) {
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(states, nil)
		}},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
		}},
		{name: "measured_batch", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesMeasured(states, nil)
		}},
		{name: "summarized_batch", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesSummarizedBatch(states, nil)
		}},
		{name: "flat_partitioned", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesFlatPartitioned(states, nil)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(states, nil)
		}},
	}
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}
	for seed := uint64(1); seed <= 300; seed++ {
		rng := seed
		count := 2 + int(next(&rng)%95)
		input := make(map[string]joinOrderDPState, count)
		for i := 0; i < count; i++ {
			// Small value domains deliberately create ties and duplicate
			// statistical profiles, not just continuously distributed values.
			// Each candidate receives independently sparse statistic domains.
			// This stresses compatibility partitioning when key sets differ,
			// including empty maps and histogram buckets with different shapes.
			distinct := make(map[string]uint64)
			for keyIndex := 0; keyIndex < 5; keyIndex++ {
				if next(&rng)%3 == 0 {
					distinct[fmt.Sprintf("d%d", keyIndex)] = next(&rng)%8
				}
			}
			maxFrequency := make(map[string]uint64)
			for keyIndex := 0; keyIndex < 5; keyIndex++ {
				if next(&rng)%3 == 0 {
					maxFrequency[fmt.Sprintf("m%d", keyIndex)] = next(&rng)%8
				}
			}
			histogram := make(map[string]map[string]uint64)
			histogramCount := int(next(&rng)%4)
			for histogramIndex := 0; histogramIndex < histogramCount; histogramIndex++ {
				buckets := make(map[string]uint64)
				bucketCount := int(next(&rng)%5)
				for bucketIndex := 0; bucketIndex < bucketCount; bucketIndex++ {
					buckets[fmt.Sprintf("v%d", bucketIndex)] = next(&rng)%5
				}
				histogram[fmt.Sprintf("h%d", histogramIndex)] = buckets
			}
			if next(&rng)%4 == 0 {
				histogram = nil
			}
			state := joinOrderDPState{
				rows: next(&rng)%20,
				work: next(&rng)%20,
				heuristic: next(&rng)%2 == 0,
				feedbackApplied: next(&rng)%2 == 0,
				distinct: distinct,
				maxFrequency: maxFrequency,
				valueFrequency: histogram,
			}
			// Periodically duplicate an earlier complete state to exercise
			// strict (rather than non-strict) dominance semantics.
			if i > 0 && i%7 == 0 {
				state = input[fmt.Sprintf("state_%03d", i-1)]
			}
			input[fmt.Sprintf("state_%03d", i)] = state
		}
		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)
		expected := joinOrderParetoTestSignatures(want)
		for _, strategy := range strategies {
			got := cloneJoinOrderParetoTestStates(input)
			strategy.prune(got)
			if actual := joinOrderParetoTestSignatures(got); !reflect.DeepEqual(actual, expected) {
				t.Fatalf("seed=%d strategy=%s: frontier mismatch: got=%v want=%v", seed, strategy.name, actual, expected)
			}
		}
	}
}

func TestJoinOrderParetoCompatibilityGroupsAreCompleteAndDeterministic(t *testing.T) {
 states := makeJoinOrderParetoBenchmarkStates(joinOrderParetoPartitionThreshold + 9)
 for i := 0; i < 6; i++ {
  state := states[fmt.Sprintf("state-%05d", i)]
  state.feedbackApplied = i%2 == 0
  state.valueFrequency = map[string]map[string]uint64{"hist": {"x": uint64(i%3 + 1)}}
  states[fmt.Sprintf("grouped-%02d", i)] = state
 }
 first := buildJoinOrderParetoCompatibilityGroups(states)
 second := buildJoinOrderParetoCompatibilityGroups(states)
 if len(first.byKey) != joinOrderParetoCompatibilityGroupCount(states) {
  t.Fatalf("group count=%d, helper reports %d", len(first.byKey), joinOrderParetoCompatibilityGroupCount(states))
 }
 if !reflect.DeepEqual(first.ordered, second.ordered) { t.Fatal("compatibility group order is not deterministic") }
 seen := make(map[string]bool, len(states))
 for _, group := range first.ordered {
  keys := first.byKey[group]
  if !sort.StringsAreSorted(keys) { t.Fatalf("group keys are not sorted: %v", keys) }
  for _, key := range keys {
   if seen[key] { t.Fatalf("candidate %q appears in multiple groups", key) }
   seen[key] = true
  }
 }
 if len(seen) != len(states) { t.Fatalf("grouped %d candidates, want %d", len(seen), len(states)) }
 want := cloneJoinOrderParetoTestStates(states)
 pruneJoinOrderDominatedStatesPairwise(want, nil)
 got := cloneJoinOrderParetoTestStates(states)
 stats := new(joinOrderParetoPruneStats)
 strategy := pruneJoinOrderDominatedStatesAdaptive(got, stats)
 if strategy == joinOrderParetoStrategyPartitionedIncremental && stats.Groups != len(first.byKey) {
  t.Fatalf("adaptive recorded %d groups, built %d", stats.Groups, len(first.byKey))
 }
 if !reflect.DeepEqual(joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want)) {
  t.Fatal("reused compatibility groups changed the Pareto frontier")
 }
}
func TestJoinOrderAdaptiveParetoDispatcherSelectsEveryStrategy(t *testing.T) {
	small := makeJoinOrderParetoBenchmarkStates(joinOrderParetoPartitionThreshold)
	if got := selectJoinOrderParetoPruneStrategy(len(small), joinOrderParetoCompatibilityGroupCount(small)); got != joinOrderParetoStrategyPairwise {
		t.Fatalf("small frontier selected strategy %d, want pairwise", got)
	}

	homogeneous := makeJoinOrderParetoBenchmarkStates(joinOrderParetoPartitionThreshold + 1)
	if got := selectJoinOrderParetoPruneStrategy(len(homogeneous), joinOrderParetoCompatibilityGroupCount(homogeneous)); got != joinOrderParetoStrategyIncremental {
		t.Fatalf("homogeneous frontier selected strategy %d, want incremental", got)
	}

	mixed := make(map[string]joinOrderDPState, joinOrderParetoPartitionThreshold+1)
	for i := 0; i < joinOrderParetoPartitionThreshold+1; i++ {
		state := joinOrderDPState{
			rows: uint64(i + 1), work: uint64(i + 1),
			distinct: map[string]uint64{"k": uint64(i + 1)},
			maxFrequency: map[string]uint64{"k": 1},
		}
		if i%2 == 0 {
			state.valueFrequency = map[string]map[string]uint64{"k": {"a": 1}}
		}
		mixed[fmt.Sprintf("mixed_%03d", i)] = state
	}
	if got := selectJoinOrderParetoPruneStrategy(len(mixed), joinOrderParetoCompatibilityGroupCount(mixed)); got != joinOrderParetoStrategyPartitionedIncremental {
		t.Fatalf("mixed frontier selected strategy %d, want partitioned incremental", got)
	}
}

func TestJoinOrderDominanceCheckOrderingMatchesMeasuredReference(t *testing.T) {
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}
	states := make([]joinOrderDPState, 256)
	seed := uint64(0x5eed)
	for i := range states {
		distinctCount := int(next(&seed) % 6)
		maxFrequencyCount := int(next(&seed) % 6)
		histogramCount := int(next(&seed) % 6)
		state := joinOrderDPState{
			rows: next(&seed) % 100,
			work: next(&seed) % 100,
			heuristic: next(&seed)%2 == 0,
			feedbackApplied: next(&seed)%2 == 0,
			distinct: make(map[string]uint64, distinctCount),
			maxFrequency: make(map[string]uint64, maxFrequencyCount),
			valueFrequency: make(map[string]map[string]uint64, histogramCount),
		}
		for j := 0; j < distinctCount; j++ {
			state.distinct[fmt.Sprintf("d%d", j)] = next(&seed) % 20
		}
		for j := 0; j < maxFrequencyCount; j++ {
			state.maxFrequency[fmt.Sprintf("m%d", j)] = next(&seed) % 20
		}
		for j := 0; j < histogramCount; j++ {
			bucketCount := int(next(&seed) % 5)
			buckets := make(map[string]uint64, bucketCount)
			for k := 0; k < bucketCount; k++ {
				buckets[fmt.Sprintf("v%d", k)] = next(&seed) % 10
			}
			state.valueFrequency[fmt.Sprintf("h%d", j)] = buckets
		}
		states[i] = state
	}
	for i := range states {
		for j := range states {
			got := joinOrderDPStateDominates(states[i], states[j])
			want := joinOrderDPStateDominatesMeasured(states[i], states[j], nil)
			if got != want {
				t.Fatalf("dominance mismatch for pair (%d,%d): reordered=%t reference=%t", i, j, got, want)
			}
		}
	}
}

func TestJoinOrderDominanceStatisticsShapeBenchmarksExerciseDeepChecks(t *testing.T) {
	profiles := []struct {
		name string
		distinctKeys, maxFrequencyKeys, histogramKeys, bucketsPerHistogram int
	}{
		{name: "distinct_heavy", distinctKeys: 256, maxFrequencyKeys: 64, histogramKeys: 64, bucketsPerHistogram: 4},
		{name: "max_frequency_heavy", distinctKeys: 64, maxFrequencyKeys: 256, histogramKeys: 64, bucketsPerHistogram: 4},
		{name: "many_histogram_maps", distinctKeys: 64, maxFrequencyKeys: 64, histogramKeys: 256, bucketsPerHistogram: 4},
		{name: "few_wide_histograms", distinctKeys: 64, maxFrequencyKeys: 64, histogramKeys: 2, bucketsPerHistogram: 512},
	}
	for _, profile := range profiles {
		left, right := makeJoinOrderDominanceBenchmarkPair(profile.distinctKeys, profile.maxFrequencyKeys, profile.histogramKeys, profile.bucketsPerHistogram)
		got := joinOrderDPStateDominates(left, right)
		want := joinOrderDPStateDominatesMeasured(left, right, nil)
		if !got || got != want {
			t.Fatalf("%s: reordered=%t reference=%t, want both true", profile.name, got, want)
		}
	}
}

func TestJoinOrderSummarizedDominanceMatchesMeasuredReference(t *testing.T) {
	states := makeJoinOrderParetoBenchmarkStates(256)
	keys := make([]string, 0, len(states))
	for key := range states { keys = append(keys, key) }
	sort.Strings(keys)
	summaries := make([]joinOrderDPStateSummary, len(keys))
	for i, key := range keys { summaries[i] = summarizeJoinOrderDPState(states[key]) }
	for i, leftKey := range keys {
		for j, rightKey := range keys {
			got := joinOrderDPStateDominatesSummarized(states[leftKey], states[rightKey], summaries[i], summaries[j])
			want := joinOrderDPStateDominatesMeasured(states[leftKey], states[rightKey], nil)
			if got != want { t.Fatalf("summary dominance mismatch for %s -> %s: got %t want %t", leftKey, rightKey, got, want) }
		}
	}
}

func TestJoinOrderStateSummaryCountsNestedHistogramBuckets(t *testing.T) {
	state := joinOrderDPState{
		distinct: map[string]uint64{"a": 1, "b": 2},
		maxFrequency: map[string]uint64{"a": 3},
		valueFrequency: map[string]map[string]uint64{
			"a": {"x": 1, "y": 2},
			"b": {"z": 3},
		},
	}
	summary := summarizeJoinOrderDPState(state)
	if summary.distinctEntries != 2 || summary.maxFrequencyEntries != 1 || summary.histogramMaps != 2 || summary.histogramBuckets != 3 {
		t.Fatalf("unexpected state summary: %+v", summary)
	}
}

func TestJoinOrderSummarizedDominanceMatchesWideHistogramShapes(t *testing.T) {
	profiles := []struct {
		name string
		distinctKeys, maxFrequencyKeys, histogramKeys, bucketsPerHistogram int
	}{
		{name: "tiny_histogram", distinctKeys: 64, maxFrequencyKeys: 64, histogramKeys: 2, bucketsPerHistogram: 1},
		{name: "wide_histogram", distinctKeys: 64, maxFrequencyKeys: 64, histogramKeys: 2, bucketsPerHistogram: 512},
		{name: "many_narrow_histograms", distinctKeys: 64, maxFrequencyKeys: 64, histogramKeys: 256, bucketsPerHistogram: 4},
	}
	for _, profile := range profiles {
		left, right := makeJoinOrderDominanceBenchmarkPair(profile.distinctKeys, profile.maxFrequencyKeys, profile.histogramKeys, profile.bucketsPerHistogram)
		leftSummary := summarizeJoinOrderDPState(left)
		rightSummary := summarizeJoinOrderDPState(right)
		got := joinOrderDPStateDominatesSummarized(left, right, leftSummary, rightSummary)
		want := joinOrderDPStateDominatesMeasured(left, right, nil)
		if got != want { t.Fatalf("%s: summarized=%t reference=%t", profile.name, got, want) }
		if !got { t.Fatalf("%s: benchmark pair should exercise full dominance", profile.name) }
	}
}

func TestJoinOrderStateSummaryPrecomputesStableDominanceCheckOrder(t *testing.T) {
	tests := []struct {
		name string
		state joinOrderDPState
		want [3]uint8
	}{
		{
			name: "histogram first",
			state: joinOrderDPState{
				distinct: map[string]uint64{"a": 1, "b": 2, "c": 3},
				maxFrequency: map[string]uint64{"a": 1},
				valueFrequency: map[string]map[string]uint64{"h": {"x": 1}},
			},
			want: [3]uint8{1, 2, 0},
		},
		{
			name: "stable ties",
			state: joinOrderDPState{
				distinct: map[string]uint64{"a": 1},
				maxFrequency: map[string]uint64{"a": 1},
				valueFrequency: map[string]map[string]uint64{"h": {}},
			},
			want: [3]uint8{0, 1, 2},
		},
		{
			name: "many narrow histograms",
			state: joinOrderDPState{
				distinct: map[string]uint64{"a": 1, "b": 2},
				maxFrequency: map[string]uint64{"a": 1, "b": 2, "c": 3},
				valueFrequency: map[string]map[string]uint64{
					"h1": {"x": 1}, "h2": {"x": 1}, "h3": {"x": 1}, "h4": {"x": 1},
				},
			},
			want: [3]uint8{0, 1, 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary := summarizeJoinOrderDPState(tt.state)
			if summary.dominanceCheckOrder != tt.want {
				t.Fatalf("check order=%v, want %v", summary.dominanceCheckOrder, tt.want)
			}
		})
	}
}

func TestJoinOrderStateSummaryCheckOrderIsSortedForGeneratedShapes(t *testing.T) {
	seed := uint64(0x1321cafe)
	next := func() uint64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return seed
	}
	for sample := 0; sample < 1000; sample++ {
		distinctCount := int(next() % 33)
		maxFrequencyCount := int(next() % 33)
		histogramCount := int(next() % 33)
		state := joinOrderDPState{
			distinct: make(map[string]uint64, distinctCount),
			maxFrequency: make(map[string]uint64, maxFrequencyCount),
			valueFrequency: make(map[string]map[string]uint64, histogramCount),
		}
		for i := 0; i < distinctCount; i++ {
			state.distinct[fmt.Sprintf("d%d", i)] = uint64(i + 1)
		}
		for i := 0; i < maxFrequencyCount; i++ {
			state.maxFrequency[fmt.Sprintf("m%d", i)] = uint64(i + 1)
		}
		for i := 0; i < histogramCount; i++ {
			bucketCount := int(next() % 17)
			buckets := make(map[string]uint64, bucketCount)
			for j := 0; j < bucketCount; j++ {
				buckets[fmt.Sprintf("v%d", j)] = uint64(j + 1)
			}
			state.valueFrequency[fmt.Sprintf("h%d", i)] = buckets
		}

		summary := summarizeJoinOrderDPState(state)
		costs := [3]int{
			summary.distinctEntries,
			summary.maxFrequencyEntries,
			summary.histogramBuckets + summary.histogramMaps,
		}
		for i := 1; i < len(summary.dominanceCheckOrder); i++ {
			previous := summary.dominanceCheckOrder[i-1]
			current := summary.dominanceCheckOrder[i]
			if costs[previous] > costs[current] {
				t.Fatalf("sample %d: check order %v is not cost-sorted: costs=%v", sample, summary.dominanceCheckOrder, costs)
			}
			if costs[previous] == costs[current] && previous > current {
				t.Fatalf("sample %d: equal-cost order is unstable: order=%v costs=%v", sample, summary.dominanceCheckOrder, costs)
			}
		}
	}
}

func TestJoinOrderCompactFrontierEntriesMatchMeasuredReference(t *testing.T) {
	fixtures := []map[string]joinOrderDPState{
		{},
		makeJoinOrderParetoBenchmarkStates(1),
		makeJoinOrderParetoBenchmarkStates(32),
		makeJoinOrderParetoBenchmarkStates(128),
		makeJoinOrderParetoBenchmarkStates(256),
	}
	for fixtureIndex, fixture := range fixtures {
		reference := cloneJoinOrderParetoTestStates(fixture)
		pruneJoinOrderDominatedStatesMeasured(reference, nil)
		want := joinOrderParetoTestSignatures(reference)

		incremental := cloneJoinOrderParetoTestStates(fixture)
		pruneJoinOrderDominatedStatesIncremental(incremental, nil)
		if got := joinOrderParetoTestSignatures(incremental); !reflect.DeepEqual(got, want) {
			t.Fatalf("fixture %d incremental frontier mismatch: got %v want %v", fixtureIndex, got, want)
		}

		partitioned := cloneJoinOrderParetoTestStates(fixture)
		groups := buildJoinOrderParetoCompatibilityGroups(partitioned)
		pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(partitioned, groups, nil)
		if got := joinOrderParetoTestSignatures(partitioned); !reflect.DeepEqual(got, want) {
			t.Fatalf("fixture %d partitioned frontier mismatch: got %v want %v", fixtureIndex, got, want)
		}
	}
}

func TestJoinOrderParetoSummaryConstructionStats(t *testing.T) {
	fixture := makeJoinOrderParetoBenchmarkStates(96)
	wantMaps, wantBuckets := 0, 0
	for _, state := range fixture {
		wantMaps += len(state.valueFrequency)
		for _, buckets := range state.valueFrequency {
			wantBuckets += len(buckets)
		}
	}

	for _, strategy := range []struct {
		name string
		prune func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
	}{
		{name: "incremental", prune: pruneJoinOrderDominatedStatesIncremental},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
			groups := buildJoinOrderParetoCompatibilityGroups(states)
			pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states, groups, stats)
		}},
	} {
		t.Run(strategy.name, func(t *testing.T) {
			states := cloneJoinOrderParetoTestStates(fixture)
			stats := new(joinOrderParetoPruneStats)
			strategy.prune(states, stats)
			if stats.SummaryBuilds != len(fixture) {
				t.Fatalf("summary builds=%d, want one per candidate (%d)", stats.SummaryBuilds, len(fixture))
			}
			if stats.SummaryHistogramMapsVisited != wantMaps {
				t.Fatalf("histogram maps visited=%d, want %d", stats.SummaryHistogramMapsVisited, wantMaps)
			}
			if stats.SummaryHistogramBucketsCounted != wantBuckets {
				t.Fatalf("histogram buckets counted=%d, want %d", stats.SummaryHistogramBucketsCounted, wantBuckets)
			}
		})
	}
}

func TestJoinOrderNestedFingerprintReturnsTraversalCounts(t *testing.T) {
	fixtures := []map[string]map[string]uint64{
		nil,
		{},
		{"empty": {}},
		{"one": {"a": 1, "b": 2}},
		{"first": {"a": 1}, "second": {"x": 4, "y": 5, "z": 6}},
	}
	for fixtureIndex, fixture := range fixtures {
		wantSum, wantXOR := joinOrderNestedMapKeyFingerprint(fixture)
		gotSum, gotXOR, outerMaps, bucketCount, _, _ := joinOrderNestedMapKeyFingerprintWithCounts(fixture)
		if gotSum != wantSum || gotXOR != wantXOR {
			t.Fatalf("fixture %d fingerprint changed: got=(%d,%d) want=(%d,%d)", fixtureIndex, gotSum, gotXOR, wantSum, wantXOR)
		}
		wantBuckets := 0
		for _, buckets := range fixture {
			wantBuckets += len(buckets)
		}
		if outerMaps != len(fixture) {
			t.Fatalf("fixture %d outer map count=%d, want %d", fixtureIndex, outerMaps, len(fixture))
		}
		if bucketCount != wantBuckets {
			t.Fatalf("fixture %d bucket count=%d, want %d", fixtureIndex, bucketCount, wantBuckets)
		}
	}
}

func TestJoinOrderParetoCostEstimateFingerprintCounts(t *testing.T) {
	states := map[string]joinOrderDPState{
		"empty": {valueFrequency: map[string]map[string]uint64{}},
		"wide": {distinct: map[string]uint64{"d": 1}, maxFrequency: map[string]uint64{"m": 2},
			valueFrequency: map[string]map[string]uint64{"a": {"x": 1, "y": 2}, "b": {"z": 3}}},
	}
	estimate := estimateJoinOrderParetoCost(states)
	wantEntries, wantBuckets := 0, 0
	for _, state := range states {
		wantEntries += len(state.distinct) + len(state.maxFrequency) + len(state.valueFrequency)
		for _, buckets := range state.valueFrequency {
			wantEntries += len(buckets)
			wantBuckets += len(buckets)
		}
	}
	if estimate.FingerprintEntries != wantEntries {
		t.Fatalf("fingerprint entries=%d, want %d", estimate.FingerprintEntries, wantEntries)
	}
	if estimate.FingerprintBuckets != wantBuckets {
		t.Fatalf("fingerprint buckets=%d, want %d", estimate.FingerprintBuckets, wantBuckets)
	}
}

func TestJoinOrderPartitionedFrontierReusesBufferAcrossSingletonGroups(t *testing.T) {
	states := make(map[string]joinOrderDPState, 64)
	for i := 0; i < 64; i++ {
		key := fmt.Sprintf("candidate-%03d", i)
		distinctKey := fmt.Sprintf("distinct-%03d", i)
		states[key] = joinOrderDPState{
			distinct: map[string]uint64{distinctKey: uint64(i + 1)},
			work: uint64(i + 1),
			rows: uint64(i + 1),
		}
	}
	groups := buildJoinOrderParetoCompatibilityGroups(states)
	if len(groups.byKey) != len(states) {
		t.Fatalf("fixture groups=%d, want %d singleton groups", len(groups.byKey), len(states))
	}
	stats := &joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states, groups, stats)
	if len(states) != 64 {
		t.Fatalf("pruning changed singleton groups: retained %d candidates", len(states))
	}
	if stats.FrontierBufferAllocations != 1 {
		t.Fatalf("frontier buffer allocations=%d, want 1 for %d singleton groups", stats.FrontierBufferAllocations, len(groups.byKey))
	}
}

func TestJoinOrderParetoBenchmarkShapesRemainDifferentiallyEquivalent(t *testing.T) {
	for _, shape := range []struct {
		name string
		groupCount int
	}{
		{name: "homogeneous", groupCount: 1},
		{name: "partitioned_4", groupCount: 4},
		{name: "partitioned_16", groupCount: 16},
	} {
		t.Run(shape.name, func(t *testing.T) {
			input := makeJoinOrderParetoPartitionedBenchmarkStates(96, shape.groupCount)
			groups := buildJoinOrderParetoCompatibilityGroups(input)
			if len(groups.byKey) != shape.groupCount {
				t.Fatalf("compatibility groups=%d, want %d", len(groups.byKey), shape.groupCount)
			}
			reference := cloneJoinOrderParetoTestStates(input)
			pruneJoinOrderDominatedStatesPairwise(reference, nil)
			for _, strategy := range []struct {
				name string
				prune func(map[string]joinOrderDPState)
			}{
				{name: "incremental", prune: func(states map[string]joinOrderDPState) {
					pruneJoinOrderDominatedStatesIncremental(states, nil)
				}},
				{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
					pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
				}},
				{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
					pruneJoinOrderDominatedStatesAdaptive(states, nil)
				}},
			} {
				t.Run(strategy.name, func(t *testing.T) {
					got := cloneJoinOrderParetoTestStates(input)
					strategy.prune(got)
					if !reflect.DeepEqual(joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(reference)) {
						t.Fatalf("retained keys differ from pairwise reference: got=%v want=%v", joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(reference))
					}
				})
			}
		})
	}
}

func TestJoinOrderParetoStageBenchmarkFixturesCoverNestedHistogramShapes(t *testing.T) {
	for _, shape := range []struct {
		name string
		groupCount int
	}{
		{name: "homogeneous", groupCount: 1},
		{name: "partitioned_4", groupCount: 4},
		{name: "partitioned_16", groupCount: 16},
	} {
		t.Run(shape.name, func(t *testing.T) {
			states := makeJoinOrderParetoPartitionedBenchmarkStates(96, shape.groupCount)
			groups := buildJoinOrderParetoCompatibilityGroups(states)
			if len(groups.byKey) != shape.groupCount {
				t.Fatalf("compatibility groups=%d, want %d", len(groups.byKey), shape.groupCount)
			}
			for key, state := range states {
				if len(state.valueFrequency) != 2 {
					t.Fatalf("state %q has %d nested histogram maps, want 2", key, len(state.valueFrequency))
				}
				bucketCount := 0
				for _, buckets := range state.valueFrequency {
					bucketCount += len(buckets)
				}
				if bucketCount != 16 {
					t.Fatalf("state %q has %d histogram buckets, want 16", key, bucketCount)
				}
			}
		})
	}
}

func TestJoinOrderParetoCompatibilityGroupsSortKeysLocallyAndDeterministically(t *testing.T) {
	input := makeJoinOrderParetoPartitionedBenchmarkStates(257, 16)
	var firstOrdered []joinOrderParetoCompatibilityKey
	for iteration := 0; iteration < 8; iteration++ {
		groups := buildJoinOrderParetoCompatibilityGroups(input)
		if iteration == 0 {
			firstOrdered = append([]joinOrderParetoCompatibilityKey(nil), groups.ordered...)
		} else if !reflect.DeepEqual(groups.ordered, firstOrdered) {
			t.Fatalf("group order changed across builds: iteration=%d", iteration)
		}
		seen := make(map[string]bool, len(input))
		for _, group := range groups.ordered {
			keys, ok := groups.byKey[group]
			if !ok {
				t.Fatalf("ordered group missing from lookup map: %+v", group)
			}
			if !sort.StringsAreSorted(keys) {
				t.Fatalf("candidate keys are not sorted within group: %v", keys)
			}
			for _, key := range keys {
				if seen[key] {
					t.Fatalf("candidate %q appears in more than one compatibility group", key)
				}
				seen[key] = true
			}
		}
		if len(seen) != len(input) {
			t.Fatalf("grouped %d candidates, want %d", len(seen), len(input))
		}
	}
}

func TestJoinOrderMeasuredCompatibilityGroupingCountersMatchBuiltGroups(t *testing.T) {
	states := makeJoinOrderParetoPartitionedBenchmarkStates(192, 12)
	stats := &joinOrderParetoPruneStats{}
	groups := buildJoinOrderParetoCompatibilityGroupsMeasured(states, stats)
	if stats.FingerprintEntries == 0 {
		t.Fatal("measured group builder did not count fingerprint entries")
	}
	wantEntries, wantBuckets := 0, 0
	for _, state := range states {
		wantEntries += len(state.distinct) + len(state.maxFrequency) + len(state.valueFrequency)
		for _, buckets := range state.valueFrequency {
			wantEntries += len(buckets)
			wantBuckets += len(buckets)
		}
	}
	if stats.FingerprintEntries != wantEntries {
		t.Fatalf("fingerprint entries=%d, want %d", stats.FingerprintEntries, wantEntries)
	}
	if stats.FingerprintBuckets != wantBuckets {
		t.Fatalf("fingerprint buckets=%d, want %d", stats.FingerprintBuckets, wantBuckets)
	}
	if len(groups.byKey) != 12 {
		t.Fatalf("compatibility groups=%d, want 12", len(groups.byKey))
	}
	if stats.SortComparisons == 0 {
		t.Fatal("measured group builder did not count ordering comparisons")
	}
}


func TestJoinOrderFlatCompatibilityGroupsMatchMapBackedGroups(t *testing.T) {
	for _, fixture := range []struct { size, groupCount int }{
		{64, 1}, {96, 4}, {192, 16}, {257, 64},
	} {
		states := makeJoinOrderParetoPartitionedBenchmarkStates(fixture.size, fixture.groupCount)
		want := buildJoinOrderParetoCompatibilityGroups(states)
		stats := new(joinOrderParetoPruneStats)
		got := buildJoinOrderParetoFlatCompatibilityGroups(states, stats)
		if len(got.groups) != len(want.ordered) || len(got.entries) != len(states) {
			t.Fatalf("n=%d groups=%d: flat groups=%d entries=%d; map groups=%d candidates=%d",
				fixture.size, fixture.groupCount, len(got.groups), len(got.entries), len(want.ordered), len(states))
		}
		for groupIndex, flatGroup := range got.groups {
			if flatGroup.key != want.ordered[groupIndex] {
				t.Fatalf("n=%d groups=%d: group %d key differs: got=%+v want=%+v",
					fixture.size, fixture.groupCount, groupIndex, flatGroup.key, want.ordered[groupIndex])
			}
			wantKeys := want.byKey[flatGroup.key]
			if flatGroup.end-flatGroup.start != len(wantKeys) {
				t.Fatalf("n=%d groups=%d: group %d width=%d want=%d",
					fixture.size, fixture.groupCount, groupIndex, flatGroup.end-flatGroup.start, len(wantKeys))
			}
			for offset, wantKey := range wantKeys {
				gotEntry := got.entries[flatGroup.start+offset]
				if gotEntry.key != wantKey || gotEntry.groupKey != flatGroup.key {
					t.Fatalf("n=%d groups=%d: group %d member %d got=(%q,%+v) want=%q",
						fixture.size, fixture.groupCount, groupIndex, offset, gotEntry.key, gotEntry.groupKey, wantKey)
				}
			}
		}
		if stats.Candidates != len(states) || stats.Groups != len(want.ordered) ||
			stats.GroupedCandidates != len(states) || stats.SummaryBuilds != len(states) {
			t.Fatalf("n=%d groups=%d: unexpected flat build stats: %+v", fixture.size, fixture.groupCount, stats)
		}
	}
}

func TestJoinOrderFlatPartitionedPruningMatchesPairwiseOracle(t *testing.T) {
	for _, fixture := range []struct { size, groupCount int }{
		{64, 1}, {96, 4}, {192, 16}, {257, 64},
	} {
		input := makeJoinOrderParetoPartitionedBenchmarkStates(fixture.size, fixture.groupCount)
		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)
		got := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesFlatPartitioned(got, nil)
		if !reflect.DeepEqual(joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want)) {
			t.Fatalf("n=%d groups=%d: flat frontier differs from pairwise oracle: got=%v want=%v",
				fixture.size, fixture.groupCount, joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want))
		}
	}
}

func BenchmarkJoinOrderParetoFlatPartitionedPruning(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		for _, groupCount := range []int{1, 16, 64} {
			input := makeJoinOrderParetoPartitionedBenchmarkStates(size, groupCount)
			for _, strategy := range []struct {
				name string
				prune func(map[string]joinOrderDPState)
			}{
				{name: "map_partitioned", prune: func(states map[string]joinOrderDPState) {
					pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
				}},
				{name: "flat_partitioned", prune: func(states map[string]joinOrderDPState) {
					pruneJoinOrderDominatedStatesFlatPartitioned(states, nil)
				}},
			} {
				b.Run(fmt.Sprintf("n=%d/groups=%d/%s", size, groupCount, strategy.name), func(b *testing.B) {
					b.ReportAllocs()
					sink := 0
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderParetoTestStates(input)
						b.StartTimer()
						strategy.prune(states)
						sink += len(states)
					}
					joinOrderParetoPruningBenchmarkSink = sink
				})
			}
		}
	}
}


func TestJoinOrderFlatPartitionedRandomizedLargeFrontiersMatchPairwiseOracle(t *testing.T) {
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}
	for seed := uint64(1); seed <= 48; seed++ {
		rng := seed * 7919
		size := 257 + int(next(&rng)%96)
		groupCount := 1 + int(next(&rng)%80)
		input := makeJoinOrderParetoPartitionedBenchmarkStates(size, groupCount)
		// Perturb scalar costs without changing compatibility fingerprints.
		for key, state := range input {
			state.rows += next(&rng) % 100
			state.work += next(&rng) % 100
			input[key] = state
		}
		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)
		got := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesFlatPartitioned(got, nil)
		if actual, expected := joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want); !reflect.DeepEqual(actual, expected) {
			t.Fatalf("seed=%d size=%d groups=%d: flat frontier differs from pairwise oracle: got=%v want=%v",
				seed, size, groupCount, actual, expected)
		}
	}
}


// TestJoinOrderParetoStrategiesPreserveAccuracyAndCoverageLineages extends
// the strategy differential oracle to every lineage dimension used by the
// production dominance predicate. Earlier generated batches varied feedback
// and heuristic state, but left confidence/evidence/coverage at zero values.
func TestJoinOrderParetoStrategiesPreserveAccuracyAndCoverageLineages(t *testing.T) {
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(states, nil)
		}},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
		}},
		{name: "measured_batch", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesMeasured(states, nil)
		}},
		{name: "summarized_batch", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesSummarizedBatch(states, nil)
		}},
		{name: "flat_partitioned", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesFlatPartitioned(states, nil)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(states, nil)
		}},
	}
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}
	for seed := uint64(1); seed <= 240; seed++ {
		rng := seed * 0x9e3779b97f4a7c15
		count := 18 + int(next(&rng)%47)
		input := make(map[string]joinOrderDPState, count)
		histogramShapeCounts := [8]int{}
		for i := 0; i < count; i++ {
			lineage := next(&rng) % 5
			coverage := next(&rng) % 4
			// Cycle through every histogram shape in each batch so coverage is
			// deterministic rather than depending on the PRNG visiting all cases.
			histogramShape := uint64(i % 8)
			histogramShapeCounts[histogramShape]++
			var valueFrequency map[string]map[string]uint64
			switch histogramShape {
			case 0:
				// Nil outer histogram.
				valueFrequency = nil
			case 1:
				// Present but empty outer histogram.
				valueFrequency = map[string]map[string]uint64{}
			case 2:
				// Empty nested histogram.
				valueFrequency = map[string]map[string]uint64{"customer": {}}
			case 3:
				// Single bucket.
				valueFrequency = map[string]map[string]uint64{"customer": {"north": 10}}
			case 4:
				// Two distributions with the same total frequency are deliberately
				// represented separately (7/3 versus 3/7) across generated states.
				valueFrequency = map[string]map[string]uint64{"customer": {"north": 7, "south": 3}}
			case 5:
				valueFrequency = map[string]map[string]uint64{"customer": {"north": 3, "south": 7}}
			case 6:
				valueFrequency = map[string]map[string]uint64{
					"customer": {"north": 2, "south": 3, "west": 5},
				}
			case 7:
				// Multiple histogram fields with different bucket counts.
				valueFrequency = map[string]map[string]uint64{
					"customer": {"north": 4, "south": 6},
					"region": {"east": 5},
				}
			}
			state := joinOrderDPState{
				rows: 1 + next(&rng)%100,
				work: 1 + next(&rng)%500,
				feedbackApplied: next(&rng)%3 == 0,
				heuristic: next(&rng)%4 == 0,
				confidenceLineage: uint16(lineage),
				evidenceLineage: next(&rng) % 7,
				coverageLineage: fmt.Sprintf("coverage-%d", coverage),
				distinct: map[string]uint64{
					"customer": 1 + next(&rng)%30,
					"region": 1 + next(&rng)%12,
				},
				maxFrequency: map[string]uint64{
					"customer": 1 + next(&rng)%9,
					"region": 1 + next(&rng)%6,
				},
				valueFrequency: valueFrequency,
			}
			input[fmt.Sprintf("lineage_%03d_state_%03d", seed, i)] = state
		}
		for shape, occurrences := range histogramShapeCounts {
			if occurrences < 2 {
				t.Fatalf("seed=%d histogram shape %d appeared %d times; want at least 2",
					seed, shape, occurrences)
			}
		}

		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)
		expected := joinOrderParetoTestSignatures(want)
		for _, strategy := range strategies {
			got := cloneJoinOrderParetoTestStates(input)
			strategy.prune(got)
			if actual := joinOrderParetoTestSignatures(got); !reflect.DeepEqual(actual, expected) {
				t.Fatalf("seed=%d strategy=%s: lineage-aware frontier mismatch: got=%v want=%v",
					seed, strategy.name, actual, expected)
			}
		}
	}
}
