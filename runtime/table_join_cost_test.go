package runtime

import (
	"testing"
)

func TestEstimateJoinCostUniformDistribution(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 1000, ProbeRows: 500, DistinctKeys: 1000,
		DuplicateRows: 0, MaxBucketRows: 1,
	})
	if got.BuildCost != 1000 || got.ProbeCost != 500 {
		t.Fatalf("unexpected base costs: %+v", got)
	}
	if got.CandidateCost != 2000 {
		t.Fatalf("candidate cost = %d, want 2000", got.CandidateCost)
	}
	if got.Skewed {
		t.Fatalf("uniform distribution reported skew: %+v", got)
	}
}

func TestEstimateJoinCostAccountsForSkewAndTracking(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 1000, DistinctKeys: 100,
		DuplicateRows: 9900, MaxBucketRows: 5000,
		TracksBuildRows: true,
	})
	if !got.Skewed || got.SkewRatio < 4 {
		t.Fatalf("expected skew warning: %+v", got)
	}
	if got.TrackingCost != 10000 {
		t.Fatalf("tracking cost = %d, want 10000", got.TrackingCost)
	}
	if got.CandidateCost != 400000 || got.WorstCaseCandidateCost != 20000000 {
		t.Fatalf("candidate/worst-case costs = %d/%d, want 400000/20000000", got.CandidateCost, got.WorstCaseCandidateCost)
	}
}

func TestEstimateJoinCostFallbackAndOverflow(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: ^uint64(0), ProbeRows: ^uint64(0),
		FallbackRows: 2,
	})
	if got.FallbackCost != ^uint64(0) || got.TotalCost != ^uint64(0) {
		t.Fatalf("expected saturating arithmetic: %+v", got)
	}
}

func TestEstimateJoinCostEmptyInputs(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{})
	if got.TotalCost != 0 || got.AverageBucket != 0 || got.Skewed {
		t.Fatalf("unexpected empty estimate: %+v", got)
	}
}

func TestEstimateJoinCostInfersDistinctKeysFromDuplicates(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 100, ProbeRows: 10, DuplicateRows: 90, MaxBucketRows: 100,
	})
	if got.AverageBucket != 10 {
		t.Fatalf("average bucket = %v, want 10", got.AverageBucket)
	}
	if !got.Skewed {
		t.Fatalf("expected a single-key distribution to be flagged: %+v", got)
	}
}

func TestEstimateJoinCostSeparatesExpectedAndWorstCaseSkew(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 1000, DistinctKeys: 100,
		DuplicateRows: 9900, MaxBucketRows: 5000,
		TracksBuildRows: true,
	})
	if got.CandidateCost != 400000 {
		t.Fatalf("expected candidate cost = %d, want 400000", got.CandidateCost)
	}
	if got.WorstCaseCandidateCost != 20000000 {
		t.Fatalf("worst-case candidate cost = %d, want 20000000", got.WorstCaseCandidateCost)
	}
	if !got.Skewed || got.SkewRatio != 50 {
		t.Fatalf("unexpected skew metrics: %+v", got)
	}
}

func TestChooseJoinStrategyUsesCostAndMemoryBudget(t *testing.T) {
	hash := EstimateJoinCost(JoinCostInput{BuildRows: 10000, ProbeRows: 10000, DistinctKeys: 10000})
	got := ChooseJoinStrategy(hash, 10000, 10000, 1<<20, 2<<20)
	if got.Strategy != JoinStrategyHash {
		t.Fatalf("strategy = %v, want hash: %+v", got.Strategy, got)
	}

	smallHash := EstimateJoinCost(JoinCostInput{BuildRows: 2, ProbeRows: 2, DistinctKeys: 2})
	got = ChooseJoinStrategy(smallHash, 2, 2, 1024, 2048)
	if got.Strategy != JoinStrategyNestedLoop {
		t.Fatalf("strategy = %v, want nested loop: %+v", got.Strategy, got)
	}

	got = ChooseJoinStrategy(hash, 10000, 10000, 3<<20, 2<<20)
	if got.Strategy != JoinStrategyNestedLoop || got.Reason != "hash build state exceeds the memory budget" {
		t.Fatalf("memory budget did not reject hash join: %+v", got)
	}
}

