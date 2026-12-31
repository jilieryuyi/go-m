package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// TestJoinOrderParetoCompatibilityPartitionMatchesPairwiseReference verifies
// that partitioning never removes a candidate that the full dominance
// relation would retain. Generated states vary feedback lineage and every
// statistics-map cardinality, including equal-sized maps with different keys.
func TestJoinOrderParetoCompatibilityPartitionMatchesPairwiseReference(t *testing.T) {
	for seed := int64(1); seed <= 128; seed++ {
		rng := rand.New(rand.NewSource(seed))
		count := 8 + rng.Intn(48)
		states := make(map[string]joinOrderDPState, count)
		for i := 0; i < count; i++ {
			distinct := make(map[string]uint64)
			maxFrequency := make(map[string]uint64)
			valueFrequency := make(map[string]map[string]uint64)
			for keyIndex := 0; keyIndex < rng.Intn(5); keyIndex++ {
				key := fmt.Sprintf("d%d", rng.Intn(7))
				distinct[key] = uint64(1 + rng.Intn(100))
			}
			for keyIndex := 0; keyIndex < rng.Intn(5); keyIndex++ {
				key := fmt.Sprintf("m%d", rng.Intn(7))
				maxFrequency[key] = uint64(1 + rng.Intn(50))
			}
			for keyIndex := 0; keyIndex < rng.Intn(4); keyIndex++ {
				key := fmt.Sprintf("v%d", rng.Intn(6))
				buckets := make(map[string]uint64)
				for bucket := 0; bucket < rng.Intn(4); bucket++ {
					buckets[fmt.Sprintf("value%d", bucket)] = uint64(1 + rng.Intn(20))
				}
				valueFrequency[key] = buckets
			}
			states[fmt.Sprintf("candidate-%03d", i)] = joinOrderDPState{
				work: uint64(1 + rng.Intn(1000)),
				rows: uint64(1 + rng.Intn(500)),
				feedbackApplied: rng.Intn(2) == 0,
				heuristic: rng.Intn(3) == 0,
				distinct: distinct,
				maxFrequency: maxFrequency,
				valueFrequency: valueFrequency,
			}
		}

		want := make([]string, 0, len(states))
		for candidateKey, candidate := range states {
			dominated := false
			for otherKey, other := range states {
				if candidateKey != otherKey && joinOrderDPStateDominates(other, candidate) {
					dominated = true
					break
				}
			}
			if !dominated {
				want = append(want, candidateKey)
			}
		}
		sort.Strings(want)

		got := make(map[string]joinOrderDPState, len(states))
		for key, state := range states {
			got[key] = state
		}
		pruneJoinOrderDominatedStates(got)
		gotKeys := make([]string, 0, len(got))
		for key := range got {
			gotKeys = append(gotKeys, key)
		}
		sort.Strings(gotKeys)
		if !reflect.DeepEqual(gotKeys, want) {
			t.Fatalf("seed=%d: partitioned frontier differs from reference: got=%v want=%v", seed, gotKeys, want)
		}
	}
}

func makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		distinct := make(map[string]uint64)
		maxFrequency := make(map[string]uint64)
		valueFrequency := make(map[string]map[string]uint64)
		shape := i % 8
		for key := 0; key < shape%4; key++ {
			distinct[fmt.Sprintf("d%d", key)] = uint64(1 + (i+key)%100)
		}
		for key := 0; key < shape%3; key++ {
			maxFrequency[fmt.Sprintf("m%d", key)] = uint64(1 + (i+key)%50)
		}
		if shape%2 == 0 {
			valueFrequency["exact"] = map[string]uint64{"a": 3, "b": 7}
		}
		states[fmt.Sprintf("state-%05d", i)] = joinOrderDPState{
			work: uint64(1 + i),
			rows: uint64(count - i),
			feedbackApplied: shape >= 4,
			heuristic: shape%3 == 0,
			distinct: distinct,
			maxFrequency: maxFrequency,
			valueFrequency: valueFrequency,
		}
	}
	return states
}

func BenchmarkJoinOrderParetoPruningMixedCompatibility(b *testing.B) {
	for _, count := range []int{64, 256, 1024} {
		b.Run(fmt.Sprintf("states_%d", count), func(b *testing.B) {
			base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
			b.ReportAllocs()
			b.ResetTimer()
			stats := joinOrderParetoPruneStats{}
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				stats = joinOrderParetoPruneStats{}
				b.StartTimer()
				pruneJoinOrderDominatedStatesMeasured(states, &stats)
			}
			b.ReportMetric(float64(stats.Groups), "groups/op")
			b.ReportMetric(float64(stats.DominanceComparisons), "comparisons/op")
			b.ReportMetric(float64(stats.Candidates*(stats.Candidates-1)), "full-pairs/op")
		})
	}
}


func TestJoinOrderParetoPruningReportsActualComparisonReduction(t *testing.T) {
	states := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(64)
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(states, &stats)
	fullPairCount := stats.Candidates * (stats.Candidates - 1)
	if stats.Candidates != 64 {
		t.Fatalf("candidate count=%d, want 64", stats.Candidates)
	}
	if stats.Groups < 2 {
		t.Fatalf("compatibility groups=%d, want multiple groups", stats.Groups)
	}
	if stats.DominanceComparisons >= fullPairCount {
		t.Fatalf("partitioning did not reduce comparisons: got %d, full scan %d",
			stats.DominanceComparisons, fullPairCount)
	}
	if stats.DominanceComparisons < 0 {
		t.Fatalf("negative comparison count: %d", stats.DominanceComparisons)
	}
	t.Logf("candidates=%d groups=%d dominance_comparisons=%d full_pair_upper_bound=%d",
		stats.Candidates, stats.Groups, stats.DominanceComparisons, fullPairCount)
}


func makeJoinOrderParetoSameCardinalityDifferentKeys(count int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		distinctKey := fmt.Sprintf("distinct_%d", i)
		frequencyKey := fmt.Sprintf("frequency_%d", i)
		valueKey := fmt.Sprintf("values_%d", i)
		states[fmt.Sprintf("state-%05d", i)] = joinOrderDPState{
			work: uint64(i + 1),
			rows: uint64(count - i),
			distinct: map[string]uint64{distinctKey: uint64(i + 1)},
			maxFrequency: map[string]uint64{frequencyKey: uint64(i + 1)},
			valueFrequency: map[string]map[string]uint64{valueKey: {"x": 1}},
		}
	}
	return states
}

func TestJoinOrderParetoKeySetFingerprintSeparatesEqualCardinalityMaps(t *testing.T) {
	states := makeJoinOrderParetoSameCardinalityDifferentKeys(64)
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(states, &stats)
	if stats.Groups != 64 {
		t.Fatalf("groups=%d, want 64 for 64 distinct key sets", stats.Groups)
	}
	if stats.DominanceComparisons != 0 {
		t.Fatalf("unexpected dominance comparisons=%d, want 0", stats.DominanceComparisons)
	}
	if len(states) != 64 {
		t.Fatalf("frontier size=%d, want 64", len(states))
	}
}

