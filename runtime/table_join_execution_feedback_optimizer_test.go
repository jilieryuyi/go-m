package runtime

import (
	"testing"
	"time"
)

func TestOptimizeInnerJoinOrderWithRepositoryFeedbackEndToEnd(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(4)
	if err != nil { t.Fatal(err) }
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, baseline)
	if err != nil { t.Fatal(err) }
	tablePlan := pipeline.Plan()
	var repository JoinExecutionFeedbackRepository = &JoinExecutionFeedbackStore{}
	for i := 0; i < 3; i++ {
		report := executeJoinPlanAndReport(t, tables, relations, predicates, baseline)
		if _, err := RecordJoinExecutionReport(repository, report, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("record report %d: %v", i, err)
		}
	}
	result, err := OptimizeInnerJoinOrderWithRepositoryFeedback(
		repository, relations, predicates, tablePlan, baseline,
		JoinExecutionFeedbackRetentionPolicy{Now: now.Add(4*time.Minute), MaxAge: time.Hour, MaxSamples: 3},
		JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 0},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 3},
		JoinOrderStageFeedbackPolicy{Now: now.Add(4*time.Minute), MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{
			MinAccuracySamples: 3,
			MaxMeanAbsoluteErrorPercent: 10000,
			MaxP95AbsoluteErrorPercent: 10000,
			MaxMaximumAbsoluteErrorPercent: 10000,
			TargetAccuracySamples: 3,
			MaxEstimatedWorkRegressionPercent: 10000,
		},
	)
	if err != nil { t.Fatal(err) }
	if result.PlanID == "" || result.Calibration.SampleCount != 3 ||
		!result.Assessment.Accepted || len(result.FeedbackDiagnostics) != 3 {
		t.Fatalf("incomplete repository optimization result: %+v", result)
	}
	if result.AppliedStageFeedbackCount != 3 {
		t.Fatalf("applied stage feedback=%d, want 3; diagnostics=%+v", result.AppliedStageFeedbackCount, result.FeedbackDiagnostics)
	}
	for _, diagnostic := range result.FeedbackDiagnostics {
		if diagnostic.OptimizerWeightPercent == 0 || diagnostic.RejectedByAccuracy {
			t.Fatalf("diagnostic omitted accuracy-gated optimizer weight: %+v", diagnostic)
		}
	}
	if !result.Plan.FeedbackApplied {
		t.Fatalf("repository feedback did not reach adaptive optimizer: %+v", result.Plan)
	}
	if result.DiagnosticSummary.Matched != 3 || result.DiagnosticSummary.Unmatched != 0 {
		t.Fatalf("unexpected feedback diagnostic summary: %+v", result.DiagnosticSummary)
	}
	for fingerprint, accuracy := range result.AccuracyByStage {
		if fingerprint == "" || accuracy.SampleCount != 3 {
			t.Fatalf("invalid per-stage accuracy: %q %+v", fingerprint, accuracy)
		}
	}
}

func TestOptimizeInnerJoinOrderWithRepositoryFeedbackFailsClosedWithoutHistory(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(3)
	if err != nil { t.Fatal(err) }
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, baseline)
	if err != nil { t.Fatal(err) }
	var repository JoinExecutionFeedbackRepository = &JoinExecutionFeedbackStore{}
	result, err := OptimizeInnerJoinOrderWithRepositoryFeedback(
		repository, relations, predicates, pipeline.Plan(), baseline,
		JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 4},
		JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 4},
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples: 2, MaxMeanAbsoluteErrorPercent: 100},
	)
	if err != nil { t.Fatal(err) }
	if result.Plan.FeedbackApplied || result.Reason == "" || result.Retention.DroppedExpired != 0 {
		t.Fatalf("empty repository did not fail closed with diagnostics: %+v", result)
	}
	if len(result.Plan.RelationOrder) != len(baseline.RelationOrder) {
		t.Fatalf("fallback plan relation order lost: %+v", result.Plan)
	}
}

func TestOptimizeInnerJoinOrderWithRepositoryFeedbackRequiresSharedClock(t *testing.T) {
	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(3)
	if err != nil { t.Fatal(err) }
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, baseline)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	_, err = OptimizeInnerJoinOrderWithRepositoryFeedback(
		&JoinExecutionFeedbackStore{}, relations, predicates, pipeline.Plan(), baseline,
		JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 3},
		JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 3},
		JoinOrderStageFeedbackPolicy{Now: now.Add(time.Second), MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples: 2, MaxMeanAbsoluteErrorPercent: 100},
	)
	if err == nil {
		t.Fatal("expected mismatched reference time to be rejected")
	}
}


func TestOptimizeInnerJoinOrderWithRepositoryFeedbackReportsAccuracyRejection(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(3)
	if err != nil { t.Fatal(err) }
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, baseline)
	if err != nil { t.Fatal(err) }
	var repository JoinExecutionFeedbackRepository = &JoinExecutionFeedbackStore{}
	for i := 0; i < 3; i++ {
		report := executeJoinPlanAndReport(t, tables, relations, predicates, baseline)
		if _, err := RecordJoinExecutionReport(repository, report, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	result, err := OptimizeInnerJoinOrderWithRepositoryFeedback(
		repository, relations, predicates, pipeline.Plan(), baseline,
		JoinExecutionFeedbackRetentionPolicy{Now: now.Add(4*time.Minute), MaxAge: time.Hour, MaxSamples: 3},
		JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 0},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 3},
		JoinOrderStageFeedbackPolicy{Now: now.Add(4*time.Minute), MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{
			MinAccuracySamples: 99,
			MaxMeanAbsoluteErrorPercent: 10000,
			MaxEstimatedWorkRegressionPercent: 10000,
		},
	)
	if err != nil { t.Fatal(err) }
	if result.AppliedStageFeedbackCount != 0 || result.Plan.FeedbackApplied {
		t.Fatalf("inaccurate/insufficient evidence was not rejected: %+v", result)
	}
	for _, diagnostic := range result.FeedbackDiagnostics {
		if !diagnostic.RejectedByAccuracy || diagnostic.OptimizerWeightPercent != 0 {
			t.Fatalf("missing accuracy rejection diagnostics: %+v", diagnostic)
		}
	}
}