func TestEstimateJoinCostFromBuildMemory(t *testing.T) {
	estimate := JoinBuildMemoryEstimate{
		BuildRows: 100, HashDistinctKeys: 10, HashDuplicateRows: 85,
		MaxHashBucketRows: 40, CompositeFallbackRows: tableHashIndexRowSlotBytes * 5,
		RightMatchTracking: 16, MaterializedRowRefs: 2400,
	}
	got := EstimateJoinCostFromBuildMemory(estimate, 20)
	if got.AverageBucket != 9.5 || got.SkewRatio < 4.2 || got.SkewRatio > 4.22 {
		t.Fatalf("distribution was not transferred: %+v", got)
	}
	if got.FallbackCost != 400 || got.TrackingCost != 100 {
		t.Fatalf("fallback/tracking costs = %d/%d, want 400/100", got.FallbackCost, got.TrackingCost)
	}
	if got.EstimatedMemoryBytes != uint64(estimate.BudgetBytes()) {
		t.Fatalf("memory estimate = %d, want %d", got.EstimatedMemoryBytes, estimate.BudgetBytes())
	}
}

func TestEstimateJoinCostDoesNotCountFallbackRowsAsHashBuckets(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 50, ProbeRows: 20, FallbackRows: 50,
	})
	if got.AverageBucket != 0 || got.CandidateCost != 0 || got.WorstCaseCandidateCost != 0 {
		t.Fatalf("fallback-only build rows leaked into hash estimate: %+v", got)
	}
	if got.FallbackCost != 4000 {
		t.Fatalf("fallback cost = %d, want 4000", got.FallbackCost)
	}
}

func TestEstimateJoinCostEmptyBuildHasNoCandidateWork(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{ProbeRows: 100})
	if got.CandidateCost != 0 || got.WorstCaseCandidateCost != 0 {
		t.Fatalf("empty build should have no candidate comparisons: %+v", got)
	}
}

func TestChooseJoinStrategyFromBuildMemoryHonorsBudget(t *testing.T) {
	estimate := JoinBuildMemoryEstimate{
		BuildRows: 100, HashDistinctKeys: 10, HashDuplicateRows: 90,
		MaxHashBucketRows: 10, HashIndexBase: 64, HashKeyStorage: 256,
		HashBucketEntries: 800,
	}
	got := ChooseJoinStrategyFromBuildMemory(estimate, 20, 1)
	if got.Strategy != JoinStrategyNestedLoop || got.Reason != "hash build state exceeds the memory budget" {
		t.Fatalf("expected memory budget to reject hash plan: %+v", got)
	}
	got = ChooseJoinStrategyFromBuildMemory(estimate, 20, 1<<20)
	if got.Strategy != JoinStrategyHash {
		t.Fatalf("expected hash plan within budget: %+v", got)
	}
}

func TestEstimateJoinCostFromOperatorStats(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 100, ProbeRows: 20, CandidatePairs: 35, CandidatePairsObserved: true, Matches: 12,
		JoinHashDistinctKeys: 10, JoinHashDuplicateRows: 70,
		JoinMaxHashBucketRows: 40, JoinHashIndexBytes: 4096,
		JoinMatchTrackingBytes: 128, JoinFallbackIndexBytes: 64,
	}
	got := EstimateJoinCostFromOperatorStats(stats)
	if got.AverageBucket != 8 || got.SkewRatio != 5 || !got.Skewed {
		t.Fatalf("unexpected hash distribution estimate: %+v", got)
	}
	if got.FallbackCost != 0 {
		t.Fatalf("observed candidate telemetry already includes fallback comparisons; fallback cost = %d, want 0", got.FallbackCost)
	}
	if got.EstimatedMemoryBytes != 4288 {
		t.Fatalf("estimated memory = %d, want 4288", got.EstimatedMemoryBytes)
	}
	if got.TrackingCost != 100 {
		t.Fatalf("tracking cost = %d, want 100", got.TrackingCost)
	}
	if !got.HasObservedCandidates || got.ObservedCandidatePairs != 35 || got.CandidateCost != 140 {
		t.Fatalf("observed candidate telemetry was not applied: %+v", got)
	}
}

