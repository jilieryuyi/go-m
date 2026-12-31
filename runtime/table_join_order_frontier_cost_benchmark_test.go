package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

func makeJoinOrderParetoBenchmarkStates(count int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		// Trade off work, cardinality, NDV, and skew so most candidates are
		// incomparable. This stresses the quadratic pairwise Pareto scan.
		n := uint64(i + 1)
		states[fmt.Sprintf("state-%05d", i)] = joinOrderDPState{
			work: n,
			rows: uint64(count-i),
			order: []int{i % 12, (i + 1) % 12},
			distinct: map[string]uint64{
				"customer_id": n,
				"region_id":   uint64(count - i),
			},
			maxFrequency: map[string]uint64{
				"customer_id": uint64(count - i),
				"region_id":   n,
			},
		}
	}
	return states
}

func makeJoinOrderRetentionBenchmarkCandidates(count int) []joinOrderDPRankedState {
	candidates := make([]joinOrderDPRankedState, count)
	for i := range candidates {
		n := uint64(i + 1)
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: n * 17,
				rows: uint64(count - i),
				order: []int{i % 12, (i + 1) % 12},
				distinct: map[string]uint64{
					"customer_id": n,
					"region_id":   uint64(count - i),
				},
				maxFrequency: map[string]uint64{
					"customer_id": uint64(count - i),
					"region_id":   n,
				},
			},
			signature: fmt.Sprintf("state-%05d", i),
		}
	}
	return candidates
}

func TestJoinOrderFrontierDiversityReservesLeastSkewContinuation(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 100, order: []int{0, 1}, distinct: map[string]uint64{"customer_id": 10}, maxFrequency: map[string]uint64{"customer_id": 50}}},
		{signature: "cheap-2", state: joinOrderDPState{feedbackApplied: true, work: 2, rows: 100, order: []int{1, 2}, distinct: map[string]uint64{"customer_id": 20}, maxFrequency: map[string]uint64{"customer_id": 40}}},
		{signature: "cheap-3", state: joinOrderDPState{feedbackApplied: true, work: 3, rows: 100, order: []int{2, 3}, distinct: map[string]uint64{"customer_id": 30}, maxFrequency: map[string]uint64{"customer_id": 30}}},
		{signature: "cheap-4", state: joinOrderDPState{feedbackApplied: true, work: 4, rows: 100, order: []int{3, 4}, distinct: map[string]uint64{"customer_id": 40}, maxFrequency: map[string]uint64{"customer_id": 20}}},
		{signature: "least-skew", state: joinOrderDPState{feedbackApplied: true, work: 90, rows: 1000, order: []int{4, 5}, distinct: map[string]uint64{"customer_id": 5}, maxFrequency: map[string]uint64{"customer_id": 1}}},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 4, true, nil,
	)
	if _, exists := got["least-skew"]; !exists {
		t.Fatalf("frontier omitted normalized least-skew continuation: %v", frontierSignatures(got))
	}
	if len(got) != 4 {
		t.Fatalf("skew reservation changed frontier capacity: got %d want 4", len(got))
	}
	t.Logf("skew-aware frontier retained %v", frontierSignatures(got))
}

func BenchmarkJoinOrderParetoPruning(b *testing.B) {
	for _, count := range []int{32, 64, 128, 256, 512} {
		b.Run(fmt.Sprintf("states_%d", count), func(b *testing.B) {
			base := makeJoinOrderParetoBenchmarkStates(count)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStates(states)
			}
		})
	}
}

func BenchmarkJoinOrderFrontierRetentionPolicy(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		candidates := makeJoinOrderRetentionBenchmarkCandidates(count)
		b.Run(fmt.Sprintf("topk_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				retainJoinOrderDPFrontierRanked(candidates, 128, true)
			}
		})
		b.Run(fmt.Sprintf("diverse_%d", count), func(b *testing.B) {
			source := joinOrderFrontierCandidateSource{ranked: candidates}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, 128, true, nil)
			}
		})
	}
}


