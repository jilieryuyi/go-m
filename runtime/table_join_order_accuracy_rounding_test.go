package runtime

import "testing"

func TestJoinOrderAccuracyTrackerRoundsErrorsUpConservatively(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	plan.EstimatedRowsAfterStep = []uint64{1, 1}

	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}

	first, _ := NewJoinExecutionFeedbackForExecution(planID, "round-up-1", []uint64{3, 2})
	if err := tracker.Observe(planID, relations, predicates, plan, first); err != nil {
		t.Fatal(err)
	}
	second, _ := NewJoinExecutionFeedbackForExecution(planID, "round-up-2", []uint64{2, 2})
	if err := tracker.Observe(planID, relations, predicates, plan, second); err != nil {
		t.Fatal(err)
	}

	fingerprints := make([]string, len(plan.EstimatedRowsAfterStep))
	for i := range fingerprints {
		fingerprints[i], err = joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:i+2])
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := tracker.Snapshot()
	// Stage 1 errors are ceil(2/3*100)=67 and ceil(1/2*100)=50.
	// Their mean is 58.5, which must be rounded up to 59.
	if got := snapshot[fingerprints[0]].MeanAbsoluteErrorPercent; got != 59 {
		t.Fatalf("stage 1 mean error=%d, want conservative 59%%", got)
	}
	// Stage 2 is exactly 50% on both observations and must remain unchanged.
	if got := snapshot[fingerprints[1]].MeanAbsoluteErrorPercent; got != 50 {
		t.Fatalf("stage 2 mean error=%d, want 50%%", got)
	}
	if got := snapshot[fingerprints[0]].SampleCount; got != 2 {
		t.Fatalf("stage 1 sample count=%d, want 2", got)
	}
}