func BenchmarkJoinOrderParetoPruningSameCardinalityDifferentKeys(b *testing.B) {
	for _, count := range []int{64, 256, 1024} {
		b.Run(fmt.Sprintf("states_%d", count), func(b *testing.B) {
			base := makeJoinOrderParetoSameCardinalityDifferentKeys(count)
			b.ReportAllocs()
			b.ResetTimer()
			stats := joinOrderParetoPruneStats{}
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				stats = joinOrderParetoPruneStats{}
				b.StartTimer()
				pruneJoinOrderDominatedStatesMeasured(states, &stats)
			}
			b.ReportMetric(float64(stats.Groups), "groups/op")
			b.ReportMetric(float64(stats.DominanceComparisons), "comparisons/op")
			b.ReportMetric(float64(stats.Candidates*(stats.Candidates-1)), "full-pairs/op")
		})
	}
}


func makeJoinOrderParetoSameOuterDifferentBucketKeys(count int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		states[fmt.Sprintf("state-%05d", i)] = joinOrderDPState{
			work: uint64(i + 1),
			rows: uint64(count - i),
			valueFrequency: map[string]map[string]uint64{
				"shared-key": {fmt.Sprintf("bucket-%d", i): uint64(i + 1)},
			},
		}
	}
	return states
}

// pruneJoinOrderDominatedStatesByCardinalityReference preserves the previous
// partition strategy for differential tests and benchmarks.
func pruneJoinOrderDominatedStatesByCardinalityReference(states map[string]joinOrderDPState) {
	type groupKey struct {
		feedback bool
		distinct, maximum, distributions int
	}
	groups := make(map[groupKey][]string)
	for key, state := range states {
		group := groupKey{
			feedback: state.feedbackApplied,
			distinct: len(state.distinct),
			maximum: len(state.maxFrequency),
			distributions: len(state.valueFrequency),
		}
		groups[group] = append(groups[group], key)
	}
	dominated := make([]string, 0, len(states)/2)
	for _, keys := range groups {
		for _, candidateKey := range keys {
			for _, otherKey := range keys {
				if candidateKey != otherKey && joinOrderDPStateDominates(states[otherKey], states[candidateKey]) {
					dominated = append(dominated, candidateKey)
					break
				}
			}
		}
	}
	for _, key := range dominated {
		delete(states, key)
	}
}

func TestJoinOrderParetoNestedBucketKeyFingerprintSeparatesCandidates(t *testing.T) {
	states := makeJoinOrderParetoSameOuterDifferentBucketKeys(64)
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(states, &stats)
	if stats.Groups != 64 {
		t.Fatalf("groups=%d, want 64 for distinct nested bucket key sets", stats.Groups)
	}
	if stats.DominanceComparisons != 0 {
		t.Fatalf("comparisons=%d, want 0 for distinct nested bucket key sets", stats.DominanceComparisons)
	}
	if len(states) != 64 {
		t.Fatalf("frontier size=%d, want 64", len(states))
	}
}

func TestJoinOrderParetoKeySetPartitionMatchesCardinalityReference(t *testing.T) {
	fixtures := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "mixed", make: makeJoinOrderParetoMixedCompatibilityBenchmarkStates},
		{name: "distinct_keys", make: makeJoinOrderParetoSameCardinalityDifferentKeys},
		{name: "nested_bucket_keys", make: makeJoinOrderParetoSameOuterDifferentBucketKeys},
		{name: "mostly_incomparable", make: makeJoinOrderParetoBenchmarkStates},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			base := fixture.make(96)
			want := cloneJoinOrderDPStateMap(base)
			got := cloneJoinOrderDPStateMap(base)
			pruneJoinOrderDominatedStatesByCardinalityReference(want)
			pruneJoinOrderDominatedStates(got)
			if len(got) != len(want) {
				t.Fatalf("frontier size differs: optimized=%d reference=%d", len(got), len(want))
			}
			for key := range want {
				if _, ok := got[key]; !ok {
					t.Fatalf("optimized frontier omitted %q", key)
				}
			}
		})
	}
}

func BenchmarkJoinOrderParetoPruningPartitionStrategies(b *testing.B) {
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "mixed", make: makeJoinOrderParetoMixedCompatibilityBenchmarkStates},
		{name: "same_cardinality_different_keys", make: makeJoinOrderParetoSameCardinalityDifferentKeys},
		{name: "same_outer_different_bucket_keys", make: makeJoinOrderParetoSameOuterDifferentBucketKeys},
	}
	for _, workload := range workloads {
		for _, count := range []int{64, 256, 1024} {
			base := workload.make(count)
			b.Run(fmt.Sprintf("%s/states_%d/cardinality", workload.name, count), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					b.StartTimer()
					pruneJoinOrderDominatedStatesByCardinalityReference(states)
				}
			})
			b.Run(fmt.Sprintf("%s/states_%d/keyset", workload.name, count), func(b *testing.B) {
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


func TestJoinOrderParetoKeyFingerprintsAreOrderIndependent(t *testing.T) {
	first := make(map[string]uint64)
	second := make(map[string]uint64)
	keys := []string{"customer", "region", "product", "store", "date"}
	for i, key := range keys {
		first[key] = uint64(i + 1)
	}
	for i := len(keys) - 1; i >= 0; i-- {
		second[keys[i]] = uint64(i + 1)
	}
	firstSum, firstXOR := joinOrderMapKeyFingerprint(first)
	secondSum, secondXOR := joinOrderMapKeyFingerprint(second)
	if firstSum != secondSum || firstXOR != secondXOR {
		t.Fatalf("map key fingerprint depends on insertion order: first=(%d,%d) second=(%d,%d)",
			firstSum, firstXOR, secondSum, secondXOR)
	}

	nestedFirst := map[string]map[string]uint64{
		"orders.customer": {"c1": 4, "c2": 6, "c3": 2},
		"orders.region":   {"north": 7, "south": 5},
	}
	nestedSecond := make(map[string]map[string]uint64)
	for i := len(keys) - 1; i >= 0; i-- {
		switch keys[i] {
		case "customer":
			nestedSecond["orders.customer"] = map[string]uint64{"c3": 2, "c2": 6, "c1": 4}
		case "region":
			nestedSecond["orders.region"] = map[string]uint64{"south": 5, "north": 7}
		}
	}
	nestedFirstSum, nestedFirstXOR := joinOrderNestedMapKeyFingerprint(nestedFirst)
	nestedSecondSum, nestedSecondXOR := joinOrderNestedMapKeyFingerprint(nestedSecond)
	if nestedFirstSum != nestedSecondSum || nestedFirstXOR != nestedSecondXOR {
		t.Fatalf("nested fingerprint depends on insertion order: first=(%d,%d) second=(%d,%d)",
			nestedFirstSum, nestedFirstXOR, nestedSecondSum, nestedSecondXOR)
	}
}


func TestJoinOrderParetoAdaptiveSmallFrontierMatchesPairwise(t *testing.T) {
	for seed := int64(1); seed <= 64; seed++ {
		for count := 2; count <= joinOrderParetoPartitionThreshold+1; count++ {
			rng := rand.New(rand.NewSource(seed*100 + int64(count)))
			states := make(map[string]joinOrderDPState, count)
			for i := 0; i < count; i++ {
				distinct := map[string]uint64{"customer": uint64(1 + rng.Intn(100))}
				maximum := map[string]uint64{"customer": uint64(1 + rng.Intn(20))}
				distributions := map[string]map[string]uint64{
					"customer": {"a": uint64(1 + rng.Intn(10)), "b": uint64(1 + rng.Intn(10))},
				}
				states[fmt.Sprintf("small-%03d", i)] = joinOrderDPState{
					work: uint64(1 + rng.Intn(500)),
					rows: uint64(1 + rng.Intn(300)),
					feedbackApplied: rng.Intn(2) == 0,
					heuristic: rng.Intn(3) == 0,
					distinct: distinct,
					maxFrequency: maximum,
					valueFrequency: distributions,
				}
			}
			want := cloneJoinOrderDPStateMap(states)
			got := cloneJoinOrderDPStateMap(states)
			pruneJoinOrderDominatedStatesPairwise(want, nil)
			pruneJoinOrderDominatedStates(got)
			if len(got) != len(want) {
				t.Fatalf("seed=%d count=%d: adaptive frontier size=%d pairwise=%d",
					seed, count, len(got), len(want))
			}
			for key := range want {
				if _, ok := got[key]; !ok {
					t.Fatalf("seed=%d count=%d: adaptive frontier omitted %q", seed, count, key)
				}
			}
		}
	}
}

func makeJoinOrderParetoShapeWorkload(count int, wide bool) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		rows := uint64(i + 1)
		if wide {
			rows = uint64(count - i)
		}
		states[fmt.Sprintf("shape-%05d", i)] = joinOrderDPState{
			work: uint64(i + 1),
			rows: rows,
			distinct: map[string]uint64{"customer": 100},
			maxFrequency: map[string]uint64{"customer": 2},
			valueFrequency: map[string]map[string]uint64{
				"customer": {"small": 2, "large": 3},
			},
		}
	}
	return states
}

