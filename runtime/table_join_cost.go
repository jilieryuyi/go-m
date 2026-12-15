package runtime

import (
	"fmt"
	"math"
)

// JoinCostInput describes the observable shape of a hash join. The values are
// deliberately independent of a particular table implementation so the
// estimator can also be used by explain tooling and future plan selection.
type JoinCostInput struct {
	BuildRows       uint64
	ProbeRows       uint64
	DistinctKeys    uint64
	DuplicateRows   uint64
	MaxBucketRows   uint64
	FallbackRows    uint64
	TracksBuildRows bool
	// CandidatePairs is populated only when HasObservedCandidates is true.
	CandidatePairs uint64
	HasObservedCandidates bool
	// HasObservedBuildDistribution indicates that some distribution counters
	// came from an actual build-side index traversal.
	HasObservedBuildDistribution bool
	DistinctKeysObserved bool
	DuplicateRowsObserved bool
	MaxBucketRowsObserved bool
	// StatisticsDataVersion identifies the table-data generation used to collect
	// the distribution counters. It is comparable only when both version flags are set.
	StatisticsDataVersion uint64
	CurrentDataVersion uint64
	HasStatisticsDataVersion bool
	HasCurrentDataVersion bool
	StatisticsVersionConflict bool
}

// JoinStatisticsQuality describes how much trust the cost model can place
// in the build-side distribution counters.
type JoinStatisticsQuality uint8

const (
	JoinStatisticsUnknown JoinStatisticsQuality = iota
	JoinStatisticsHeuristic
	JoinStatisticsPartial
	JoinStatisticsComplete
	JoinStatisticsInconsistent
)

func (quality JoinStatisticsQuality) String() string {
	switch quality {
	case JoinStatisticsUnknown:
		return "unknown"
	case JoinStatisticsHeuristic:
		return "heuristic"
	case JoinStatisticsPartial:
		return "partial"
	case JoinStatisticsComplete:
		return "complete"
	case JoinStatisticsInconsistent:
		return "inconsistent"
	default:
		return "invalid"
	}
}

// JoinStatisticsFreshness describes whether the counters refer to the current
// table-data generation. Unknown is deliberately not treated as current.
type JoinStatisticsFreshness uint8

const (
	JoinStatisticsFreshnessUnknown JoinStatisticsFreshness = iota
	JoinStatisticsFreshnessCurrent
	JoinStatisticsFreshnessStale
	JoinStatisticsFreshnessConflict
)

func (freshness JoinStatisticsFreshness) String() string {
	switch freshness {
	case JoinStatisticsFreshnessUnknown: return "unknown"
	case JoinStatisticsFreshnessCurrent: return "current"
	case JoinStatisticsFreshnessStale: return "stale"
	case JoinStatisticsFreshnessConflict: return "conflict"
	default: return "invalid"
	}
}

func classifyJoinStatisticsFreshness(statsVersion, currentVersion uint64, hasStatsVersion, hasCurrentVersion, conflict bool) JoinStatisticsFreshness {
	if conflict { return JoinStatisticsFreshnessConflict }
	if !hasStatsVersion || !hasCurrentVersion { return JoinStatisticsFreshnessUnknown }
	if statsVersion != currentVersion { return JoinStatisticsFreshnessStale }
	return JoinStatisticsFreshnessCurrent
}

// JoinCostEstimate is a deterministic, unit-less relative cost estimate.
// It is intended for comparing alternative physical plans, not predicting
// wall-clock duration.
type JoinCostEstimate struct {
	BuildCost       uint64
	ProbeCost       uint64
	CandidateCost   uint64
	TrackingCost    uint64
	FallbackCost    uint64
	TotalCost       uint64
	WorstCaseCandidateCost uint64
	ObservedCandidatePairs uint64
	ObservedCandidateCost uint64
	ShortCircuitProbeRows uint64
	HasObservedShortCircuit bool
	HasObservedCandidates bool
	HasObservedBuildDistribution bool
	StatisticsQuality JoinStatisticsQuality
	StatisticsFreshness JoinStatisticsFreshness
	UsedHeuristicCardinality bool
	EstimatedMemoryBytes uint64
	AverageBucket   float64
	SkewRatio       float64
	Skewed          bool
}


