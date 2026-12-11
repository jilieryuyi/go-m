package runtime

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"testing"
)

func TestJoinOrderParetoFingerprintGroupsDoNotAssumeEqualStatisticsValues(t *testing.T) {
	states := map[string]joinOrderDPState{
		"a": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 10, "y": 1},
			maxFrequency: map[string]uint64{"x": 1, "y": 10},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 7, "b": 3},
				"h2": {"c": 4, "d": 6},
			},
		},
		"b": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 1, "y": 10},
			maxFrequency: map[string]uint64{"x": 10, "y": 1},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 3, "b": 7},
				"h2": {"c": 6, "d": 4},
			},
		},
		"c": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 8, "y": 2},
			maxFrequency: map[string]uint64{"x": 2, "y": 8},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 6, "b": 4},
				"h2": {"c": 5, "d": 5},
			},
		},
	}

	groups := buildJoinOrderParetoCompatibilityGroups(states)
	if len(groups.byKey) != 1 {
		t.Fatalf("same-key-set candidates formed %d groups, want 1", len(groups.byKey))
	}
	flatGroups := buildJoinOrderParetoFlatCompatibilityGroups(states, nil)
	if len(flatGroups.groups) != 1 || flatGroups.groups[0].end-flatGroups.groups[0].start != len(states) {
		t.Fatalf("flat fingerprint grouping produced %d groups for %d candidates", len(flatGroups.groups), len(states))
	}
	for leftKey, left := range states {
		for rightKey, right := range states {
			if leftKey == rightKey {
				continue
			}
			if joinOrderDPStateDominates(left, right) {
				t.Fatalf("fixture invalid: %q dominates %q despite conflicting statistics", leftKey, rightKey)
			}
		}
	}

	reference := cloneJoinOrderParetoTestStates(states)
	pruneJoinOrderDominatedStatesPairwise(reference, nil)
	want := joinOrderParetoTestSignatures(reference)
	if len(want) != len(states) {
		t.Fatalf("pairwise fixture retained %d candidates, want all %d", len(want), len(states))
	}

	for _, strategy := range []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "incremental", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(s, nil)
		}},
		{name: "partitioned_incremental", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(s, nil)
		}},
		{name: "flat_partitioned", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesFlatPartitioned(s, nil)
		}},
		{name: "adaptive", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(s, nil)
		}},
	} {
		t.Run(strategy.name, func(t *testing.T) {
			gotStates := cloneJoinOrderParetoTestStates(states)
			strategy.prune(gotStates)
			got := joinOrderParetoTestSignatures(gotStates)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("frontier mismatch: got=%v want=%v", got, want)
			}
		})
	}
}

func TestJoinOrderHistogramContentFingerprintDistinguishesFrequencies(t *testing.T) {
	left := joinOrderDPState{
		valueFrequency: map[string]map[string]uint64{
			"region": {"east": 4, "west": 6},
			"channel": {"web": 3, "store": 7},
		},
	}
	reordered := joinOrderDPState{
		valueFrequency: map[string]map[string]uint64{
			"channel": {"store": 7, "web": 3},
			"region": {"west": 6, "east": 4},
		},
	}
	redistributed := joinOrderDPState{
		valueFrequency: map[string]map[string]uint64{
			"region": {"east": 5, "west": 5},
			"channel": {"web": 3, "store": 7},
		},
	}
	leftSummary := summarizeJoinOrderDPState(left)
	reorderedSummary := summarizeJoinOrderDPState(reordered)
	redistributedSummary := summarizeJoinOrderDPState(redistributed)
	if leftSummary.histogramContentSum != reorderedSummary.histogramContentSum ||
		leftSummary.histogramContentXOR != reorderedSummary.histogramContentXOR {
		t.Fatal("content fingerprint depends on Go map iteration order")
	}
	if leftSummary.histogramContentSum == redistributedSummary.histogramContentSum &&
		leftSummary.histogramContentXOR == redistributedSummary.histogramContentXOR {
		t.Fatal("content fingerprint failed to distinguish changed frequencies")
	}
	if joinOrderDPStateDominatesSummarized(left, redistributed, leftSummary, redistributedSummary) {
		t.Fatal("summarized dominance accepted unequal exact frequency distributions")
	}
	if joinOrderDPStateDominates(left, redistributed) {
		t.Fatal("reference dominance accepted unequal exact frequency distributions")
	}
}