func makeJoinOrderParetoGroupDistribution(count, groupCount, skewPercent int) map[string]joinOrderDPState {
	if groupCount < 1 { groupCount = 1 }
	if groupCount > count { groupCount = count }
	if skewPercent < 0 { skewPercent = 0 }
	if skewPercent > 100 { skewPercent = 100 }
	groupSizes := make([]int, groupCount)
	if groupCount == 1 {
		groupSizes[0] = count
	} else {
		large := (count * skewPercent) / 100
		if large < 1 { large = 1 }
		if large > count-groupCount+1 { large = count-groupCount+1 }
		groupSizes[0] = large
		remaining := count - large
		for i := 0; i < remaining; i++ {
			groupSizes[1+i%(groupCount-1)]++
		}
	}
	states := make(map[string]joinOrderDPState, count)
	index := 0
	for group, size := range groupSizes {
		for position := 0; position < size; position++ {
			states[fmt.Sprintf("distribution-%03d-%05d", group, index)] = joinOrderDPState{
				work: uint64(position + 1),
				rows: uint64(size - position),
				distinct: map[string]uint64{fmt.Sprintf("d%d", group): uint64(10 + position%3)},
				maxFrequency: map[string]uint64{fmt.Sprintf("m%d", group): uint64(2 + position%2)},
				valueFrequency: map[string]map[string]uint64{
					fmt.Sprintf("h%d", group): {"a": 3, "b": 7},
				},
			}
			index++
		}
	}
	return states
}

func TestJoinOrderParetoStrategyCostModel(t *testing.T) {
	for _, workload := range []struct {
		name string
		count int
		groups int
		skew int
	}{
		{"balanced", 96, 8, 0},
		{"skewed", 96, 8, 90},
		{"homogeneous", 96, 1, 0},
	} {
		t.Run(workload.name, func(t *testing.T) {
			states := makeJoinOrderParetoGroupDistribution(workload.count, workload.groups, workload.skew)
			estimate := estimateJoinOrderParetoCost(states)
			model := buildJoinOrderParetoStrategyCostModel(estimate)
			if estimate.Candidates != workload.count || estimate.CompatibilityGroups != workload.groups {
				t.Fatalf("unexpected grouping estimate: %+v", estimate)
			}
			if estimate.PartitionedComparisonUpperBound > estimate.UnpartitionedComparisonUpperBound {
				t.Fatalf("partition bound exceeds global bound: %+v", estimate)
			}
			if model.Pairwise.DominanceComparisonUpperBound != estimate.UnpartitionedComparisonUpperBound ||
				model.Incremental.DominanceComparisonUpperBound != estimate.UnpartitionedComparisonUpperBound {
				t.Fatalf("non-partitioned strategy bounds mismatch: %+v", model)
			}
			if model.PartitionedIncremental.DominanceComparisonUpperBound != estimate.PartitionedComparisonUpperBound {
				t.Fatalf("partitioned strategy bound mismatch: %+v", model)
			}
			if model.PartitionedIncremental.FingerprintEntries != estimate.FingerprintEntries ||
				model.PartitionedIncremental.FingerprintBuckets != estimate.FingerprintBuckets {
				t.Fatalf("partition preprocessing costs mismatch: %+v", model)
			}
			if estimate.MaxGroupWidth < 1 || estimate.AverageGroupWidth <= 0 {
				t.Fatalf("invalid group-width features: %+v", estimate)
			}
			if workload.groups == 1 && estimate.PartitionedComparisonUpperBound != estimate.UnpartitionedComparisonUpperBound {
				t.Fatalf("single group should not reduce pair bound: %+v", estimate)
			}
			if workload.groups > 1 && estimate.PartitionedComparisonUpperBound >= estimate.UnpartitionedComparisonUpperBound {
				t.Fatalf("multiple groups should reduce pair bound: %+v", estimate)
			}
		})
	}
}

func TestJoinOrderParetoCostFeatures(t *testing.T) {
	const count = 96
	const groups = 8
	base := makeJoinOrderParetoGroupDistribution(count, groups, 75)
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(cloneJoinOrderDPStateMap(base), &stats)
	features := estimateJoinOrderParetoCostFeatures(stats)
	if features.Candidates != count || features.Groups != groups {
		t.Fatalf("candidate/group features=%+v", features)
	}
	if features.MaxGroupWidth < 1 || features.AverageGroupWidth <= 0 {
		t.Fatalf("invalid group width features: %+v", features)
	}
	if features.GlobalPairUpperBound != uint64(count*(count-1)) {
		t.Fatalf("global pair bound=%d, want %d", features.GlobalPairUpperBound, count*(count-1))
	}
	if features.PartitionPairUpperBound != uint64(stats.DominanceComparisons) {
		t.Fatalf("partition pair bound=%d, actual comparisons=%d", features.PartitionPairUpperBound, stats.DominanceComparisons)
	}
	if features.PairReductionRatio < 0 || features.PairReductionRatio > 1 {
		t.Fatalf("invalid pair reduction ratio: %+v", features)
	}
	if features.PairReductionRatio == 0 {
		t.Fatalf("expected partitioning to reduce pair work: %+v", features)
	}
	if features.FingerprintEntries == 0 || features.SortComparisons == 0 {
		t.Fatalf("missing preprocessing cost features: %+v", features)
	}
}

func BenchmarkJoinOrderParetoCostFeatureExtraction(b *testing.B) {
	for _, groups := range []int{1, 4, 16, 64} {
		base := makeJoinOrderParetoGroupDistribution(256, groups, 90)
		stats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesMeasured(cloneJoinOrderDPStateMap(base), &stats)
		b.Run(fmt.Sprintf("groups_%d", groups), func(b *testing.B) {
			b.ReportAllocs()
			var features joinOrderParetoCostFeatures
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				features = estimateJoinOrderParetoCostFeatures(stats)
			}
			_ = features
		})
	}
}