// classifyJoinStatistics distinguishes missing counters from partial observations
// and rejects mutually impossible distribution summaries before they affect cost.
func classifyJoinStatistics(rows, distinct, duplicates, maxBucket uint64, distinctObserved, duplicatesObserved, maxBucketObserved bool) JoinStatisticsQuality {
	observedCount := 0
	if distinctObserved { observedCount++ }
	if duplicatesObserved { observedCount++ }
	if maxBucketObserved { observedCount++ }
	if rows == 0 {
		if observedCount == 3 { return JoinStatisticsComplete }
		if observedCount > 0 { return JoinStatisticsPartial }
		return JoinStatisticsUnknown
	}
	if observedCount == 0 { return JoinStatisticsHeuristic }
	if (distinctObserved && distinct > rows) || (duplicatesObserved && duplicates > rows) || (maxBucketObserved && maxBucket > rows) {
		return JoinStatisticsInconsistent
	}
	if distinctObserved && duplicatesObserved && saturatingAdd(distinct, duplicates) != rows {
		return JoinStatisticsInconsistent
	}
	if distinctObserved && maxBucketObserved && distinct > 0 && maxBucket > rows-distinct+1 {
		return JoinStatisticsInconsistent
	}
	if observedCount == 3 { return JoinStatisticsComplete }
	return JoinStatisticsPartial
}