func TestJoinOrderLeastSkewReservationIsPermutationInvariant(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 100, order: []int{0, 1}, distinct: map[string]uint64{"customer_id": 10}, maxFrequency: map[string]uint64{"customer_id": 50}}},
		{signature: "cheap-2", state: joinOrderDPState{feedbackApplied: true, work: 2, rows: 100, order: []int{1, 2}, distinct: map[string]uint64{"customer_id": 20}, maxFrequency: map[string]uint64{"customer_id": 40}}},
		{signature: "cheap-3", state: joinOrderDPState{feedbackApplied: true, work: 3, rows: 100, order: []int{2, 3}, distinct: map[string]uint64{"customer_id": 30}, maxFrequency: map[string]uint64{"customer_id": 30}}},
		{signature: "cheap-4", state: joinOrderDPState{feedbackApplied: true, work: 4, rows: 100, order: []int{3, 4}, distinct: map[string]uint64{"customer_id": 40}, maxFrequency: map[string]uint64{"customer_id": 20}}},
		{signature: "least-skew", state: joinOrderDPState{feedbackApplied: true, work: 90, rows: 1000, order: []int{4, 5}, distinct: map[string]uint64{"customer_id": 5}, maxFrequency: map[string]uint64{"customer_id": 1}}},
	}
	retain := func(input []joinOrderDPRankedState) map[string]joinOrderDPState {
		return retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: input}, 4, true, nil,
		)
	}
	want := retain(candidates)
	random := rand.New(rand.NewSource(12351235))
	for permutation := 0; permutation < 64; permutation++ {
		shuffled := append([]joinOrderDPRankedState(nil), candidates...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		got := retain(shuffled)
		if len(got) != len(want) {
			t.Fatalf("permutation %d changed frontier size: got %d want %d", permutation, len(got), len(want))
		}
		for signature, expected := range want {
			actual, exists := got[signature]
			if !exists || actual.work != expected.work || actual.rows != expected.rows ||
				compareJoinOrderRelationOrder(actual.order, expected.order) != 0 {
				t.Fatalf("permutation %d changed retained representative for %q", permutation, signature)
			}
		}
	}
	if _, exists := want["least-skew"]; !exists {
		t.Fatalf("reference frontier omitted least-skew candidate: %v", frontierSignatures(want))
	}
}

func TestJoinOrderSkewRatioUsesNormalizedLargestBucket(t *testing.T) {
	// 5/100 rows in 2 buckets is less skewed than 10/100 rows in 10 buckets,
	// despite the former having a smaller absolute maximum frequency.
	if got := compareJoinOrderSkewRatio(5, 2, 100, 10, 10, 100); got >= 0 {
		t.Fatalf("normalized skew comparison=%d, want left candidate less skewed", got)
	}
}


func TestJoinOrderLeastSkewReservationIsIndependentPerKey(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 100, order: []int{0, 1}, distinct: map[string]uint64{"customer_id": 10, "region_id": 10}, maxFrequency: map[string]uint64{"customer_id": 50, "region_id": 50}}},
		{signature: "cheap-2", state: joinOrderDPState{feedbackApplied: true, work: 2, rows: 100, order: []int{1, 2}, distinct: map[string]uint64{"customer_id": 20, "region_id": 20}, maxFrequency: map[string]uint64{"customer_id": 40, "region_id": 40}}},
		{signature: "cheap-3", state: joinOrderDPState{feedbackApplied: true, work: 3, rows: 100, order: []int{2, 3}, distinct: map[string]uint64{"customer_id": 30, "region_id": 30}, maxFrequency: map[string]uint64{"customer_id": 30, "region_id": 30}}},
		{signature: "max-ndv", state: joinOrderDPState{feedbackApplied: true, work: 4, rows: 100, order: []int{3, 4}, distinct: map[string]uint64{"customer_id": 40, "region_id": 40}, maxFrequency: map[string]uint64{"customer_id": 20, "region_id": 20}}},
		{signature: "least-skew-customer", state: joinOrderDPState{feedbackApplied: true, work: 80, rows: 1000, order: []int{4, 5}, distinct: map[string]uint64{"customer_id": 5, "region_id": 5}, maxFrequency: map[string]uint64{"customer_id": 1, "region_id": 100}}},
		{signature: "least-skew-region", state: joinOrderDPState{feedbackApplied: true, work: 90, rows: 1000, order: []int{5, 6}, distinct: map[string]uint64{"customer_id": 5, "region_id": 5}, maxFrequency: map[string]uint64{"customer_id": 100, "region_id": 1}}},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 5, true, nil,
	)
	for _, signature := range []string{"baseline", "max-ndv", "least-skew-customer", "least-skew-region"} {
		if _, exists := got[signature]; !exists {
			t.Errorf("per-key frontier omitted %q: %v", signature, frontierSignatures(got))
		}
	}
	if len(got) != 5 {
		t.Fatalf("per-key reservations changed frontier capacity: got %d want 5", len(got))
	}
}