func TestJoinOrderParetoGroupDistributionMatrix(t *testing.T) {
	for _, count := range []int{32, 96} {
		for _, groups := range []int{1, 2, 8, 24} {
			if groups > count { continue }
			for _, skew := range []int{0, 75, 95} {
				t.Run(fmt.Sprintf("states_%d/groups_%d/skew_%d", count, groups, skew), func(t *testing.T) {
					base := makeJoinOrderParetoGroupDistribution(count, groups, skew)
					want := cloneJoinOrderDPStateMap(base)
					pruneJoinOrderDominatedStatesPairwise(want, nil)
					got := cloneJoinOrderDPStateMap(base)
					stats := joinOrderParetoPruneStats{}
					pruneJoinOrderDominatedStatesMeasured(got, &stats)
					if len(got) != len(want) {
						t.Fatalf("frontier width=%d, pairwise=%d", len(got), len(want))
					}
					for key := range want {
						if _, ok := got[key]; !ok {
							t.Fatalf("production partition omitted pairwise frontier key %q", key)
						}
					}
					if stats.Groups != groups || stats.GroupedCandidates != count {
						t.Fatalf("group accounting=%+v, want groups=%d candidates=%d", stats, groups, count)
					}
					groupSizes := make(map[string]int, groups)
					for _, state := range base {
						for key := range state.distinct { groupSizes[key]++ }
					}
					wantComparisons := 0
					for _, size := range groupSizes { wantComparisons += size * (size - 1) }
					if stats.DominanceComparisons != wantComparisons {
						t.Fatalf("dominance comparisons=%d, want within-group all-pairs=%d (sizes=%v)",
							stats.DominanceComparisons, wantComparisons, groupSizes)
					}
				})
			}
		}
	}
}

func BenchmarkJoinOrderParetoGroupDistribution(b *testing.B) {
	for _, groups := range []int{1, 4, 16, 64} {
		for _, skew := range []int{0, 75, 95} {
			if groups == 1 && skew != 0 { continue }
			base := makeJoinOrderParetoGroupDistribution(256, groups, skew)
			b.Run(fmt.Sprintf("groups_%d/skew_%d", groups, skew), func(b *testing.B) {
				b.ReportAllocs()
				var stats joinOrderParetoPruneStats
				frontierWidth := 0
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					states := cloneJoinOrderDPStateMap(base)
					stats = joinOrderParetoPruneStats{}
					b.StartTimer()
					pruneJoinOrderDominatedStatesMeasured(states, &stats)
					frontierWidth = len(states)
				}
				b.ReportMetric(float64(stats.FingerprintEntries), "fingerprint-entries/op")
				b.ReportMetric(float64(stats.SortComparisons), "sort-comparisons/op")
				b.ReportMetric(float64(stats.DominanceComparisons), "comparisons/op")
				features := estimateJoinOrderParetoCostFeatures(stats)
				b.ReportMetric(float64(stats.Groups), "groups/op")
				b.ReportMetric(float64(features.MaxGroupWidth), "max-group-width/op")
				b.ReportMetric(features.AverageGroupWidth, "avg-group-width/op")
				b.ReportMetric(float64(features.SingletonGroups), "singleton-groups/op")
				b.ReportMetric(float64(features.GlobalPairUpperBound), "global-pair-bound/op")
				b.ReportMetric(float64(features.PartitionPairUpperBound), "partition-pair-bound/op")
				b.ReportMetric(features.PairReductionRatio, "pair-reduction-ratio/op")
				b.ReportMetric(float64(frontierWidth), "frontier-width/op")
			})
		}
	}
}

func TestJoinOrderParetoStageCounters(t *testing.T) {
	states := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(64)
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(states, &stats)
	if stats.Candidates != 64 || stats.GroupedCandidates != 64 {
		t.Fatalf("candidate accounting mismatch: %+v", stats)
	}
	if stats.Groups < 1 {
		t.Fatalf("expected at least one compatibility group: %+v", stats)
	}
	if stats.FingerprintEntries == 0 || stats.FingerprintBuckets == 0 {
		t.Fatalf("expected fingerprint traversal counters: %+v", stats)
	}
	if stats.SortComparisons == 0 {
		t.Fatalf("expected sorting work to be counted: %+v", stats)
	}
	if stats.DominanceComparisons == 0 {
		t.Fatalf("expected dominance comparisons to be counted: %+v", stats)
	}

	reversed := cloneJoinOrderDPStateMap(makeJoinOrderParetoMixedCompatibilityBenchmarkStates(64))
	reverseStats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesMeasured(reversed, &reverseStats)
	if stats.FingerprintEntries != reverseStats.FingerprintEntries ||
		stats.FingerprintBuckets != reverseStats.FingerprintBuckets ||
		stats.GroupedCandidates != reverseStats.GroupedCandidates ||
		stats.Groups != reverseStats.Groups {
		t.Fatalf("stage work counters depend on map iteration: forward=%+v reverse=%+v", stats, reverseStats)
	}
}

func TestJoinOrderParetoFrontierWidthShapes(t *testing.T) {
	for _, count := range []int{17, 64, 128} {
		for _, shape := range []struct {
			name string
			wide bool
			want int
		}{
			{"narrow", false, 1},
			{"wide", true, count},
		} {
			t.Run(fmt.Sprintf("%s/states_%d", shape.name, count), func(t *testing.T) {
				base := makeJoinOrderParetoShapeWorkload(count, shape.wide)
				strategies := []struct {
					name string
					run func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
				}{
					{"pairwise", pruneJoinOrderDominatedStatesPairwise},
					{"incremental", pruneJoinOrderDominatedStatesIncremental},
					{"partitioned_incremental", pruneJoinOrderDominatedStatesIncrementalPartitioned},
					{"production_batch", pruneJoinOrderDominatedStatesMeasured},
				}
				for _, strategy := range strategies {
					got := cloneJoinOrderDPStateMap(base)
					stats := joinOrderParetoPruneStats{}
					strategy.run(got, &stats)
					if len(got) != shape.want {
						t.Errorf("%s frontier width=%d, want %d", strategy.name, len(got), shape.want)
					}
					if stats.DominanceComparisons < 0 {
						t.Errorf("%s reported negative comparisons: %+v", strategy.name, stats)
					}
				}
			})
		}
	}
}

func BenchmarkJoinOrderParetoFrontierWidthShapes(b *testing.B) {
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{"narrow_frontier", func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoShapeWorkload(n, false)
		}},
		{"wide_frontier", func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoShapeWorkload(n, true)
		}},
	}
	strategies := []struct {
		name string
		run func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
	}{
		{"pairwise", pruneJoinOrderDominatedStatesPairwise},
		{"incremental", pruneJoinOrderDominatedStatesIncremental},
		{"partitioned_incremental", pruneJoinOrderDominatedStatesIncrementalPartitioned},
		{"production_batch", pruneJoinOrderDominatedStatesMeasured},
	}
	for _, workload := range workloads {
		for _, count := range []int{32, 64, 128, 256} {
			base := workload.make(count)
			for _, strategy := range strategies {
				b.Run(fmt.Sprintf("%s/states_%d/%s", workload.name, count, strategy.name), func(b *testing.B) {
					b.ReportAllocs()
					stats := joinOrderParetoPruneStats{}
					frontierWidth := 0
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderDPStateMap(base)
						stats = joinOrderParetoPruneStats{}
						b.StartTimer()
						strategy.run(states, &stats)
						frontierWidth = len(states)
					}
					b.ReportMetric(float64(stats.DominanceComparisons), "comparisons/op")
					b.ReportMetric(float64(frontierWidth), "frontier-width/op")
					b.ReportMetric(float64(len(base)-frontierWidth)/float64(len(base)), "pruned-ratio/op")
				})
			}
		}
	}
}