func TestEstimateJoinCostFromOperatorStatsSaturatesAndClamps(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 5, ProbeRows: ^uint64(0),
		JoinHashDistinctKeys: ^uint64(0), JoinHashDuplicateRows: ^uint64(0),
		JoinHashIndexBytes: ^uint64(0), JoinFallbackIndexBytes: 1,
	}
	got := EstimateJoinCostFromOperatorStats(stats)
	if got.EstimatedMemoryBytes != ^uint64(0) {
		t.Fatalf("memory estimate did not saturate: %+v", got)
	}
	if got.FallbackCost != 0 {
		t.Fatalf("fallback rows should clamp to zero when hash rows exceed build rows: %+v", got)
	}
}

func TestChooseJoinStrategyFromOperatorStats(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 10000, ProbeRows: 10000,
		JoinHashDistinctKeys: 10000, JoinHashIndexBytes: 1024,
	}
	got := ChooseJoinStrategyFromOperatorStats(stats, 1<<20)
	if got.Strategy != JoinStrategyHash {
		t.Fatalf("expected hash strategy from observed stats: %+v", got)
	}
	got = ChooseJoinStrategyFromOperatorStats(stats, 512)
	if got.Strategy != JoinStrategyNestedLoop || got.Reason != "hash build state exceeds the memory budget" {
		t.Fatalf("expected observed memory usage to reject hash strategy: %+v", got)
	}
}

func TestEstimateJoinCostFromUnobservedStatsDoesNotAssumeFallbackOrZeroCandidates(t *testing.T) {
	got := EstimateJoinCostFromOperatorStats(TableOperatorStats{
		BuildRows: 100,
		ProbeRows: 20,
	})
	if got.FallbackCost != 0 {
		t.Fatalf("missing distribution telemetry was treated as fallback-only: %+v", got)
	}
	if got.HasObservedCandidates {
		t.Fatalf("missing candidate telemetry was treated as an observed zero: %+v", got)
	}
	if got.CandidateCost != 800 || !got.UsedHeuristicCardinality || got.HasObservedBuildDistribution {
		t.Fatalf("unknown distribution should use square-root cardinality prior: %+v", got)
	}
}

func TestEstimateJoinCostFromObservedAllFallbackBuild(t *testing.T) {
	got := EstimateJoinCostFromOperatorStats(TableOperatorStats{
		BuildRows: 5, ProbeRows: 3, CandidatePairs: 7,
		CandidatePairsObserved: true,
		JoinFallbackIndexBytes: uint64(5 * tableHashIndexRowSlotBytes),
	})
	if got.FallbackCost != 0 || got.CandidateCost != 28 || !got.HasObservedCandidates {
		t.Fatalf("observed all-fallback execution was not accounted from actual candidates: %+v", got)
	}
}

func TestEstimateJoinCostObservedCandidatesDoNotDoubleCountFallback(t *testing.T) {
	observed := EstimateJoinCost(JoinCostInput{
		BuildRows: 100, ProbeRows: 20, DistinctKeys: 10,
		FallbackRows: 5, CandidatePairs: 37, HasObservedCandidates: true,
	})
	if observed.CandidateCost != 148 || observed.FallbackCost != 0 || observed.TotalCost != 268 {
		t.Fatalf("observed candidate comparisons were double-counted: %+v", observed)
	}

	estimated := EstimateJoinCost(JoinCostInput{
		BuildRows: 100, ProbeRows: 20, DistinctKeys: 10,
		FallbackRows: 5,
	})
	if estimated.FallbackCost != 400 {
		t.Fatalf("without observed candidates, fallback estimate = %d, want 400", estimated.FallbackCost)
	}
}

