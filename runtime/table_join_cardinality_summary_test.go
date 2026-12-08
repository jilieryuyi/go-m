package runtime

import (
	"math"
	"testing"
)

func TestSummarizeJoinCardinalityErrors(t *testing.T) {
	steps := []JoinCardinalityError{
		CompareJoinCardinality(100, 100),
		CompareJoinCardinality(50, 100),
		CompareJoinCardinality(400, 100),
		CompareJoinCardinality(0, 10),
	}
	got := SummarizeJoinCardinalityErrors(steps)
	if got.Steps != 4 || got.ExactSteps != 1 || got.UnderestimatedSteps != 2 || got.OverestimatedSteps != 1 {
		t.Fatalf("direction counts = %+v", got)
	}
	if got.WorstQErrorStep != 3 || !math.IsInf(got.WorstQError, 1) {
		t.Fatalf("worst error = step %d, q-error %v; want step 3 and +Inf", got.WorstQErrorStep, got.WorstQError)
	}
	if got.MaxAbsoluteError != 400 || got.MeanAbsoluteError != 140 {
		t.Fatalf("absolute error summary = %+v, want max 400 and mean 140", got)
	}
}

func TestSummarizeJoinCardinalityErrorsKeepsEarliestTie(t *testing.T) {
	steps := []JoinCardinalityError{
		CompareJoinCardinality(20, 10),
		CompareJoinCardinality(10, 20),
	}
	got := SummarizeJoinCardinalityErrors(steps)
	if got.WorstQErrorStep != 0 || got.WorstQError != 2 {
		t.Fatalf("tie handling = %+v, want earliest step 0", got)
	}
}

func TestSummarizeJoinCardinalityErrorsEmpty(t *testing.T) {
	got := SummarizeJoinCardinalityErrors(nil)
	if got.Steps != 0 || got.WorstQErrorStep != -1 || got.WorstQError != 0 {
		t.Fatalf("empty summary = %+v", got)
	}
}

func TestAnalyzeJoinOrderCardinality(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 25}}
	steps, summary, err := AnalyzeJoinOrderCardinality(plan, []uint64{100, 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || summary.UnderestimatedSteps != 1 || summary.ExactSteps != 1 || summary.WorstQErrorStep != 1 {
		t.Fatalf("analysis = steps %+v summary %+v", steps, summary)
	}
	if _, _, err := AnalyzeJoinOrderCardinality(plan, []uint64{100}); err == nil {
		t.Fatal("expected mismatched execution observations to fail")
	}
}
