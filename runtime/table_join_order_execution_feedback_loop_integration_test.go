package runtime

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

// executeJoinPlanAndReport exercises the same builder-backed execution and
// strict report path used by consumers of runtime Join statistics.
func executeJoinPlanAndReport(
	t *testing.T,
	tables []*Table,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	plan JoinOrderPlan,
) JoinExecutionReport {
	t.Helper()
	pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, plan)
	if err != nil {
		t.Fatalf("build optimizer pipeline: %v", err)
	}
	iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(plan)
	if err != nil {
		t.Fatalf("start instrumented Join execution: %v", err)
	}
	rows := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			_ = iterator.Close()
			t.Fatalf("consume instrumented Join execution: %v", nextErr)
		}
		if !ok {
			break
		}
		rows++
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("close instrumented Join execution: %v", err)
	}
	if rows != 3 {
		t.Fatalf("execution returned %d rows, want 3", rows)
	}
	snapshot := stats.Snapshot()
	report, err := AnalyzeJoinExecutionReportForBuiltPlan(plan, pipeline.Plan(), snapshot)
	if err != nil {
		t.Fatalf("analyze strict builder-backed execution report: %v", err)
	}
	return report
}

// TestJoinExecutionFeedbackReentersAdaptiveOptimizer verifies the complete
// feedback loop: optimizer -> real lazy pipeline -> exact per-stage runtime
// observations -> independent execution calibration -> stage feedback ->
// freshness/accuracy-gated next optimization.
func TestJoinExecutionFeedbackReentersAdaptiveOptimizer(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, relationCount := range []int{3, 4, 5} {
		t.Run(fmt.Sprintf("relations_%d", relationCount), func(t *testing.T) {
			tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(relationCount)
			if err != nil {
				t.Fatal(err)
			}
			initialPlan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("initial optimization: %v", err)
			}

			samples := make([]JoinExecutionFeedback, 0, 3)
			var expectedPlanID string
			for sampleIndex := 0; sampleIndex < 3; sampleIndex++ {
				report := executeJoinPlanAndReport(t, tables, relations, predicates, initialPlan)
				if sampleIndex == 0 {
					expectedPlanID = report.PlanID
				} else if report.PlanID != expectedPlanID {
					t.Fatalf("execution %d plan ID = %q, want stable %q", sampleIndex, report.PlanID, expectedPlanID)
				}
				compact, convertErr := JoinExecutionFeedbackFromReport(report)
				if convertErr != nil {
					t.Fatalf("convert execution report %d: %v", sampleIndex, convertErr)
				}
				timestamped, timestampErr := NewJoinExecutionFeedbackForExecutionAt(
					compact.PlanID,
					compact.ExecutionID,
					now.Add(time.Duration(sampleIndex)*time.Minute),
					compact.ActualRowsAfterStep,
				)
				if timestampErr != nil {
					t.Fatalf("timestamp execution feedback %d: %v", sampleIndex, timestampErr)
				}
				samples = append(samples, timestamped)
			}

			calibration, err := CalibrateJoinExecutionFeedback(samples)
			if err != nil {
				t.Fatalf("calibrate independent executions: %v", err)
			}
			if calibration.SampleCount != 3 || calibration.TimestampedSampleCount != 3 {
				t.Fatalf("calibration provenance = %+v, want three timestamped executions", calibration)
			}
			stageFeedback, assessment, err := JoinOrderStageFeedbackFromCalibration(
				expectedPlanID,
				relations,
				predicates,
				initialPlan,
				calibration,
				JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 0},
				JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 3},
			)
			if err != nil {
				t.Fatalf("project calibration onto optimizer stages: %v", err)
			}
			if !assessment.Accepted || len(stageFeedback) != relationCount-1 {
				t.Fatalf("calibration was not accepted for all stages: assessment=%+v feedback=%+v", assessment, stageFeedback)
			}
			for stage, item := range stageFeedback {
				if item.SampleCount != 3 || item.WeightPercent != 80 ||
					!item.ObservedAt.Equal(calibration.OldestObservedAt) {
					t.Fatalf("stage %d lost calibration provenance: %+v", stage, item)
				}
			}

			accuracyByStage := make(map[string]JoinOrderStageAccuracy, len(stageFeedback))
			for stage, item := range stageFeedback {
				accuracyByStage[item.StageFingerprint] = JoinOrderStageAccuracy{
					SampleCount: assessment.SampleCount,
					MeanAbsoluteErrorPercent: assessment.MedianRelativeErrorPercent[stage],
				}
			}
			freshness := JoinOrderStageFeedbackPolicy{Now: now.Add(4 * time.Minute), MaxAge: time.Hour}
			diagnostics, diagnosticSummary, err := DiagnoseJoinOrderStageFeedbackForPlan(
				relations, predicates, initialPlan, stageFeedback, freshness,
			)
			if err != nil {
				t.Fatalf("diagnose feedback application: %v", err)
			}
			if diagnosticSummary.Decayed != relationCount-1 || diagnosticSummary.Unmatched != 0 {
				t.Fatalf("feedback diagnostics = %+v; items=%+v", diagnosticSummary, diagnostics)
			}

			nextPlan, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
				relations,
				predicates,
				stageFeedback,
				accuracyByStage,
				freshness,
				JoinOrderAdaptiveFeedbackPolicy{
					MinAccuracySamples: 3,
					MaxMeanAbsoluteErrorPercent: 100,
					MaxEstimatedWorkRegressionPercent: 10000,
				},
			)
			if err != nil {
				t.Fatalf("adaptive re-optimization: %v", err)
			}
			if !nextPlan.FeedbackApplied {
				t.Fatal("next optimizer pass did not disclose consumption of execution feedback")
			}
			if len(nextPlan.CardinalityEvidenceAfterStep) != relationCount-1 {
				t.Fatalf("next plan evidence stages = %d, want %d", len(nextPlan.CardinalityEvidenceAfterStep), relationCount-1)
			}
			if len(nextPlan.FeedbackAppliedAfterStep) != relationCount-1 {
				t.Fatalf("next plan feedback stages = %d, want %d", len(nextPlan.FeedbackAppliedAfterStep), relationCount-1)
			}
			for stage := range nextPlan.CardinalityEvidenceAfterStep {
				// A compound transition keeps its compound evidence class even
				// when feedback adjusted the estimate, so both classes prove
				// consumption here.
				evidence := nextPlan.CardinalityEvidenceAfterStep[stage]
				adjusted := evidence == JoinCardinalityEvidenceFeedbackAdjusted ||
					evidence == JoinCardinalityEvidenceCompoundFeedbackAdjusted
				if adjusted != nextPlan.FeedbackAppliedAfterStep[stage] {
					t.Fatalf("next plan stage %d evidence = %q disagrees with feedback consumption %v",
						stage, evidence, nextPlan.FeedbackAppliedAfterStep[stage])
				}
				// The accuracy gate must explain every stage that did not
				// consume feedback: this workload estimates late stages below
				// the measured row count, so their historical error is high
				// enough to fail the configured threshold.
				if !nextPlan.FeedbackAppliedAfterStep[stage] &&
					assessment.MedianRelativeErrorPercent[stage] < 100 {
					t.Fatalf("next plan stage %d skipped accurate feedback: error=%d%%",
						stage, assessment.MedianRelativeErrorPercent[stage])
				}
			}
			if !nextPlan.FeedbackAppliedAfterStep[0] {
				t.Fatal("next plan did not consume the accurate first stage feedback")
			}

			// Reapplying the same immutable evidence to the same statistics
			// generation must converge to the same plan. This catches accidental
			// feedback compounding across optimizer invocations.
			for round := 1; round <= 5; round++ {
				repeatedPlan, repeatErr := OptimizeInnerJoinOrderWithAdaptiveFeedback(
					relations,
					predicates,
					stageFeedback,
					accuracyByStage,
					freshness,
					JoinOrderAdaptiveFeedbackPolicy{
						MinAccuracySamples: 3,
						MaxMeanAbsoluteErrorPercent: 100,
						MaxEstimatedWorkRegressionPercent: 10000,
					},
				)
				if repeatErr != nil {
					t.Fatalf("adaptive optimization round %d: %v", round, repeatErr)
				}
				if !reflect.DeepEqual(repeatedPlan, nextPlan) {
					t.Fatalf("adaptive plan drifted on repeated round %d: first=%+v repeated=%+v", round, nextPlan, repeatedPlan)
				}
			}
		})
	}
}