func TestEstimateJoinCostUsesObservedCandidatePairs(t *testing.T) {
	estimated := EstimateJoinCost(JoinCostInput{
		BuildRows: 1000, ProbeRows: 100, DistinctKeys: 10,
	})
	if estimated.HasObservedCandidates {
		t.Fatalf("synthetic estimate unexpectedly marked as observed: %+v", estimated)
	}
	observed := EstimateJoinCost(JoinCostInput{
		BuildRows: 1000, ProbeRows: 100, DistinctKeys: 10,
		CandidatePairs: 7, HasObservedCandidates: true,
	})
	if !observed.HasObservedCandidates || observed.ObservedCandidateCost != 28 || observed.CandidateCost != 28 {
		t.Fatalf("observed candidate count did not override estimate: %+v", observed)
	}
	if observed.WorstCaseCandidateCost != 40000 {
		t.Fatalf("worst-case bound lost after calibration: %+v", observed)
	}
}

func TestEstimateJoinCostUsesObservedCardinalityInsteadOfPrior(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 100, ProbeRows: 20, DuplicateRows: 90,
	})
	if got.CandidateCost != 800 || got.UsedHeuristicCardinality || !got.HasObservedBuildDistribution {
		t.Fatalf("observed duplicate distribution did not override prior: %+v", got)
	}
}

func TestIntegerSqrtCeilBoundariesAndOverflow(t *testing.T) {
	for _, test := range []struct{ n, want uint64 }{
		{0, 0}, {1, 1}, {2, 2}, {3, 2}, {4, 2}, {8, 3},
		{9, 3}, {10, 4}, {15, 4}, {16, 4},
		{^uint64(0), 1<<32},
	} {
		if got := integerSqrtCeil(test.n); got != test.want {
			t.Errorf("integerSqrtCeil(%d)=%d, want %d", test.n, got, test.want)
		}
	}
}

func TestEstimateJoinCostFromOperatorStatsPreservesShortCircuitTelemetry(t *testing.T) {
	got := EstimateJoinCostFromOperatorStats(TableOperatorStats{
		BuildRows: 100, ProbeRows: 20, CandidatePairs: 25,
		CandidatePairsObserved: true, ShortCircuitProbeRows: 7,
		ShortCircuitProbeRowsObserved: true,
	})
	if !got.HasObservedCandidates || !got.HasObservedShortCircuit ||
		got.ShortCircuitProbeRows != 7 || got.CandidateCost != 100 {
		t.Fatalf("short-circuit telemetry was not preserved independently of candidate cost: %+v", got)
	}

	// Candidate-pair observation is independent of LeftSemi short-circuit
	// observation. A regular inner join must not imply a measured zero.
	nonSemi := EstimateJoinCostFromOperatorStats(TableOperatorStats{
		BuildRows: 100, ProbeRows: 20, CandidatePairs: 25,
		CandidatePairsObserved: true,
	})
	if nonSemi.HasObservedShortCircuit {
		t.Fatalf("candidate telemetry incorrectly implied observed short-circuit state: %+v", nonSemi)
	}

	// An observed zero is meaningful: the LeftSemi scan completed but no
	// probe row needed to short-circuit after a match.
	observedZero := EstimateJoinCostFromOperatorStats(TableOperatorStats{
		BuildRows: 100, ProbeRows: 20,
		CandidatePairsObserved: true, ShortCircuitProbeRowsObserved: true,
	})
	if !observedZero.HasObservedShortCircuit || observedZero.ShortCircuitProbeRows != 0 {
		t.Fatalf("observed zero short-circuit state was lost: %+v", observedZero)
	}

	unknown := EstimateJoinCostFromOperatorStats(TableOperatorStats{BuildRows: 100, ProbeRows: 20})
	if unknown.HasObservedShortCircuit || unknown.ShortCircuitProbeRows != 0 {
		t.Fatalf("unobserved short-circuit state was reported as measured: %+v", unknown)
	}
}


