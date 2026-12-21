package runtime

import (
	"testing"
	"time"
)

func TestJoinExecutionFeedbackRepositoryRecordsAndCalibratesReports(t *testing.T) {
	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(4)
	if err != nil { t.Fatal(err) }
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	report := executeJoinPlanAndReport(t, tables, relations, predicates, plan)

	var repository JoinExecutionFeedbackRepository = &JoinExecutionFeedbackStore{}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	inserted, err := RecordJoinExecutionReport(repository, report, now)
	if err != nil || !inserted {
		t.Fatalf("record report = (%v, %v), want (true, nil)", inserted, err)
	}
	inserted, err = RecordJoinExecutionReport(repository, report, now)
	if err != nil || inserted {
		t.Fatalf("record duplicate report = (%v, %v), want (false, nil)", inserted, err)
	}

	// Independent execution identities contribute independent calibration samples.
	for i := 1; i < 3; i++ {
		nextReport := executeJoinPlanAndReport(t, tables, relations, predicates, plan)
		// A fresh report naturally has a distinct execution ID.
		if nextReport.ExecutionID == report.ExecutionID {
			t.Fatal("execution report reused an execution identity")
		}
		if _, err := RecordJoinExecutionReport(repository, nextReport, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("record execution %d: %v", i, err)
		}
	}
	calibration, retained, err := CalibrateJoinExecutionFeedbackRepository(repository, report.PlanID,
		JoinExecutionFeedbackRetentionPolicy{Now: now.Add(5*time.Minute), MaxAge: time.Hour, MaxSamples: 3})
	if err != nil { t.Fatal(err) }
	if calibration.SampleCount != 3 || calibration.TimestampedSampleCount != 3 || len(retained.Retained) != 3 {
		t.Fatalf("repository calibration=%+v retained=%+v", calibration, retained)
	}
}

func TestJoinExecutionFeedbackRepositoryRejectsNilAndInvalidInputs(t *testing.T) {
	if _, err := RecordJoinExecutionReport(nil, JoinExecutionReport{}, time.Time{}); err == nil {
		t.Fatal("expected nil repository error")
	}
	if _, _, err := CalibrateJoinExecutionFeedbackRepository(nil, "p", JoinExecutionFeedbackRetentionPolicy{MaxSamples: 1}); err == nil {
		t.Fatal("expected nil repository calibration error")
	}
	var repository JoinExecutionFeedbackRepository = &JoinExecutionFeedbackStore{}
	if _, _, err := CalibrateJoinExecutionFeedbackRepository(repository, "missing", JoinExecutionFeedbackRetentionPolicy{
		Now: time.Now(), MaxAge: time.Hour, MaxSamples: 5,
	}); err == nil {
		t.Fatal("expected empty retained history error")
	}
}