func TestJoinOrderNestedFingerprintPreservesOuterBucketOwnership(t *testing.T) {
	left := map[string]map[string]uint64{
		"region": {"east": 4, "west": 6},
		"channel": {"web": 3, "store": 7},
	}
	reordered := map[string]map[string]uint64{
		"channel": {"store": 7, "web": 3},
		"region": {"west": 6, "east": 4},
	}
	redistributed := map[string]map[string]uint64{
		"region": {"web": 3, "store": 7},
		"channel": {"east": 4, "west": 6},
	}
	leftSum, leftXOR := joinOrderNestedMapKeyFingerprint(left)
	reorderedSum, reorderedXOR := joinOrderNestedMapKeyFingerprint(reordered)
	if leftSum != reorderedSum || leftXOR != reorderedXOR {
		t.Fatalf("fingerprint depends on Go map iteration order: left=(%d,%d) reordered=(%d,%d)", leftSum, leftXOR, reorderedSum, reorderedXOR)
	}
	redistributedSum, redistributedXOR := joinOrderNestedMapKeyFingerprint(redistributed)
	if leftSum == redistributedSum && leftXOR == redistributedXOR {
		t.Fatal("fingerprint failed to encode which outer histogram owns each bucket-key set")
	}
}

func BenchmarkJoinOrderParetoPruningByCompatibilityDensity(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		for _, groups := range []int{1, 16, 64} {
			input := makeFingerprintDensityBenchmarkStates(size, groups)
			b.Run(fmt.Sprintf("n=%d/groups=%d/pairwise", size, groups), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					states := cloneJoinOrderParetoTestStates(input)
					pruneJoinOrderDominatedStatesPairwise(states, nil)
				}
			})
			b.Run(fmt.Sprintf("n=%d/groups=%d/partitioned", size, groups), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					states := cloneJoinOrderParetoTestStates(input)
					pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
				}
			})
		}
	}
}

func makeFingerprintDensityBenchmarkStates(size, groupCount int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, size)
	for i := 0; i < size; i++ {
		group := i % groupCount
		state := joinOrderDPState{
			rows: uint64(1000 + i),
			work: uint64(2000 + (size - i)),
			distinct: make(map[string]uint64, 4),
			maxFrequency: make(map[string]uint64, 4),
			valueFrequency: make(map[string]map[string]uint64, 2),
		}
		for key := 0; key < 4; key++ {
			state.distinct[fmt.Sprintf("g%d-d%d", group, key)] = uint64(i + key + 1)
			state.maxFrequency[fmt.Sprintf("g%d-m%d", group, key)] = uint64(i + key + 1)
		}
		for histogram := 0; histogram < 2; histogram++ {
			buckets := make(map[string]uint64, 8)
			for bucket := 0; bucket < 8; bucket++ {
				buckets[fmt.Sprintf("g%d-h%d-b%d", group, histogram, bucket)] = uint64(i + bucket + 1)
			}
			state.valueFrequency[fmt.Sprintf("g%d-h%d", group, histogram)] = buckets
		}
		states[fmt.Sprintf("candidate-%04d", i)] = state
	}
	return states
}

func TestJoinOrderParetoFlatGroupsUseDeterministicTypedOrdering(t *testing.T) {
	states := makeFingerprintDensityBenchmarkStates(256, 16)
	stats := new(joinOrderParetoPruneStats)
	groups := buildJoinOrderParetoFlatCompatibilityGroups(states, stats)
	if len(groups.entries) != len(states) {
		t.Fatalf("flat grouping returned %d entries, want %d", len(groups.entries), len(states))
	}
	if stats.SummaryBuilds != len(states) {
		t.Fatalf("built %d summaries, want one per candidate (%d)", stats.SummaryBuilds, len(states))
	}
	if stats.SortComparisons == 0 {
		t.Fatal("typed sort did not report any comparisons")
	}
	for i := 1; i < len(groups.entries); i++ {
		previous, current := groups.entries[i-1], groups.entries[i]
		if joinOrderParetoCompatibilityKeyLess(current.groupKey, previous.groupKey) {
			t.Fatalf("entry %d is ordered before its predecessor by compatibility key", i)
		}
		if previous.groupKey == current.groupKey && previous.key >= current.key {
			t.Fatalf("group keys are not strictly ordered: %q then %q", previous.key, current.key)
		}
	}
	for _, group := range groups.groups {
		if group.start < 0 || group.end > len(groups.entries) || group.start >= group.end {
			t.Fatalf("invalid flat group range: %+v", group)
		}
		for i := group.start + 1; i < group.end; i++ {
			if groups.entries[i].groupKey != groups.entries[group.start].groupKey {
				t.Fatalf("group range %+v contains mixed compatibility keys", group)
			}
		}
	}
}