func TestEstimateJoinCardinalityAcrossJoinKinds(t *testing.T) {
	tests := []struct {
		kind JoinKind
		want uint64
	}{
		{JoinKindInner, 100},
		{JoinKindLeftOuter, 100},
		{JoinKindRightOuter, 100},
		{JoinKindFullOuter, 100},
		{JoinKindLeftAnti, 0},
		{JoinKindRightAnti, 0},
		{JoinKindLeftSemi, 10},
		{JoinKindRightSemi, 10},
	}
	for _, test := range tests {
		got, err := EstimateJoinCardinality(JoinCardinalityInput{
			Kind: test.kind, LeftRows: 10, RightRows: 10,
			LeftDistinctKeys: 1, RightDistinctKeys: 1,
		})
		if err != nil { t.Fatal(err) }
		if got.Rows != test.want || got.InnerMatches != 100 || !got.UsedHeuristic {
			t.Errorf("kind %v: estimate=%+v, want rows=%d and 100 inner matches", test.kind, got, test.want)
		}
	}
}

func TestEstimateJoinCardinalityHandlesEmptyInputsAndOverflow(t *testing.T) {
	empty, err := EstimateJoinCardinality(JoinCardinalityInput{
		Kind: JoinKindFullOuter, LeftRows: 7, RightRows: 0,
	})
	if err != nil { t.Fatal(err) }
	if empty.Rows != 7 || empty.InnerMatches != 0 || empty.UsedHeuristic {
		t.Fatalf("empty-side full outer estimate=%+v, want exact 7 rows", empty)
	}

	inconsistent, err := EstimateJoinCardinality(JoinCardinalityInput{
		Kind: JoinKindInner, LeftRows: 10, RightRows: 10,
		LeftDistinctKeys: 1000, RightDistinctKeys: 1,
	})
	if err != nil { t.Fatal(err) }
	if inconsistent.Rows != 10 {
		t.Fatalf("distinct estimate exceeding input rows was not clamped: %+v", inconsistent)
	}

	overflow, err := EstimateJoinCardinality(JoinCardinalityInput{
		Kind: JoinKindInner, LeftRows: ^uint64(0), RightRows: ^uint64(0),
		LeftDistinctKeys: 1, RightDistinctKeys: 1,
	})
	if err != nil { t.Fatal(err) }
	if overflow.Rows != ^uint64(0) || overflow.InnerMatches != ^uint64(0) {
		t.Fatalf("cardinality overflow did not saturate: %+v", overflow)
	}
}

func TestEstimateJoinCardinalityUsesHeuristicWhenDistinctCountsMissing(t *testing.T) {
	got, err := EstimateJoinCardinality(JoinCardinalityInput{
		Kind: JoinKindInner, LeftRows: 100, RightRows: 25,
	})
	if err != nil { t.Fatal(err) }
	if !got.UsedHeuristic || got.Rows != 250 || got.InnerMatches != 250 {
		t.Fatalf("missing distinct counts did not use deterministic prior: %+v", got)
	}
}

func TestEstimateJoinCostMaxBucketAloneDoesNotImplyAllDistinct(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 100, MaxBucketRows: 5000,
		HasObservedBuildDistribution: true,
	})
	if !got.HasObservedBuildDistribution || !got.UsedHeuristicCardinality {
		t.Fatalf("maximum-bucket-only evidence should retain heuristic NDV: %+v", got)
	}
	if got.AverageBucket != 100 || got.CandidateCost != 40000 {
		t.Fatalf("maximum bucket was incorrectly treated as unique-key evidence: %+v", got)
	}
	if got.SkewRatio != 50 || !got.Skewed {
		t.Fatalf("observed hot bucket was not compared with heuristic average: %+v", got)
	}
}

func TestEstimateJoinCostClampsMaximumBucketToHashableRows(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 1000, ProbeRows: 10, DistinctKeys: 1000,
		MaxBucketRows: 5000,
	})
	if got.StatisticsQuality != JoinStatisticsInconsistent || got.SkewRatio != 32 || got.WorstCaseCandidateCost != 40000 {
		t.Fatalf("maximum bucket/NDV conflict was not bounded and downgraded: %+v", got)
	}
}