// EstimateJoinCost estimates a hash join using observed or estimated row
// counts. A unit of work represents one basic row/key operation. Candidate
// comparisons receive a higher weight because they dominate under skew.
func EstimateJoinCost(in JoinCostInput) JoinCostEstimate {
	freshness := classifyJoinStatisticsFreshness(in.StatisticsDataVersion, in.CurrentDataVersion,
		in.HasStatisticsDataVersion, in.HasCurrentDataVersion, in.StatisticsVersionConflict)
	if freshness == JoinStatisticsFreshnessStale || freshness == JoinStatisticsFreshnessConflict {
		// Stale or conflicting generations are not evidence about the current
		// build distribution. Preserve row/candidate counters, but discard NDV
		// and bucket telemetry before estimating hash work.
		in.DistinctKeys, in.DuplicateRows, in.MaxBucketRows = 0, 0, 0
		in.DistinctKeysObserved, in.DuplicateRowsObserved, in.MaxBucketRowsObserved = false, false, false
		in.HasObservedBuildDistribution = false
	}
	const candidateWeight uint64 = 4
	out := JoinCostEstimate{
		BuildCost:     in.BuildRows,
		ProbeCost:     in.ProbeRows,
		StatisticsFreshness: freshness,
		FallbackCost: saturatingMul(saturatingMul(in.FallbackRows, in.ProbeRows), 4),
	}
	if in.TracksBuildRows {
		out.TrackingCost = in.BuildRows
	}
	hashableRows := in.BuildRows
	if in.FallbackRows >= hashableRows {
		hashableRows = 0
	} else {
		hashableRows -= in.FallbackRows
	}
	distinctKeys := in.DistinctKeys
	// Infer cardinality from hashable rows only; non-hashable composite keys
	// live in a separate fallback index and must not inflate hash buckets.
	// A missing distribution is not evidence of zero duplicates. Assuming
	// every row has a unique key systematically understates work, so use a
	// deterministic square-root cardinality prior until measurements arrive.
	distinctObserved := in.DistinctKeysObserved || in.DistinctKeys > 0
	duplicatesObserved := in.DuplicateRowsObserved || in.DuplicateRows > 0
	maxBucketObserved := in.MaxBucketRowsObserved || in.MaxBucketRows > 0
	distributionObserved := in.HasObservedBuildDistribution || distinctObserved || duplicatesObserved || maxBucketObserved
	out.HasObservedBuildDistribution = distributionObserved
	out.StatisticsQuality = classifyJoinStatistics(hashableRows, in.DistinctKeys, in.DuplicateRows, in.MaxBucketRows, distinctObserved, duplicatesObserved, maxBucketObserved)
	if out.StatisticsQuality == JoinStatisticsInconsistent {
		// Conflicting counters are not a safe cardinality basis. Fall back to
		// the deterministic prior while retaining the clamped hot-bucket risk.
		distinctKeys = integerSqrtCeil(hashableRows)
		out.UsedHeuristicCardinality = hashableRows > 0
	}
	if distinctKeys == 0 && hashableRows > 0 && out.StatisticsQuality != JoinStatisticsInconsistent {
		// A maximum-bucket observation proves that at least one bucket was
		// measured, but it does not reveal how many distinct keys exist.
		// Infer NDV from duplicate rows only when that counter is available;
		// otherwise retain the conservative prior instead of assuming all
		// remaining rows are unique.
		if in.DuplicateRows > 0 {
			duplicates := minUint64(in.DuplicateRows, hashableRows)
			distinctKeys = hashableRows - duplicates
			if distinctKeys == 0 {
				distinctKeys = 1
			}
		} else {
			distinctKeys = integerSqrtCeil(hashableRows)
			out.UsedHeuristicCardinality = true
		}
	}
	if distinctKeys > hashableRows {
		distinctKeys = hashableRows
	}
	if distinctKeys > 0 {
		out.AverageBucket = float64(hashableRows) / float64(distinctKeys)
	}
	// MaxBucketRows describes the hashable build index, not fallback rows.
	// Clamp inconsistent or stale counters to the population they can index.
	maxBucketRows := minUint64(in.MaxBucketRows, hashableRows)
	if out.AverageBucket > 0 {
		out.SkewRatio = float64(maxBucketRows) / out.AverageBucket
	}
	out.Skewed = maxBucketRows > 0 && (out.SkewRatio >= 4 || maxBucketRows >= 1024)

	// Expected work uses the average bucket size. The largest bucket is
	// reported separately as a skew-risk bound; applying it to every probe
	// would systematically overestimate joins with one isolated hot key.
	averageBucket := uint64(0)
	if distinctKeys > 0 && hashableRows > 0 {
		averageBucket = ceilDiv(hashableRows, distinctKeys)
	}
	out.CandidateCost = saturatingMul(saturatingMul(in.ProbeRows, averageBucket), candidateWeight)
	if in.HasObservedCandidates {
		out.HasObservedCandidates = true
		out.ObservedCandidatePairs = in.CandidatePairs
		out.ObservedCandidateCost = saturatingMul(in.CandidatePairs, candidateWeight)
		out.CandidateCost = out.ObservedCandidateCost
		// CandidatePairs is incremented for every candidate actually compared,
		// including semantic composite-fallback candidates. Once this counter
		// is available, adding the synthetic fallbackRows*ProbeRows term would
		// count those comparisons a second time.
		out.FallbackCost = 0
	}
	out.WorstCaseCandidateCost = saturatingMul(saturatingMul(in.ProbeRows, maxUint64(averageBucket, maxBucketRows)), candidateWeight)
	out.TotalCost = saturatingAdd(out.BuildCost, out.ProbeCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.CandidateCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.TrackingCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.FallbackCost)
	return out
}