func BenchmarkJoinOrderParetoFlatEntrySort(b *testing.B) {
	states := makeFingerprintDensityBenchmarkStates(1024, 64)
	base := buildJoinOrderParetoFlatCompatibilityGroups(states, nil).entries
	unsorted := append([]joinOrderParetoFlatEntry(nil), base...)
	for left, right := 0, len(unsorted)-1; left < right; left, right = left+1, right-1 {
		unsorted[left], unsorted[right] = unsorted[right], unsorted[left]
	}
	less := func(a, other joinOrderParetoFlatEntry) bool {
		if a.groupKey != other.groupKey {
			return joinOrderParetoCompatibilityKeyLess(a.groupKey, other.groupKey)
		}
		return a.key < other.key
	}
	b.Run("reflection_sort_slice", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			entries := append([]joinOrderParetoFlatEntry(nil), unsorted...)
			sort.Slice(entries, func(i, j int) bool { return less(entries[i], entries[j]) })
			joinOrderParetoPruningBenchmarkSink = len(entries)
		}
	})
	b.Run("typed_slices_sort_func", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			entries := append([]joinOrderParetoFlatEntry(nil), unsorted...)
			slices.SortFunc(entries, func(a, other joinOrderParetoFlatEntry) int {
				if a.groupKey != other.groupKey {
					if joinOrderParetoCompatibilityKeyLess(a.groupKey, other.groupKey) { return -1 }
					return 1
				}
				if a.key < other.key { return -1 }
				if a.key > other.key { return 1 }
				return 0
			})
			joinOrderParetoPruningBenchmarkSink = len(entries)
		}
	})
}

func TestJoinOrderParetoNestedFingerprintKeepsEquivalentKeySetsTogether(t *testing.T) {
	seed := uint64(0x8f31a2c7d94e650b)
	next := func() uint64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return seed
	}
	for sample := 0; sample < 500; sample++ {
		left := joinOrderDPState{
			feedbackApplied: next()%2 == 0,
			distinct: make(map[string]uint64),
			maxFrequency: make(map[string]uint64),
			valueFrequency: make(map[string]map[string]uint64),
		}
		right := joinOrderDPState{
			feedbackApplied: left.feedbackApplied,
			distinct: make(map[string]uint64),
			maxFrequency: make(map[string]uint64),
			valueFrequency: make(map[string]map[string]uint64),
		}
		for key := 0; key < 12; key++ {
			name := fmt.Sprintf("d%d", key)
			if next()%3 != 0 {
				left.distinct[name] = next()%100
				right.distinct[name] = next()%100
			}
			name = fmt.Sprintf("m%d", key)
			if next()%3 != 0 {
				left.maxFrequency[name] = next()%100
				right.maxFrequency[name] = next()%100
			}
		}
		for histogram := 0; histogram < 8; histogram++ {
			if next()%3 == 0 {
				continue
			}
			outer := fmt.Sprintf("h%d", histogram)
			leftBuckets := make(map[string]uint64)
			rightBuckets := make(map[string]uint64)
			for bucket := 0; bucket < 10; bucket++ {
				if next()%3 == 0 {
					continue
				}
				key := fmt.Sprintf("b%d", bucket)
				leftBuckets[key] = next()%100
				rightBuckets[key] = next()%100
			}
			left.valueFrequency[outer] = leftBuckets
			right.valueFrequency[outer] = rightBuckets
		}
		leftKey := map[string]joinOrderDPState{"left": left}
		groups := buildJoinOrderParetoCompatibilityGroups(leftKey)
		leftGroup := groups.ordered[0]
		rightKey := map[string]joinOrderDPState{"right": right}
		rightGroups := buildJoinOrderParetoCompatibilityGroups(rightKey)
		rightGroup := rightGroups.ordered[0]
		if leftGroup != rightGroup {
			t.Fatalf("sample %d: identical statistic key sets split into different compatibility groups: left=%+v right=%+v", sample, leftGroup, rightGroup)
		}
	}
}
func BenchmarkJoinOrderParetoFingerprintAndSummaryStages(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		input := makeFingerprintDensityBenchmarkStates(size, 16)
		states := make([]joinOrderDPState, 0, len(input))
		for _, state := range input { states = append(states, state) }
		summaries := make([]joinOrderDPStateSummary, len(states))
		for i, state := range states { summaries[i] = summarizeJoinOrderDPState(state) }
		pairCount := len(states)
		if pairCount > 32 { pairCount = 32 }
		b.Run(fmt.Sprintf("n=%d/fingerprint", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var checksum uint64
				for _, state := range states {
					a, x := joinOrderMapKeyFingerprint(state.distinct)
					c, y := joinOrderMapKeyFingerprint(state.maxFrequency)
					e, z := joinOrderNestedMapKeyFingerprint(state.valueFrequency)
					checksum ^= a ^ x ^ c ^ y ^ e ^ z
				}
				if checksum == ^uint64(0) { b.Fatal("unreachable fingerprint checksum") }
			}
		})
		b.Run(fmt.Sprintf("n=%d/summary", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var buckets int
				for _, state := range states { buckets += summarizeJoinOrderDPState(state).histogramBuckets }
				if buckets < 0 { b.Fatal("unreachable summary count") }
			}
		})
		b.Run(fmt.Sprintf("n=%d/dominance_measured", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var dominated int
				for left := 0; left < pairCount; left++ {
					for right := 0; right < pairCount; right++ {
						if left != right && joinOrderDPStateDominatesMeasured(states[left], states[right], nil) { dominated++ }
					}
				}
				if dominated < 0 { b.Fatal("unreachable dominance count") }
			}
		})
		b.Run(fmt.Sprintf("n=%d/dominance_summarized", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var dominated int
				for left := 0; left < pairCount; left++ {
					for right := 0; right < pairCount; right++ {
						if left != right && joinOrderDPStateDominatesSummarized(states[left], states[right], summaries[left], summaries[right]) { dominated++ }
					}
				}
				if dominated < 0 { b.Fatal("unreachable dominance count") }
			}
		})
	}
}