// makeJoinOrderParetoDominatedBenchmarkStates creates one state that
// dominates every later state across all modeled dimensions. It complements
// the trade-off fixture above, where candidates are intentionally incomparable.
func makeJoinOrderParetoDominatedBenchmarkStates(count int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		n := uint64(i + 1)
		states[fmt.Sprintf("state-%05d", i)] = joinOrderDPState{
			work: n,
			rows: n,
			order: []int{i % 12, (i + 1) % 12},
			distinct: map[string]uint64{
				"customer_id": uint64(count - i),
				"region_id": uint64(count - i),
			},
			maxFrequency: map[string]uint64{
				"customer_id": n,
				"region_id": n,
			},
		}
	}
	return states
}

func cloneJoinOrderDPStateMap(source map[string]joinOrderDPState) map[string]joinOrderDPState {
	clone := make(map[string]joinOrderDPState, len(source))
	for key, state := range source {
		clone[key] = state
	}
	return clone
}

// BenchmarkJoinOrderParetoPruningWorkloads measures both ends of the pruning
// spectrum. A fresh map is prepared outside the timed region on every
// iteration because pruning mutates its input map.
func BenchmarkJoinOrderParetoPruningWorkloads(b *testing.B) {
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "mostly_incomparable", make: makeJoinOrderParetoBenchmarkStates},
		{name: "one_dominates_rest", make: makeJoinOrderParetoDominatedBenchmarkStates},
	}
	for _, workload := range workloads {
		for _, count := range []int{32, 128, 512, 1024} {
			b.Run(fmt.Sprintf("%s/states_%d", workload.name, count), func(b *testing.B) {
				base := workload.make(count)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					b.StartTimer()
					pruneJoinOrderDominatedStates(states)
				}
			})
		}
	}
}

func TestJoinOrderParetoPruningBenchmarkWorkloads(t *testing.T) {
	incomparable := makeJoinOrderParetoBenchmarkStates(32)
	pruneJoinOrderDominatedStates(incomparable)
	if len(incomparable) != 32 {
		t.Fatalf("incomparable workload retained %d states, want 32", len(incomparable))
	}

	dominated := makeJoinOrderParetoDominatedBenchmarkStates(32)
	pruneJoinOrderDominatedStates(dominated)
	if len(dominated) != 1 {
		t.Fatalf("dominated workload retained %d states, want 1", len(dominated))
	}
	if _, exists := dominated["state-00000"]; !exists {
		t.Fatal("dominant representative was not retained")
	}
}