func TestJoinOrderParetoStrategiesRandomizedDifferential(t *testing.T) {
	for seed := int64(1); seed <= 128; seed++ {
		for _, count := range []int{2, 8, 16, 17, 32, 64, 96} {
			rng := rand.New(rand.NewSource(seed*1000 + int64(count)))
			states := make(map[string]joinOrderDPState, count)
			for i := 0; i < count; i++ {
				// Vary compatibility shapes as well as scalar and histogram
				// values. Some candidates deliberately share a schema so that
				// dominance is exercised inside each compatibility partition.
				schema := rng.Intn(4)
				distinct := map[string]uint64{}
				maximum := map[string]uint64{}
				histograms := map[string]map[string]uint64{}
				for column := 0; column < schema; column++ {
					name := fmt.Sprintf("c%d", column)
					distinct[name] = uint64(1 + rng.Intn(40))
					maximum[name] = uint64(1 + rng.Intn(12))
					buckets := map[string]uint64{}
					for bucket := 0; bucket < 1+rng.Intn(3); bucket++ {
						buckets[fmt.Sprintf("v%d", bucket)] = uint64(1 + rng.Intn(8))
					}
					histograms[name] = buckets
				}
				states[fmt.Sprintf("random-%03d", i)] = joinOrderDPState{
					work: uint64(1 + rng.Intn(500)),
					rows: uint64(1 + rng.Intn(500)),
					feedbackApplied: rng.Intn(2) == 0,
					heuristic: rng.Intn(3) == 0,
					distinct: distinct,
					maxFrequency: maximum,
					valueFrequency: histograms,
				}
			}

			want := cloneJoinOrderDPStateMap(states)
			pruneJoinOrderDominatedStatesPairwise(want, nil)
			strategies := []struct {
				name string
				run func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
			}{
				{"incremental", pruneJoinOrderDominatedStatesIncremental},
				{"partitioned_incremental", pruneJoinOrderDominatedStatesIncrementalPartitioned},
				{"adaptive", func(input map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
					pruneJoinOrderDominatedStatesAdaptive(input, stats)
				}},
			}
			for _, strategy := range strategies {
				got := cloneJoinOrderDPStateMap(states)
				strategy.run(got, nil)
				if len(got) != len(want) {
					t.Fatalf("seed=%d count=%d strategy=%s: frontier size=%d pairwise=%d",
						seed, count, strategy.name, len(got), len(want))
				}
				for key := range want {
					if _, ok := got[key]; !ok {
						t.Fatalf("seed=%d count=%d strategy=%s: missing frontier key %q",
							seed, count, strategy.name, key)
					}
				}
			}
		}
	}
}

func BenchmarkJoinOrderParetoStrategyCalibration(b *testing.B) {
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{"mixed", makeJoinOrderParetoMixedCompatibilityBenchmarkStates},
		{"same_cardinality_different_keys", makeJoinOrderParetoSameCardinalityDifferentKeys},
		{"same_outer_different_bucket_keys", makeJoinOrderParetoSameOuterDifferentBucketKeys},
		{"adaptive_matrix", func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoAdaptiveMatrixStates(n, 16, 50)
		}},
	}
	strategies := []struct {
		name string
		run func(map[string]joinOrderDPState, *joinOrderParetoPruneStats)
	}{
		{"pairwise", pruneJoinOrderDominatedStatesPairwise},
		{"incremental", pruneJoinOrderDominatedStatesIncremental},
		{"partitioned_incremental", pruneJoinOrderDominatedStatesIncrementalPartitioned},
		{"production_batch", pruneJoinOrderDominatedStatesMeasured},
	}
	for _, workload := range workloads {
		for _, count := range []int{16, 32, 64, 128, 256} {
			base := workload.make(count)
			for _, strategy := range strategies {
				b.Run(fmt.Sprintf("%s/states_%d/%s", workload.name, count, strategy.name), func(b *testing.B) {
					b.ReportAllocs()
					var stats joinOrderParetoPruneStats
					frontierWidth := 0
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderDPStateMap(base)
						stats = joinOrderParetoPruneStats{}
						b.StartTimer()
						strategy.run(states, &stats)
						frontierWidth = len(states)
					}
					b.ReportMetric(float64(stats.DominanceComparisons), "comparisons/op")
					b.ReportMetric(float64(stats.FingerprintEntries), "fingerprint-entries/op")
					b.ReportMetric(float64(stats.FingerprintBuckets), "fingerprint-buckets/op")
					b.ReportMetric(float64(stats.SortComparisons), "sort-comparisons/op")
					b.ReportMetric(float64(stats.GroupedCandidates), "grouped-candidates/op")
					b.ReportMetric(float64(stats.Groups), "groups/op")
					b.ReportMetric(float64(frontierWidth), "frontier-width/op")
					b.ReportMetric(float64(len(base)-frontierWidth)/float64(len(base)), "pruned-ratio/op")
				})
			}
		}
	}
}

func BenchmarkJoinOrderParetoSmallFrontierStrategies(b *testing.B) {
	for _, count := range []int{4, 8, 12, 16, 20, 24, 32} {
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		b.Run(fmt.Sprintf("states_%d/pairwise", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStatesPairwise(states, nil)
			}
		})
		b.Run(fmt.Sprintf("states_%d/keyset_partition", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStatesMeasured(states, nil)
			}
		})
	}
}


