package runtime

import "testing"

func TestJoinOrderAccuracyTrackerReportsErrorDistribution(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	plan.EstimatedRowsAfterStep = []uint64{100, 100}
	tracker, err := NewJoinOrderAccuracyTracker(8)
	if err != nil {
		t.Fatal(err)
	}
	actuals := [][]uint64{
		{100, 100},
		{100, 100},
		{100, 100},
		{1000, 100},
	}
	for i, actual := range actuals {
		feedback, err := NewJoinExecutionFeedbackForExecution(planID, string(rune('a'+i)), actual)
		if err != nil {
			t.Fatal(err)
		}
		if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	fingerprint, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:2])
	if err != nil {
		t.Fatal(err)
	}
	got := tracker.Snapshot()[fingerprint]
	if got.SampleCount != 4 || got.MeanAbsoluteErrorPercent != 23 {
		t.Fatalf("unexpected sample count/mean: %+v", got)
	}
	if got.P50AbsoluteErrorPercent != 0 || got.P95AbsoluteErrorPercent != 90 || got.MaxAbsoluteErrorPercent != 90 {
		t.Fatalf("unexpected error distribution: %+v", got)
	}
}

func TestJoinAccuracyPercentileUsesNearestRank(t *testing.T) {
	tests := []struct {
		values []uint64
		p      int
		want   uint64
	}{
		{[]uint64{1, 2, 3, 4}, 50, 2},
		{[]uint64{1, 2, 3, 4}, 95, 4},
		{[]uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 50, 5},
		{[]uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 95, 10},
	}
	for _, test := range tests {
		if got := joinOrderAccuracyPercentile(test.values, test.p); got != test.want {
			t.Errorf("percentile(%v, %d)=%d, want %d", test.values, test.p, got, test.want)
		}
	}
}