// BenchmarkJoinOrderParetoStrategyMatrix compares the experimental dispatcher
// with each implementation on both wide and highly-prunable frontiers. State
// cloning is excluded from the timed region because all strategies mutate the
// supplied map; the benchmark measures pruning work only.
func BenchmarkJoinOrderParetoStrategyMatrix(b *testing.B) {
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "pairwise", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesPairwise(states, nil)
		}},
		{name: "batch_partitioned", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStates(states)
		}},
		{name: "incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(states, nil)
		}},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(states, nil)
		}},
	}
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "mostly_incomparable", make: makeJoinOrderParetoBenchmarkStates},
		{name: "one_dominates_rest", make: makeJoinOrderParetoDominatedBenchmarkStates},
	}
	for _, workload := range workloads {
		for _, count := range []int{16, 32, 128, 512} {
			base := workload.make(count)
			for _, strategy := range strategies {
				b.Run(fmt.Sprintf("%s/states_%d/%s", workload.name, count, strategy.name), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderDPStateMap(base)
						b.StartTimer()
						strategy.prune(states)
					}
				})
			}
		}
	}
}

func BenchmarkJoinOrderParetoLargeFrontierAllocations(b *testing.B) {
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(states, nil)
		}},
		{name: "batch_partitioned", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStates(states)
		}},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(states, nil)
		}},
	}
	for _, count := range []int{1024, 2048, 4096} {
		base := makeJoinOrderParetoBenchmarkStates(count)
		for _, strategy := range strategies {
			b.Run(fmt.Sprintf("states_%d/%s", count, strategy.name), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					b.StartTimer()
					strategy.prune(states)
				}
			})
		}
	}
}

func makeJoinOrderDominanceBenchmarkPair(distinctKeys, maxFrequencyKeys, histogramKeys, bucketsPerHistogram int) (joinOrderDPState, joinOrderDPState) {
	left := joinOrderDPState{work: 1, rows: 100, distinct: make(map[string]uint64, distinctKeys), maxFrequency: make(map[string]uint64, maxFrequencyKeys), valueFrequency: make(map[string]map[string]uint64, histogramKeys)}
	right := joinOrderDPState{work: 2, rows: 100, distinct: make(map[string]uint64, distinctKeys), maxFrequency: make(map[string]uint64, maxFrequencyKeys), valueFrequency: make(map[string]map[string]uint64, histogramKeys)}
	for i := 0; i < distinctKeys; i++ {
		key := fmt.Sprintf("d-%04d", i)
		left.distinct[key], right.distinct[key] = uint64(i+2), uint64(i+1)
	}
	for i := 0; i < maxFrequencyKeys; i++ {
		key := fmt.Sprintf("m-%04d", i)
		left.maxFrequency[key], right.maxFrequency[key] = uint64(i+1), uint64(i+2)
	}
	for i := 0; i < histogramKeys; i++ {
		key := fmt.Sprintf("h-%04d", i)
		leftBuckets := make(map[string]uint64, bucketsPerHistogram)
		rightBuckets := make(map[string]uint64, bucketsPerHistogram)
		for j := 0; j < bucketsPerHistogram; j++ {
			value := fmt.Sprintf("v-%04d", j)
			leftBuckets[value], rightBuckets[value] = uint64(j+1), uint64(j+1)
		}
		left.valueFrequency[key], right.valueFrequency[key] = leftBuckets, rightBuckets
	}
	return left, right
}

func BenchmarkJoinOrderDominanceStatisticsShapes(b *testing.B) {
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
		b.Run(profile.name+"/reordered", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderDPStateDominates(left, right)
			}
		})
		b.Run(profile.name+"/measured_reference", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderDPStateDominatesMeasured(left, right, nil)
			}
		})
	}
}

func BenchmarkJoinOrderDominanceCachedSummaries(b *testing.B) {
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
		leftSummary := summarizeJoinOrderDPState(left)
		rightSummary := summarizeJoinOrderDPState(right)
		b.Run(profile.name+"/cached_summary", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderDPStateDominatesSummarized(left, right, leftSummary, rightSummary)
			}
		})
		b.Run(profile.name+"/uncached_reordered", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderDPStateDominates(left, right)
			}
		})
		b.Run(profile.name+"/summary_each_compare", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				leftSummary := summarizeJoinOrderDPState(left)
				rightSummary := summarizeJoinOrderDPState(right)
				_ = joinOrderDPStateDominatesSummarized(left, right, leftSummary, rightSummary)
			}
		})
	}
}