func TestJoinOrderParetoPruningComparisonCountIsDeterministic(t *testing.T) {
	for _, count := range []int{8, 16, 17, 64, 128} {
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		keys := make([]string, 0, len(base))
		for key := range base {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		forward := make(map[string]joinOrderDPState, len(base))
		reverse := make(map[string]joinOrderDPState, len(base))
		for _, key := range keys {
			forward[key] = base[key]
		}
		for i := len(keys) - 1; i >= 0; i-- {
			reverse[keys[i]] = base[keys[i]]
		}

		forwardStats := joinOrderParetoPruneStats{}
		reverseStats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesMeasured(forward, &forwardStats)
		pruneJoinOrderDominatedStatesMeasured(reverse, &reverseStats)
		if !reflect.DeepEqual(forwardStats, reverseStats) {
			t.Fatalf("count=%d: stats depend on insertion order: forward=%+v reverse=%+v",
				count, forwardStats, reverseStats)
		}
		if len(forward) != len(reverse) {
			t.Fatalf("count=%d: frontier size differs: forward=%d reverse=%d",
				count, len(forward), len(reverse))
		}
		for key := range forward {
			if _, ok := reverse[key]; !ok {
				t.Fatalf("count=%d: reverse frontier omitted %q", count, key)
			}
		}
	}
}


func TestJoinOrderParetoDominanceStageDiagnostics(t *testing.T) {
	states := map[string]joinOrderDPState{
		"a": {
			work: 10, rows: 10,
			distinct: map[string]uint64{"customer": 10},
			maxFrequency: map[string]uint64{"customer": 1},
			valueFrequency: map[string]map[string]uint64{
				"customer": {"c1": 1, "c2": 1},
			},
		},
		"b": {
			work: 20, rows: 20,
			distinct: map[string]uint64{"customer": 5},
			maxFrequency: map[string]uint64{"customer": 2},
			valueFrequency: map[string]map[string]uint64{
				"customer": {"c1": 1, "c2": 1},
			},
		},
	}
	stats := joinOrderParetoPruneStats{}
	pruneJoinOrderDominatedStatesPairwise(states, &stats)
	if stats.DominanceComparisons != 2 || stats.ScalarChecks != 2 {
		t.Fatalf("unexpected scalar diagnostics: %+v", stats)
	}
	if stats.ScalarRejects != 1 || stats.MapShapeChecks != 1 || stats.MapShapeRejects != 0 {
		t.Fatalf("unexpected early-stage diagnostics: %+v", stats)
	}
	if stats.DistinctEntriesChecked != 1 || stats.DistinctRejects != 0 ||
		stats.MaxFrequencyEntriesChecked != 1 || stats.MaxFrequencyRejects != 0 {
		t.Fatalf("unexpected scalar-map diagnostics: %+v", stats)
	}
	if stats.HistogramMapsChecked != 1 || stats.HistogramBucketsChecked != 2 ||
		stats.HistogramRejects != 0 {
		t.Fatalf("unexpected histogram diagnostics: %+v", stats)
	}
	if len(states) != 1 {
		t.Fatalf("expected one nondominated state, got %d", len(states))
	}
}


func makeJoinOrderParetoDominanceBenchmarkPairs() map[string][2]joinOrderDPState {
	base := func(leftWork, rightWork uint64) [2]joinOrderDPState {
		return [2]joinOrderDPState{
			{work: leftWork, rows: leftWork, distinct: map[string]uint64{}, maxFrequency: map[string]uint64{}, valueFrequency: map[string]map[string]uint64{}},
			{work: rightWork, rows: rightWork, distinct: map[string]uint64{}, maxFrequency: map[string]uint64{}, valueFrequency: map[string]map[string]uint64{}},
		}
	}
	scalarReject := base(20, 10)
	distinctReject := base(10, 20)
	distinctReject[0].distinct["customer"] = 1
	distinctReject[1].distinct["customer"] = 2
	histogramReject := base(10, 20)
	histogramReject[0].valueFrequency["customer"] = map[string]uint64{"c1": 2, "c2": 3}
	histogramReject[1].valueFrequency["customer"] = map[string]uint64{"c1": 2, "c3": 3}
	histogramMatch := base(10, 20)
	histogramMatch[0].valueFrequency["customer"] = map[string]uint64{"c1": 2, "c2": 3}
	histogramMatch[1].valueFrequency["customer"] = map[string]uint64{"c1": 2, "c2": 3}
	return map[string][2]joinOrderDPState{
		"scalar_reject": scalarReject,
		"distinct_reject": distinctReject,
		"histogram_reject": histogramReject,
		"histogram_full_match": histogramMatch,
	}
}

func TestJoinOrderParetoMeasuredDominanceMatchesUnmeasured(t *testing.T) {
	for name, pair := range makeJoinOrderParetoDominanceBenchmarkPairs() {
		want := joinOrderDPStateDominates(pair[0], pair[1])
		stats := joinOrderParetoPruneStats{}
		got := joinOrderDPStateDominatesMeasured(pair[0], pair[1], &stats)
		if got != want {
			t.Fatalf("%s: measured result=%t, unmeasured result=%t", name, got, want)
		}
		if stats.ScalarChecks != 1 {
			t.Fatalf("%s: scalar checks=%d, want 1", name, stats.ScalarChecks)
		}
	}
}

var joinOrderParetoDominanceBenchmarkSink bool

func BenchmarkJoinOrderParetoDominanceStages(b *testing.B) {
	pairs := makeJoinOrderParetoDominanceBenchmarkPairs()
	for name, pair := range pairs {
		for _, measured := range []bool{false, true} {
			mode := "unmeasured"
			if measured { mode = "measured" }
			b.Run(name+"/"+mode, func(b *testing.B) {
				b.ReportAllocs()
				var stats joinOrderParetoPruneStats
				result := false
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if measured {
						result = joinOrderDPStateDominatesMeasured(pair[0], pair[1], &stats)
					} else {
						result = joinOrderDPStateDominates(pair[0], pair[1])
					}
				}
				joinOrderParetoDominanceBenchmarkSink = result
				if measured {
					b.ReportMetric(float64(stats.ScalarRejects)/float64(b.N), "scalar-rejects/op")
					b.ReportMetric(float64(stats.DistinctEntriesChecked)/float64(b.N), "distinct-entries/op")
					b.ReportMetric(float64(stats.HistogramBucketsChecked)/float64(b.N), "histogram-buckets/op")
				}
			})
		}
	}
}


func TestJoinOrderParetoFastPathMatchesMeasuredRandomized(t *testing.T) {
	rng := rand.New(rand.NewSource(1297))
	for sample := 0; sample < 512; sample++ {
		makeState := func() joinOrderDPState {
			state := joinOrderDPState{
				work: uint64(rng.Intn(1000)),
				rows: uint64(rng.Intn(500)),
				feedbackApplied: rng.Intn(2) == 0,
				heuristic: rng.Intn(2) == 0,
				distinct: make(map[string]uint64),
				maxFrequency: make(map[string]uint64),
				valueFrequency: make(map[string]map[string]uint64),
			}
			for i := 0; i < rng.Intn(5); i++ {
				state.distinct[fmt.Sprintf("d%d", rng.Intn(6))] = uint64(rng.Intn(100))
			}
			for i := 0; i < rng.Intn(5); i++ {
				state.maxFrequency[fmt.Sprintf("m%d", rng.Intn(6))] = uint64(rng.Intn(50))
			}
			for i := 0; i < rng.Intn(4); i++ {
				buckets := make(map[string]uint64)
				for j := 0; j < rng.Intn(4); j++ {
					buckets[fmt.Sprintf("v%d", rng.Intn(5))] = uint64(rng.Intn(20))
				}
				state.valueFrequency[fmt.Sprintf("h%d", rng.Intn(5))] = buckets
			}
			return state
		}
		left, right := makeState(), makeState()
		want := joinOrderDPStateDominatesMeasured(left, right, nil)
		got := joinOrderDPStateDominates(left, right)
		if got != want {
			t.Fatalf("sample=%d: fast path=%t measured predicate=%t; left=%+v right=%+v",
				sample, got, want, left, right)
		}
	}
}


func TestJoinOrderParetoIncrementalMatchesBatchPruning(t *testing.T) {
	for seed := int64(1); seed <= 160; seed++ {
		count := 2 + int(seed%95)
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		rng := rand.New(rand.NewSource(seed))
		for key, state := range base {
			state.work = uint64(1 + rng.Intn(1000))
			state.rows = uint64(1 + rng.Intn(500))
			state.feedbackApplied = rng.Intn(2) == 0
			state.heuristic = rng.Intn(2) == 0
			for statKey := range state.distinct {
				state.distinct[statKey] = uint64(1 + rng.Intn(100))
			}
			for statKey := range state.maxFrequency {
				state.maxFrequency[statKey] = uint64(1 + rng.Intn(50))
			}
			for statKey, buckets := range state.valueFrequency {
				for bucketKey := range buckets {
					buckets[bucketKey] = uint64(1 + rng.Intn(20))
				}
				state.valueFrequency[statKey] = buckets
			}
			base[key] = state
		}
		batch := cloneJoinOrderDPStateMap(base)
		incremental := cloneJoinOrderDPStateMap(base)
		incrementalAgain := cloneJoinOrderDPStateMap(base)
		batchStats := joinOrderParetoPruneStats{}
		incrementalStats := joinOrderParetoPruneStats{}
		repeatedStats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesMeasured(batch, &batchStats)
		pruneJoinOrderDominatedStatesIncremental(incremental, &incrementalStats)
		pruneJoinOrderDominatedStatesIncremental(incrementalAgain, &repeatedStats)
		if !reflect.DeepEqual(incrementalStats, repeatedStats) {
			t.Fatalf("seed=%d: incremental diagnostics are not deterministic: first=%+v second=%+v",
				seed, incrementalStats, repeatedStats)
		}
		batchKeys := make([]string, 0, len(batch))
		incrementalKeys := make([]string, 0, len(incremental))
		for key := range batch {
			batchKeys = append(batchKeys, key)
		}
		for key := range incremental {
			incrementalKeys = append(incrementalKeys, key)
		}
		sort.Strings(batchKeys)
		sort.Strings(incrementalKeys)
		if !reflect.DeepEqual(incrementalKeys, batchKeys) {
			t.Fatalf("seed=%d count=%d: incremental frontier differs: got=%v want=%v",
				seed, count, incrementalKeys, batchKeys)
		}
	}
}

