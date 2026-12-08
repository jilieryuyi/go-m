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
	if got.CandidateCost != 20000000 {
		t.Fatalf("candidate cost = %d, want 20000000", got.CandidateCost)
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