// EstimateJoinCostFromOperatorStats converts counters emitted by the
// streaming Join iterator into a reusable cost estimate. Fallback row count
// is derived from BuildRows minus hashable rows (distinct plus duplicates),
// avoiding capacity-slack distortion in JoinFallbackIndexBytes.
func EstimateJoinCostFromOperatorStats(stats TableOperatorStats) JoinCostEstimate {
	freshness := classifyJoinStatisticsFreshness(
		stats.JoinStatisticsDataVersion, stats.JoinCurrentDataVersion,
		stats.JoinStatisticsVersionObserved, stats.JoinCurrentDataVersionObserved,
		stats.JoinStatisticsVersionConflict,
	)
	staleDistribution := freshness == JoinStatisticsFreshnessStale || freshness == JoinStatisticsFreshnessConflict
	hashableRows := saturatingAdd(stats.JoinHashDistinctKeys, stats.JoinHashDuplicateRows)
	fallbackRows := uint64(0)
	// A zeroed distribution is ambiguous: it can mean an all-fallback build,
	// or simply that the caller supplied row estimates without executing the
	// hash-index build. Infer fallback rows only when index telemetry proves
	// that the build distribution was actually observed and belongs to the
	// current data generation.
	distributionObserved := !staleDistribution && (stats.BuildRows == 0 ||
		stats.JoinHashDistinctKeysObserved || stats.JoinHashDuplicateRowsObserved || stats.JoinMaxHashBucketRowsObserved ||
		stats.JoinHashDistinctKeys > 0 ||
		stats.JoinHashDuplicateRows > 0 ||
		stats.JoinHashIndexBytes > 0 ||
		stats.JoinFallbackIndexBytes > 0)
	if distributionObserved && stats.BuildRows > hashableRows {
		fallbackRows = stats.BuildRows - hashableRows
	}
	cost := EstimateJoinCost(JoinCostInput{
		BuildRows: stats.BuildRows,
		ProbeRows: stats.ProbeRows,
		DistinctKeys: stats.JoinHashDistinctKeys,
		DistinctKeysObserved: stats.JoinHashDistinctKeysObserved,
		DuplicateRows: stats.JoinHashDuplicateRows,
		DuplicateRowsObserved: stats.JoinHashDuplicateRowsObserved,
		MaxBucketRows: stats.JoinMaxHashBucketRows,
		MaxBucketRowsObserved: stats.JoinMaxHashBucketRowsObserved,
		StatisticsDataVersion: stats.JoinStatisticsDataVersion,
		CurrentDataVersion: stats.JoinCurrentDataVersion,
		HasStatisticsDataVersion: stats.JoinStatisticsVersionObserved,
		HasCurrentDataVersion: stats.JoinCurrentDataVersionObserved,
		StatisticsVersionConflict: stats.JoinStatisticsVersionConflict,
		FallbackRows: fallbackRows,
		TracksBuildRows: stats.JoinMatchTrackingBytes > 0,
		CandidatePairs: stats.CandidatePairs,
		HasObservedCandidates: stats.CandidatePairsObserved,
		HasObservedBuildDistribution: distributionObserved,
	})
	cost.ShortCircuitProbeRows = stats.ShortCircuitProbeRows
	cost.HasObservedShortCircuit = stats.ShortCircuitProbeRowsObserved
	cost.EstimatedMemoryBytes = saturatingAdd(stats.JoinHashIndexBytes, stats.JoinMatchTrackingBytes)
	cost.EstimatedMemoryBytes = saturatingAdd(cost.EstimatedMemoryBytes, stats.JoinFallbackIndexBytes)
	return cost
}

// ChooseJoinStrategyFromOperatorStats applies the same physical-plan
// comparison to a completed or partial instrumented Join traversal.
func ChooseJoinStrategyFromOperatorStats(stats TableOperatorStats, memoryBudgetBytes uint64) JoinStrategyDecision {
	cost := EstimateJoinCostFromOperatorStats(stats)
	return ChooseJoinStrategy(cost, stats.BuildRows, stats.ProbeRows, cost.EstimatedMemoryBytes, memoryBudgetBytes)
}

// EstimateJoinCostFromBuildMemory reuses the exact build-side distribution
// observed by EstimateJoinBuildMemory instead of reconstructing key statistics.
func EstimateJoinCostFromBuildMemory(estimate JoinBuildMemoryEstimate, probeRows uint64) JoinCostEstimate {
	fallbackRows := uint64(0)
	if estimate.CompositeFallbackRows > 0 {
		fallbackRows = uint64(estimate.CompositeFallbackRows / tableHashIndexRowSlotBytes)
	}
	cost := EstimateJoinCost(JoinCostInput{
		BuildRows: uint64(maxInt(estimate.BuildRows, 0)),
		ProbeRows: probeRows,
		DistinctKeys: uint64(maxInt(estimate.HashDistinctKeys, 0)),
		DistinctKeysObserved: true,
		DuplicateRows: uint64(maxInt(estimate.HashDuplicateRows, 0)),
		DuplicateRowsObserved: true,
		MaxBucketRows: uint64(maxInt(estimate.MaxHashBucketRows, 0)),
		MaxBucketRowsObserved: true,
		FallbackRows: fallbackRows,
		TracksBuildRows: estimate.RightMatchTracking > 0,
		HasObservedBuildDistribution: true,
	})
	if bytes := estimate.BudgetBytes(); bytes > 0 {
		cost.EstimatedMemoryBytes = uint64(bytes)
	}
	return cost
}