func BenchmarkJoinOrderParetoIncrementalVsBatch(b *testing.B) {
	for _, count := range []int{32, 64, 128, 256} {
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		b.Run(fmt.Sprintf("batch/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStates(states)
			}
		})
		b.Run(fmt.Sprintf("incremental/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStatesIncremental(states, nil)
			}
		})
	}
}


func TestJoinOrderParetoIncrementalPartitionedMatchesBatch(t *testing.T) {
	for seed := int64(1299); seed < 1459; seed++ {
		count := 17 + int(seed%112)
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		rng := rand.New(rand.NewSource(seed))
		for key, state := range base {
			state.work = uint64(1 + rng.Intn(2000))
			state.rows = uint64(1 + rng.Intn(1000))
			state.feedbackApplied = rng.Intn(2) == 0
			state.heuristic = rng.Intn(2) == 0
			for statKey := range state.distinct { state.distinct[statKey] = uint64(1 + rng.Intn(200)) }
			for statKey := range state.maxFrequency { state.maxFrequency[statKey] = uint64(1 + rng.Intn(100)) }
			for statKey, buckets := range state.valueFrequency {
				for bucketKey := range buckets { buckets[bucketKey] = uint64(1 + rng.Intn(50)) }
				state.valueFrequency[statKey] = buckets
			}
			base[key] = state
		}
		batch := cloneJoinOrderDPStateMap(base)
		partitioned := cloneJoinOrderDPStateMap(base)
		batchStats := joinOrderParetoPruneStats{}
		partitionedStats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesMeasured(batch, &batchStats)
		pruneJoinOrderDominatedStatesIncrementalPartitioned(partitioned, &partitionedStats)
		batchKeys := make([]string, 0, len(batch))
		partitionedKeys := make([]string, 0, len(partitioned))
		for key := range batch { batchKeys = append(batchKeys, key) }
		for key := range partitioned { partitionedKeys = append(partitionedKeys, key) }
		sort.Strings(batchKeys)
		sort.Strings(partitionedKeys)
		if !reflect.DeepEqual(partitionedKeys, batchKeys) {
			t.Fatalf("seed=%d count=%d: partitioned incremental=%v batch=%v", seed, count, partitionedKeys, batchKeys)
		}
		again := cloneJoinOrderDPStateMap(base)
		againStats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesIncrementalPartitioned(again, &againStats)
		if !reflect.DeepEqual(partitionedStats, againStats) {
			t.Fatalf("seed=%d: partitioned diagnostics differ: first=%+v second=%+v", seed, partitionedStats, againStats)
		}
	}
}

func BenchmarkJoinOrderParetoPartitionedIncrementalVsBatch(b *testing.B) {
	for _, count := range []int{32, 64, 128, 256, 512} {
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		b.Run(fmt.Sprintf("batch/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStates(states)
			}
		})
		b.Run(fmt.Sprintf("incremental_partitioned/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				states := cloneJoinOrderDPStateMap(base)
				b.StartTimer()
				pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
			}
		})
	}
}

func TestJoinOrderParetoAdaptiveStrategySelection(t *testing.T) {
	tests := []struct {
		name string
		candidates, groups int
		want joinOrderParetoPruneStrategy
	}{
		{"empty", 0, 0, joinOrderParetoStrategyPairwise},
		{"small mixed", 16, 8, joinOrderParetoStrategyPairwise},
		{"large homogeneous", 128, 1, joinOrderParetoStrategyIncremental},
		{"large mixed", 128, 2, joinOrderParetoStrategyPartitionedIncremental},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := selectJoinOrderParetoPruneStrategy(tt.candidates, tt.groups); got != tt.want {
				t.Fatalf("strategy=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestJoinOrderParetoAdaptiveMatchesBatchRandomized(t *testing.T) {
	for seed := int64(1300); seed < 1500; seed++ {
		count := 2 + int(seed%150)
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		rng := rand.New(rand.NewSource(seed))
		for key, state := range base {
			state.work = uint64(1 + rng.Intn(5000))
			state.rows = uint64(1 + rng.Intn(2500))
			state.feedbackApplied = rng.Intn(2) == 0
			state.heuristic = rng.Intn(2) == 0
			for statKey := range state.distinct { state.distinct[statKey] = uint64(1 + rng.Intn(500)) }
			for statKey := range state.maxFrequency { state.maxFrequency[statKey] = uint64(1 + rng.Intn(250)) }
			for statKey, buckets := range state.valueFrequency {
				for bucketKey := range buckets { buckets[bucketKey] = uint64(1 + rng.Intn(100)) }
				state.valueFrequency[statKey] = buckets
			}
			base[key] = state
		}
		want := cloneJoinOrderDPStateMap(base)
		got := cloneJoinOrderDPStateMap(base)
		pruneJoinOrderDominatedStates(want)
		stats := joinOrderParetoPruneStats{}
		pruneJoinOrderDominatedStatesAdaptive(got, &stats)
		wantKeys := make([]string, 0, len(want))
		gotKeys := make([]string, 0, len(got))
		for key := range want { wantKeys = append(wantKeys, key) }
		for key := range got { gotKeys = append(gotKeys, key) }
		sort.Strings(wantKeys)
		sort.Strings(gotKeys)
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Fatalf("seed=%d: adaptive frontier=%v, batch=%v", seed, gotKeys, wantKeys)
		}
		if stats.Candidates != count { t.Fatalf("seed=%d: candidates=%d, want %d", seed, stats.Candidates, count) }
	}
}

func BenchmarkJoinOrderParetoAdaptiveVsBatch(b *testing.B) {
	for _, count := range []int{16, 32, 64, 128, 256, 512} {
		base := makeJoinOrderParetoMixedCompatibilityBenchmarkStates(count)
		b.Run(fmt.Sprintf("batch/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer(); states := cloneJoinOrderDPStateMap(base); b.StartTimer()
				pruneJoinOrderDominatedStates(states)
			}
		})
		b.Run(fmt.Sprintf("adaptive/states_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer(); states := cloneJoinOrderDPStateMap(base); b.StartTimer()
				pruneJoinOrderDominatedStatesAdaptive(states, nil)
			}
		})
	}
}