var joinOrderParetoPruningBenchmarkSink int

// TestJoinOrderParetoCostEstimateMatchesCompatibilityPartition verifies that
// the diagnostic cost estimate and the actual compatibility builder describe
// the same partition, including the conservative pair-count upper bound.
func TestJoinOrderParetoCostEstimateMatchesCompatibilityPartition(t *testing.T) {
	for _, fixture := range []struct {
		size, groups int
	}{{0, 1}, {1, 1}, {64, 1}, {256, 16}, {1024, 64}} {
		states := makeFingerprintDensityBenchmarkStates(fixture.size, fixture.groups)
		estimate := estimateJoinOrderParetoCost(states)
		partition := buildJoinOrderParetoCompatibilityGroups(states)
		var pairUpperBound uint64
		maxWidth, singletonGroups := 0, 0
		for _, keys := range partition.byKey {
			width := len(keys)
			if width > maxWidth { maxWidth = width }
			if width == 1 { singletonGroups++ }
			if width > 1 { pairUpperBound += uint64(width) * uint64(width-1) }
		}
		if estimate.Candidates != len(states) ||
			estimate.CompatibilityGroups != len(partition.byKey) ||
			estimate.PartitionedComparisonUpperBound != pairUpperBound ||
			estimate.MaxGroupWidth != maxWidth ||
			estimate.SingletonGroups != singletonGroups {
			t.Fatalf("fixture n=%d groups=%d: estimate=%+v actual groups=%d pairUpperBound=%d maxWidth=%d singleton=%d",
				fixture.size, fixture.groups, estimate, len(partition.byKey), pairUpperBound, maxWidth, singletonGroups)
		}
		if estimate.PartitionedComparisonUpperBound > estimate.UnpartitionedComparisonUpperBound {
			t.Fatalf("fixture n=%d groups=%d: partition bound %d exceeds global bound %d",
				fixture.size, fixture.groups, estimate.PartitionedComparisonUpperBound, estimate.UnpartitionedComparisonUpperBound)
		}
	}
}

// BenchmarkJoinOrderParetoPruningStrategies measures complete pruning passes.
// Fixture cloning is excluded from timed work; each strategy receives an
// identical fresh candidate set and reports its own allocations.
func BenchmarkJoinOrderParetoPruningStrategies(b *testing.B) {
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
	}{
		{name: "production_batch", prune: pruneJoinOrderDominatedStatesMeasured},
		{name: "summarized_batch", prune: pruneJoinOrderDominatedStatesSummarizedBatch},
		{name: "incremental", prune: pruneJoinOrderDominatedStatesIncremental},
		{name: "partitioned_incremental", prune: pruneJoinOrderDominatedStatesIncrementalPartitioned},
		{name: "flat_partitioned", prune: func(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
			pruneJoinOrderDominatedStatesFlatPartitioned(states, stats)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
			pruneJoinOrderDominatedStatesAdaptive(states, stats)
		}},
	}
	for _, size := range []int{64, 256, 1024} {
		for _, groupCount := range []int{1, 16, 64} {
			input := makeFingerprintDensityBenchmarkStates(size, groupCount)
			for _, strategy := range strategies {
				name := fmt.Sprintf("n=%d/groups=%d/%s", size, groupCount, strategy.name)
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					sink := 0
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderParetoTestStates(input)
						b.StartTimer()
						strategy.prune(states, nil)
						sink += len(states)
					}
					joinOrderParetoPruningBenchmarkSink = sink
				})
			}
		}
	}
}