// JoinCardinalityInput describes row and distinct-key estimates for an equi-join.
// Distinct-key counts should describe the join keys on their respective inputs.
// The estimator assumes approximately uniform key frequencies and independent
// key distributions; it is a planning prior, not an execution guarantee.
type JoinCardinalityInput struct {
	Kind JoinKind
	LeftRows uint64
	RightRows uint64
	LeftDistinctKeys uint64
	RightDistinctKeys uint64
}

// JoinCardinalityEstimate reports estimated output rows and the inner-match
// component used to derive outer, semi, and anti join cardinalities.
type JoinCardinalityEstimate struct {
	Rows uint64
	InnerMatches uint64
	UsedHeuristic bool
}

// EstimateJoinCardinality estimates equi-join output cardinality without
// floating-point arithmetic. The larger distinct-key count is used as the
// denominator, a conservative uniform-distribution approximation. Saturating
// multiplication keeps estimates defined for very large logical inputs.
func EstimateJoinCardinality(in JoinCardinalityInput) (JoinCardinalityEstimate, error) {
	if in.Kind < JoinKindInner || in.Kind > JoinKindRightSemi {
		return JoinCardinalityEstimate{}, fmt.Errorf("unsupported join kind %d", in.Kind)
	}
	if in.LeftRows == 0 || in.RightRows == 0 {
		// An empty input makes the cardinality exact regardless of key distribution.
		out := JoinCardinalityEstimate{UsedHeuristic: false}
		switch in.Kind {
		case JoinKindLeftOuter, JoinKindLeftAnti:
			out.Rows = in.LeftRows
		case JoinKindRightOuter, JoinKindRightAnti:
			out.Rows = in.RightRows
		case JoinKindFullOuter:
			// A full outer join preserves unmatched rows from both sides; with
			// at least one empty input this is the sum of both row counts.
			out.Rows = in.LeftRows + in.RightRows
		}
		return out, nil
	}
	leftDistinct := minUint64(in.LeftDistinctKeys, in.LeftRows)
	rightDistinct := minUint64(in.RightDistinctKeys, in.RightRows)
	distinct := maxUint64(leftDistinct, rightDistinct)
	if distinct == 0 {
		distinct = maxUint64(integerSqrtCeil(in.LeftRows), integerSqrtCeil(in.RightRows))
	}
	if distinct == 0 {
		distinct = 1
	}
	matches := ceilDiv(saturatingMul(in.LeftRows, in.RightRows), distinct)
	out := JoinCardinalityEstimate{InnerMatches: matches, UsedHeuristic: true}
	leftMatched := minUint64(in.LeftRows, matches)
	rightMatched := minUint64(in.RightRows, matches)
	switch in.Kind {
	case JoinKindInner:
		out.Rows = matches
	case JoinKindLeftOuter:
		out.Rows = saturatingAdd(matches, in.LeftRows-leftMatched)
	case JoinKindRightOuter:
		out.Rows = saturatingAdd(matches, in.RightRows-rightMatched)
	case JoinKindFullOuter:
		out.Rows = saturatingAdd(matches, in.LeftRows-leftMatched)
		out.Rows = saturatingAdd(out.Rows, in.RightRows-rightMatched)
	case JoinKindLeftAnti:
		out.Rows = in.LeftRows-leftMatched
	case JoinKindRightAnti:
		out.Rows = in.RightRows-rightMatched
	case JoinKindLeftSemi:
		out.Rows = leftMatched
	case JoinKindRightSemi:
		out.Rows = rightMatched
	}
	return out, nil
}

func minUint64(a, b uint64) uint64 {
	if a < b { return a }
	return b
}

// JoinStrategy identifies a physical join algorithm candidate.
type JoinStrategy uint8

const (
	JoinStrategyHash JoinStrategy = iota
	JoinStrategyNestedLoop
)

func (strategy JoinStrategy) String() string {
	switch strategy {
	case JoinStrategyHash:
		return "hash"
	case JoinStrategyNestedLoop:
		return "nested-loop"
	default:
		return "unknown"
	}
}