func TestClassifyJoinStatisticsEvidence(t *testing.T) {
	tests := []struct {
		name string
		rows, distinct, duplicates, maxBucket uint64
		distinctObserved, duplicatesObserved, maxBucketObserved bool
		want JoinStatisticsQuality
	}{
		{"unknown", 0, 0, 0, 0, false, false, false, JoinStatisticsUnknown},
		{"heuristic", 100, 0, 0, 0, false, false, false, JoinStatisticsHeuristic},
		{"partial max bucket", 100, 0, 0, 60, false, false, true, JoinStatisticsPartial},
		{"complete exact distribution", 100, 10, 90, 20, true, true, true, JoinStatisticsComplete},
		{"complete all unique", 100, 100, 0, 1, true, true, true, JoinStatisticsComplete},
		{"conflicting counts", 100, 10, 80, 20, true, true, true, JoinStatisticsInconsistent},
		{"impossible max bucket", 100, 100, 0, 50, true, true, true, JoinStatisticsInconsistent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := classifyJoinStatistics(test.rows, test.distinct, test.duplicates, test.maxBucket,
				test.distinctObserved, test.duplicatesObserved, test.maxBucketObserved)
			if got != test.want { t.Fatalf("quality=%s, want %s", got, test.want) }
		})
	}
}

func TestEstimateJoinCostConflictingStatisticsUsePrior(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 100, DistinctKeys: 10000,
		DuplicateRows: 0, MaxBucketRows: 5000, HasObservedBuildDistribution: true,
	})
	if got.StatisticsQuality != JoinStatisticsInconsistent || !got.UsedHeuristicCardinality {
		t.Fatalf("conflicting NDV and max-bucket counters were trusted: %+v", got)
	}
	if got.AverageBucket != 100 || got.SkewRatio != 50 {
		t.Fatalf("conflicting stats did not fall back safely: %+v", got)
	}
}

func TestChooseJoinStrategyUsesConservativePartialSkewBound(t *testing.T) {
	hash := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 100, MaxBucketRows: 5000,
		HasObservedBuildDistribution: true,
	})
	if hash.StatisticsQuality != JoinStatisticsPartial {
		t.Fatalf("maximum-bucket-only distribution should be classified partial: %+v", hash)
	}
	got := ChooseJoinStrategy(hash, 10000, 100, 1<<20, 0)
	if !got.UsedConservativeCost || got.ComparisonHashCost <= got.NestedLoopCost ||
		got.Strategy != JoinStrategyNestedLoop {
		t.Fatalf("strategy did not account for conservative skew risk: %+v", got)
	}
}


func TestEstimateJoinCostFromOperatorStatsPreservesObservedZeroDistribution(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 100, ProbeRows: 10,
		JoinHashDistinctKeysObserved: true,
		JoinHashDuplicateRowsObserved: true,
		JoinMaxHashBucketRowsObserved: true,
	}
	got := EstimateJoinCostFromOperatorStats(stats)
	if got.StatisticsQuality != JoinStatisticsComplete {
		t.Fatalf("completed empty hash distribution lost its observation flags: %+v", got)
	}
	if got.UsedHeuristicCardinality || got.AverageBucket != 0 || got.CandidateCost != 0 {
		t.Fatalf("measured zero hashable rows should not invent hash buckets: %+v", got)
	}
	if !got.HasObservedBuildDistribution {
		t.Fatalf("completed distribution not marked observed: %+v", got)
	}
}

func TestMergeTableOperatorStatsPreservesObservedZeroDistribution(t *testing.T) {
	merged := mergeTableOperatorStats(TableOperatorStats{}, TableOperatorStats{
		JoinHashDistinctKeysObserved: true,
		JoinHashDuplicateRowsObserved: true,
		JoinMaxHashBucketRowsObserved: true,
	})
	if !merged.JoinHashDistinctKeysObserved || !merged.JoinHashDuplicateRowsObserved || !merged.JoinMaxHashBucketRowsObserved {
		t.Fatalf("merge lost zero-valued observation flags: %+v", merged)
	}
}