// BenchmarkJoinOrderParetoFlatEntrySortMatrix compares the reflective and
// typed sort APIs across frontier sizes and input orderings. The production
// comparator is reproduced exactly in both paths; fixture construction is
// outside the timed region.
func BenchmarkJoinOrderParetoFlatEntrySortMatrix(b *testing.B) {
	for _, size := range []int{64, 256, 1024, 4096} {
		states := makeFingerprintDensityBenchmarkStates(size, size/16)
		base := buildJoinOrderParetoFlatCompatibilityGroups(states, nil).entries
		for _, ordering := range []string{"sorted", "reversed", "permuted"} {
			input := append([]joinOrderParetoFlatEntry(nil), base...)
			switch ordering {
			case "reversed":
				for left, right := 0, len(input)-1; left < right; left, right = left+1, right-1 {
					input[left], input[right] = input[right], input[left]
				}
			case "permuted":
				permuted := make([]joinOrderParetoFlatEntry, len(input))
				for i := range input {
					permuted[i] = input[(i*37)%len(input)]
				}
				input = permuted
			}
			for _, implementation := range []string{"reflective", "typed"} {
				b.Run(fmt.Sprintf("n=%d/%s/%s", size, ordering, implementation), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						entries := append([]joinOrderParetoFlatEntry(nil), input...)
						if implementation == "reflective" {
							sort.Slice(entries, func(i, j int) bool {
								return joinOrderParetoFlatEntryLess(entries[i], entries[j])
							})
						} else {
							slices.SortFunc(entries, func(left, right joinOrderParetoFlatEntry) int {
								if left.groupKey != right.groupKey {
									if joinOrderParetoCompatibilityKeyLess(left.groupKey, right.groupKey) { return -1 }
									return 1
								}
								if left.key < right.key { return -1 }
								if left.key > right.key { return 1 }
								return 0
							})
						}
						joinOrderParetoPruningBenchmarkSink = len(entries)
					}
				})
			}
		}
	}
}

func joinOrderParetoFlatEntryLess(left, right joinOrderParetoFlatEntry) bool {
	if left.groupKey != right.groupKey {
		return joinOrderParetoCompatibilityKeyLess(left.groupKey, right.groupKey)
	}
	return left.key < right.key
}


func TestJoinOrderParetoFlatEntrySortImplementationsAgree(t *testing.T) {
	for _, fixture := range []struct {
		size, groups int
	}{{1, 1}, {64, 4}, {256, 16}, {1024, 64}} {
		states := makeFingerprintDensityBenchmarkStates(fixture.size, fixture.groups)
		base := buildJoinOrderParetoFlatCompatibilityGroups(states, nil).entries
		for _, ordering := range []string{"sorted", "reversed", "permuted"} {
			input := append([]joinOrderParetoFlatEntry(nil), base...)
			switch ordering {
			case "reversed":
				for left, right := 0, len(input)-1; left < right; left, right = left+1, right-1 {
					input[left], input[right] = input[right], input[left]
				}
			case "permuted":
				// Multiplication by an odd number is a permutation modulo
				// these power-of-two fixture sizes.
				permuted := make([]joinOrderParetoFlatEntry, len(input))
				for i := range input {
					permuted[i] = input[(i*37)%len(input)]
				}
				input = permuted
			}

			reflective := append([]joinOrderParetoFlatEntry(nil), input...)
			typed := append([]joinOrderParetoFlatEntry(nil), input...)
			sort.Slice(reflective, func(i, j int) bool {
				return joinOrderParetoFlatEntryLess(reflective[i], reflective[j])
			})
			slices.SortFunc(typed, func(left, right joinOrderParetoFlatEntry) int {
				if left.groupKey != right.groupKey {
					if joinOrderParetoCompatibilityKeyLess(left.groupKey, right.groupKey) {
						return -1
					}
					return 1
				}
				if left.key < right.key {
					return -1
				}
				if left.key > right.key {
					return 1
				}
				return 0
			})
			if !reflect.DeepEqual(typed, reflective) {
				t.Fatalf("fixture n=%d ordering=%s: typed and reflective sort results differ", fixture.size, ordering)
			}
			for index := 1; index < len(typed); index++ {
				if joinOrderParetoFlatEntryLess(typed[index], typed[index-1]) {
					t.Fatalf("fixture n=%d ordering=%s: output is not sorted at index %d", fixture.size, ordering, index)
				}
			}
		}
	}
}