func makeJoinOrderParetoPartitionedBenchmarkStates(count, groupCount int) map[string]joinOrderDPState {
	states := makeJoinOrderParetoBenchmarkStates(count)
	if groupCount < 1 {
		groupCount = 1
	}
	for i := 0; i < count; i++ {
		key := fmt.Sprintf("state-%05d", i)
		state := states[key]
		group := i % groupCount
		customerKey := fmt.Sprintf("group-%02d-customer", group)
		regionKey := fmt.Sprintf("group-%02d-region", group)
		state.distinct = map[string]uint64{
			customerKey: uint64(i + 1),
			regionKey: uint64(count - i),
		}
		// Exercise nested value-frequency fingerprint traversal as well as
		// the top-level distinct-key map during compatibility grouping.
		state.valueFrequency = map[string]map[string]uint64{
			customerKey: {
				"value-00": uint64(i + 1), "value-01": uint64(count - i),
				"value-02": uint64(i + 2), "value-03": uint64(count - i + 1),
				"value-04": uint64(i + 3), "value-05": uint64(count - i + 2),
				"value-06": uint64(i + 4), "value-07": uint64(count - i + 3),
			},
			regionKey: {
				"value-00": uint64(count - i), "value-01": uint64(i + 1),
				"value-02": uint64(count - i + 1), "value-03": uint64(i + 2),
				"value-04": uint64(count - i + 2), "value-05": uint64(i + 3),
				"value-06": uint64(count - i + 3), "value-07": uint64(i + 4),
			},
		}
		states[key] = state
	}
	return states
}

// BenchmarkJoinOrderParetoStrategies compares the experimental pruning
// strategies on identical input shapes. State cloning is excluded from the
// timed region so the result focuses on the pruning algorithms themselves.
func BenchmarkJoinOrderParetoStrategies(b *testing.B) {
	for _, shape := range []struct {
		name string
		groups int
	}{
		{name: "homogeneous", groups: 1},
		{name: "partitioned_4", groups: 4},
		{name: "partitioned_16", groups: 16},
	} {
		for _, count := range []int{32, 64, 128, 256} {
			base := makeJoinOrderParetoPartitionedBenchmarkStates(count, shape.groups)
			b.Run(fmt.Sprintf("%s/states_%d", shape.name, count), func(b *testing.B) {
				for _, strategy := range []struct {
					name string
					prune func(map[string]joinOrderDPState)
				}{
					{name: "pairwise", prune: func(states map[string]joinOrderDPState) {
						pruneJoinOrderDominatedStatesPairwise(states, nil)
					}},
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
					b.Run(strategy.name, func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							b.StopTimer()
							states := cloneJoinOrderDPStateMap(base)
							b.StartTimer()
							strategy.prune(states)
						}
					})
				}
			})
		}
	}
}

 // BenchmarkJoinOrderParetoStages separates compatibility-group construction
 // from pruning an already-built partition. The grouped-prune benchmark
 // excludes both group construction and input-map cloning from its timer.
func BenchmarkJoinOrderParetoStages(b *testing.B) {
	for _, shape := range []struct {
		name string
		groups int
	}{
		{name: "homogeneous", groups: 1},
		{name: "partitioned_4", groups: 4},
		{name: "partitioned_16", groups: 16},
	} {
		for _, count := range []int{64, 128, 256} {
			base := makeJoinOrderParetoPartitionedBenchmarkStates(count, shape.groups)
			grouped := buildJoinOrderParetoCompatibilityGroups(base)
			b.Run(fmt.Sprintf("group_build/%s/states_%d", shape.name, count), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					_ = buildJoinOrderParetoCompatibilityGroups(base)
				}
			})
			b.Run(fmt.Sprintf("grouped_prune/%s/states_%d", shape.name, count), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					b.StartTimer()
					pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states, grouped, nil)
				}
			})
			b.Run(fmt.Sprintf("partitioned_end_to_end/%s/states_%d", shape.name, count), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					b.StartTimer()
					pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
				}
			})
		}
	}
}