// JoinStrategyDecision compares the hash and nested-loop implementations
// using the same relative work units.
type JoinStrategyDecision struct {
	Strategy JoinStrategy
	Hash JoinCostEstimate
	NestedLoopCost uint64
	// ComparisonHashCost includes a conservative hot-bucket bound when
	// distribution evidence is incomplete or inconsistent.
	ComparisonHashCost uint64
	UsedConservativeCost bool
	Reason string
}

// ChooseJoinStrategy selects the lower estimated-cost algorithm. A positive
// memory budget can rule out the hash plan when its retained build state does
// not fit; zero means that no memory limit was supplied.
func ChooseJoinStrategy(hash JoinCostEstimate, buildRows, probeRows, hashMemoryBytes, memoryBudgetBytes uint64) JoinStrategyDecision {
	nested := saturatingMul(buildRows, probeRows)
	comparisonHashCost := hash.TotalCost
	usedConservativeCost := false
	if (hash.StatisticsQuality == JoinStatisticsPartial || hash.StatisticsQuality == JoinStatisticsInconsistent) &&
		hash.WorstCaseCandidateCost > hash.CandidateCost {
		baseCost := hash.TotalCost - hash.CandidateCost
		comparisonHashCost = saturatingAdd(baseCost, hash.WorstCaseCandidateCost)
		usedConservativeCost = true
	}
	decision := JoinStrategyDecision{
		Strategy: JoinStrategyHash, Hash: hash, NestedLoopCost: nested,
		ComparisonHashCost: comparisonHashCost, UsedConservativeCost: usedConservativeCost,
		Reason: "hash join has lower estimated work",
	}
	if memoryBudgetBytes > 0 && hashMemoryBytes > memoryBudgetBytes {
		decision.Strategy = JoinStrategyNestedLoop
		decision.Reason = "hash build state exceeds the memory budget"
		return decision
	}
	if nested < comparisonHashCost {
		decision.Strategy = JoinStrategyNestedLoop
		decision.Reason = "nested loop has lower estimated work"
		if usedConservativeCost {
			decision.Reason = "incomplete join statistics; conservative skew bound favors nested loop"
		}
	}
	return decision
}

func maxUint64(a, b uint64) uint64 {
	if a > b { return a }
	return b
}

// ChooseJoinStrategyFromBuildMemory carries both measured key distribution and
// retained-state size into the physical strategy comparison.
func ChooseJoinStrategyFromBuildMemory(estimate JoinBuildMemoryEstimate, probeRows, memoryBudgetBytes uint64) JoinStrategyDecision {
	cost := EstimateJoinCostFromBuildMemory(estimate, probeRows)
	return ChooseJoinStrategy(cost, uint64(maxInt(estimate.BuildRows, 0)), probeRows, cost.EstimatedMemoryBytes, memoryBudgetBytes)
}

func maxInt(a, b int) int {
	if a > b { return a }
	return b
}

func ceilDiv(n, d uint64) uint64 {
	if d == 0 {
		return 0
	}
	q := n / d
	if n%d != 0 {
		q++
	}
	return q
}

func saturatingAdd(a, b uint64) uint64 {
	if ^uint64(0)-a < b {
		return ^uint64(0)
	}
	return a + b
}

func saturatingMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > ^uint64(0)/b {
		return ^uint64(0)
	}
	return a * b
}

// integerSqrtCeil returns ceil(sqrt(n)) without floating-point rounding or
// multiplication overflow. It is used only as a fallback cardinality prior.
func integerSqrtCeil(n uint64) uint64 {
	if n <= 1 { return n }
	// The binary search below performs ~32 divisions per call while the
	// cardinality prior is evaluated for every candidate transition. Use the
	// float square root as a starting bracket and verify with exact integer
	// arithmetic so the result is identical to ceil(sqrt(n)) for every uint64.
	floor := uint64(math.Sqrt(float64(n)))
	for floor > 0 && floor > n/floor {
		floor--
	}
	for floor < ^uint64(0) && (floor+1) <= n/(floor+1) {
		floor++
	}
	if floor == 0 { return 1 }
	if floor == n/floor && n%floor == 0 { return floor }
	return floor + 1
}
