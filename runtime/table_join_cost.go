package runtime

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
	AverageBucket   float64
	SkewRatio       float64
	Skewed          bool
}

// EstimateJoinCost estimates a hash join using observed or estimated row
// counts. A unit of work represents one basic row/key operation. Candidate
// comparisons receive a higher weight because they dominate under skew.
func EstimateJoinCost(in JoinCostInput) JoinCostEstimate {
	const candidateWeight uint64 = 4
	out := JoinCostEstimate{
		BuildCost:     in.BuildRows,
		ProbeCost:     in.ProbeRows,
		FallbackCost: saturatingMul(in.FallbackRows, in.BuildRows),
	}
	if in.TracksBuildRows {
		out.TrackingCost = in.BuildRows
	}
	distinctKeys := in.DistinctKeys
	// Infer cardinality when only duplicate-row telemetry is available.
	if distinctKeys == 0 && in.BuildRows > 0 {
		if in.DuplicateRows < in.BuildRows { distinctKeys = in.BuildRows - in.DuplicateRows } else { distinctKeys = 1 }
	}
	if distinctKeys > in.BuildRows { distinctKeys = in.BuildRows }
	if distinctKeys > 0 {
		out.AverageBucket = float64(in.BuildRows) / float64(distinctKeys)
	}
	if out.AverageBucket > 0 {
		out.SkewRatio = float64(in.MaxBucketRows) / out.AverageBucket
	}
	out.Skewed = in.MaxBucketRows > 0 && (out.SkewRatio >= 4 || in.MaxBucketRows >= 1024)

	// For a uniform distribution, a probe is expected to inspect one bucket
	// with the average bucket cardinality. Under observed skew, use the larger
	// of that baseline and the maximum bucket to avoid understating hot keys.
	bucketWork := uint64(1)
	if distinctKeys > 0 && in.BuildRows > 0 {
		bucketWork = ceilDiv(in.BuildRows, distinctKeys)
	}
	if in.MaxBucketRows > bucketWork {
		bucketWork = in.MaxBucketRows
	}
	out.CandidateCost = saturatingMul(saturatingMul(in.ProbeRows, bucketWork), candidateWeight)
	out.TotalCost = saturatingAdd(out.BuildCost, out.ProbeCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.CandidateCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.TrackingCost)
	out.TotalCost = saturatingAdd(out.TotalCost, out.FallbackCost)
	return out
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