// makeJoinOrderParetoAdaptiveMatrixStates independently controls the number
// of compatibility groups and the density of dominance relationships.
// densityPercent=0 creates an antichain within each group; 100 creates a
// monotone chain. Intermediate values combine both shapes.
func makeJoinOrderParetoAdaptiveMatrixStates(count, groupCount, densityPercent int) map[string]joinOrderDPState {
	if groupCount < 1 { groupCount = 1 }
	if groupCount > count { groupCount = count }
	if densityPercent < 0 { densityPercent = 0 }
	if densityPercent > 100 { densityPercent = 100 }
	states := make(map[string]joinOrderDPState, count)
	groupSizes := make([]int, groupCount)
	for i := 0; i < count; i++ { groupSizes[i%groupCount]++ }
	groupOffsets := make([]int, groupCount)
	for i := 0; i < count; i++ {
		group := i % groupCount
		position := groupOffsets[group]
		groupOffsets[group]++
		size := groupSizes[group]
		denseCount := size * densityPercent / 100
		rows := uint64(size - position)
		if position < denseCount { rows = uint64(position + 1) }
		states[fmt.Sprintf("g%03d-c%05d", group, i)] = joinOrderDPState{
			work: uint64(position + 1), rows: rows,
			distinct: map[string]uint64{fmt.Sprintf("d%d", group): 10},
			maxFrequency: map[string]uint64{fmt.Sprintf("m%d", group): 2},
			valueFrequency: map[string]map[string]uint64{
				fmt.Sprintf("h%d", group): {"a": 3, "b": 7},
			},
		}
	}
	return states
}

func TestJoinOrderParetoAdaptiveMatrixMatchesBatch(t *testing.T) {
	for _, count := range []int{17, 64, 129} {
		for _, groups := range []int{1, 2, 8, 32} {
			if groups > count { continue }
			for _, density := range []int{0, 50, 100} {
				t.Run(fmt.Sprintf("states_%d/groups_%d/density_%d", count, groups, density), func(t *testing.T) {
					base := makeJoinOrderParetoAdaptiveMatrixStates(count, groups, density)
					want := cloneJoinOrderDPStateMap(base)
					got := cloneJoinOrderDPStateMap(base)
					pruneJoinOrderDominatedStates(want)
					pruneJoinOrderDominatedStatesAdaptive(got, nil)
					wantKeys := make([]string, 0, len(want))
					gotKeys := make([]string, 0, len(got))
					for key := range want { wantKeys = append(wantKeys, key) }
					for key := range got { gotKeys = append(gotKeys, key) }
					sort.Strings(wantKeys)
					sort.Strings(gotKeys)
					if !reflect.DeepEqual(gotKeys, wantKeys) {
						t.Fatalf("adaptive frontier differs from batch: got=%v want=%v", gotKeys, wantKeys)
					}
				})
			}
		}
	}
}

func BenchmarkJoinOrderParetoAdaptiveWorkloadMatrix(b *testing.B) {
	for _, count := range []int{64, 256, 512} {
		for _, groups := range []int{1, 4, 16, 64} {
			if groups > count { continue }
			for _, density := range []int{0, 50, 100} {
				base := makeJoinOrderParetoAdaptiveMatrixStates(count, groups, density)
				name := fmt.Sprintf("states_%d/groups_%d/density_%d", count, groups, density)
				b.Run("batch/"+name, func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderDPStateMap(base)
						b.StartTimer()
						pruneJoinOrderDominatedStates(states)
					}
				})
				b.Run("adaptive/"+name, func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						states := cloneJoinOrderDPStateMap(base)
						b.StartTimer()
						pruneJoinOrderDominatedStatesAdaptive(states, nil)
					}
				})
			}
		}
	}
}


func TestJoinOrderParetoCostEstimateBoundsAndDeterminism(t *testing.T) {
	fixtures := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "single_group", make: func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoAdaptiveMatrixStates(n, 1, 50)
		}},
		{name: "many_groups", make: func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoAdaptiveMatrixStates(n, n, 0)
		}},
		{name: "mixed", make: makeJoinOrderParetoMixedCompatibilityBenchmarkStates},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			states := fixture.make(96)
			first := estimateJoinOrderParetoCost(states)
			second := estimateJoinOrderParetoCost(states)
			if first != second {
				t.Fatalf("estimate is nondeterministic: first=%+v second=%+v", first, second)
			}
			if first.Candidates != len(states) {
				t.Fatalf("candidate count=%d, want %d", first.Candidates, len(states))
			}
			if first.CompatibilityGroups < 1 || first.CompatibilityGroups > first.Candidates {
				t.Fatalf("invalid compatibility group count: %+v", first)
			}
			if first.PartitionedComparisonUpperBound > first.UnpartitionedComparisonUpperBound {
				t.Fatalf("partitioned comparison bound exceeds global bound: %+v", first)
			}
			if first.SampledCandidates < 1 || first.SampledCandidates > joinOrderParetoCostSampleLimit {
				t.Fatalf("invalid sampled candidate count: %+v", first)
			}
			wantSamplePairs := uint64(first.SampledCandidates * (first.SampledCandidates - 1))
			if first.SampledDominanceComparisons != wantSamplePairs {
				t.Fatalf("sample comparisons=%d, want %d", first.SampledDominanceComparisons, wantSamplePairs)
			}
			if first.SampledDominanceHits > first.SampledDominanceComparisons ||
				first.SampledDominanceDensity < 0 || first.SampledDominanceDensity > 1 {
				t.Fatalf("invalid sampled dominance metrics: %+v", first)
			}
			if first.SampledFrontierWidth < 0 || first.SampledFrontierWidth > first.SampledCandidates {
				t.Fatalf("invalid sampled frontier width: %+v", first)
			}
			if fixture.name == "single_group" && first.PartitionedComparisonUpperBound != first.UnpartitionedComparisonUpperBound {
				t.Fatalf("single-group bounds should match: %+v", first)
			}
			if fixture.name == "many_groups" && first.PartitionedComparisonUpperBound != 0 {
				t.Fatalf("unique compatibility groups should need no cross-candidate comparisons: %+v", first)
			}
		})
	}
}

func BenchmarkJoinOrderParetoCostEstimate(b *testing.B) {
	workloads := []struct {
		name string
		make func(int) map[string]joinOrderDPState
	}{
		{name: "mixed", make: makeJoinOrderParetoMixedCompatibilityBenchmarkStates},
		{name: "same_cardinality_different_keys", make: makeJoinOrderParetoSameCardinalityDifferentKeys},
		{name: "same_outer_different_bucket_keys", make: makeJoinOrderParetoSameOuterDifferentBucketKeys},
		{name: "adaptive_matrix", make: func(n int) map[string]joinOrderDPState {
			return makeJoinOrderParetoAdaptiveMatrixStates(n, 16, 50)
		}},
	}
	for _, workload := range workloads {
		for _, count := range []int{64, 256, 1024} {
			base := workload.make(count)
			b.Run(fmt.Sprintf("%s/states_%d", workload.name, count), func(b *testing.B) {
				b.ReportAllocs()
				var estimate joinOrderParetoCostEstimate
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					estimate = estimateJoinOrderParetoCost(base)
				}
				b.ReportMetric(float64(estimate.CompatibilityGroups), "groups/op")
				b.ReportMetric(float64(estimate.FingerprintEntries), "fingerprint-entries/op")
				b.ReportMetric(float64(estimate.UnpartitionedComparisonUpperBound), "global-pairs/op")
				b.ReportMetric(float64(estimate.PartitionedComparisonUpperBound), "partitioned-pairs/op")
				b.ReportMetric(float64(estimate.SampledDominanceDensity), "sample-dominance-density/op")
				b.ReportMetric(float64(estimate.SampledFrontierWidth), "sample-frontier-width/op")
				b.ReportMetric(float64(estimate.SampledDominanceComparisons), "sample-pairs/op")
			})
		}
	}
}