func TestClassifyJoinStatisticsFreshness(t *testing.T) {
	tests := []struct {
		name string
		stats, current uint64
		hasStats, hasCurrent, conflict bool
		want JoinStatisticsFreshness
	}{
		{"unknown", 0, 0, false, false, false, JoinStatisticsFreshnessUnknown},
		{"current", 7, 7, true, true, false, JoinStatisticsFreshnessCurrent},
		{"stale", 6, 7, true, true, false, JoinStatisticsFreshnessStale},
		{"conflict", 7, 7, true, true, true, JoinStatisticsFreshnessConflict},
		{"missing current generation", 7, 0, true, false, false, JoinStatisticsFreshnessUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := classifyJoinStatisticsFreshness(test.stats, test.current, test.hasStats, test.hasCurrent, test.conflict)
			if got != test.want { t.Fatalf("freshness=%s, want %s", got, test.want) }
		})
	}
}

func TestEstimateJoinCostDiscardsStaleDistribution(t *testing.T) {
	got := EstimateJoinCost(JoinCostInput{
		BuildRows: 10000, ProbeRows: 100,
		DistinctKeys: 100, DuplicateRows: 9900, MaxBucketRows: 9000,
		DistinctKeysObserved: true, DuplicateRowsObserved: true, MaxBucketRowsObserved: true,
		StatisticsDataVersion: 4, CurrentDataVersion: 5,
		HasStatisticsDataVersion: true, HasCurrentDataVersion: true,
	})
	if got.StatisticsFreshness != JoinStatisticsFreshnessStale {
		t.Fatalf("freshness=%s, want stale", got.StatisticsFreshness)
	}
	if got.StatisticsQuality != JoinStatisticsHeuristic || !got.UsedHeuristicCardinality {
		t.Fatalf("stale distribution still trusted: %+v", got)
	}
	if got.Skewed || got.SkewRatio != 0 || got.HasObservedBuildDistribution {
		t.Fatalf("stale hot-bucket data leaked into estimate: %+v", got)
	}
}

func TestEstimateJoinCostFromOperatorStatsDoesNotInferFallbackFromStaleStats(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 10000, ProbeRows: 100,
		JoinHashDistinctKeys: 100, JoinHashDuplicateRows: 9900,
		JoinHashDistinctKeysObserved: true, JoinHashDuplicateRowsObserved: true,
		JoinMaxHashBucketRows: 9000, JoinMaxHashBucketRowsObserved: true,
		JoinStatisticsDataVersion: 4, JoinStatisticsVersionObserved: true,
		JoinCurrentDataVersion: 5, JoinCurrentDataVersionObserved: true,
	}
	got := EstimateJoinCostFromOperatorStats(stats)
	if got.StatisticsFreshness != JoinStatisticsFreshnessStale || got.StatisticsQuality != JoinStatisticsHeuristic {
		t.Fatalf("stale distribution was not downgraded: %+v", got)
	}
	if got.FallbackCost != 0 || got.Skewed || got.HasObservedBuildDistribution {
		t.Fatalf("stale counters leaked into fallback/skew cost: %+v", got)
	}
}

func TestMergeTableOperatorStatsMarksVersionConflict(t *testing.T) {
	merged := mergeTableOperatorStats(
		TableOperatorStats{JoinStatisticsDataVersion: 10, JoinStatisticsVersionObserved: true},
		TableOperatorStats{JoinStatisticsDataVersion: 11, JoinStatisticsVersionObserved: true},
	)
	if !merged.JoinStatisticsVersionConflict {
		t.Fatalf("different data generations were silently merged: %+v", merged)
	}
	cost := EstimateJoinCostFromOperatorStats(merged)
	if cost.StatisticsFreshness != JoinStatisticsFreshnessConflict || cost.StatisticsQuality != JoinStatisticsHeuristic {
		t.Fatalf("conflicting generation metadata was trusted: %+v", cost)
	}
}
