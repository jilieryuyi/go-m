package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestCalibrateJoinExecutionFeedbackUsesPerStageMedian(t *testing.T) {
	samples := []JoinExecutionFeedback{
		{PlanID: "plan-a", ExecutionID: "exec-c", ActualRowsAfterStep: []uint64{100, 40}},
		{PlanID: "plan-a", ExecutionID: "exec-a", ActualRowsAfterStep: []uint64{10, 20}},
		{PlanID: "plan-a", ExecutionID: "exec-b", ActualRowsAfterStep: []uint64{30, 30}},
	}
	got, err := CalibrateJoinExecutionFeedback(samples)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanID != "plan-a" || got.SampleCount != 3 {
		t.Fatalf("calibration identity = %+v", got)
	}
	if !reflect.DeepEqual(got.MedianRowsAfterStep, []uint64{30, 30}) ||
		!reflect.DeepEqual(got.MinRowsAfterStep, []uint64{10, 20}) ||
		!reflect.DeepEqual(got.MaxRowsAfterStep, []uint64{100, 40}) {
		t.Fatalf("unexpected stage calibration: %+v", got)
	}
	if !reflect.DeepEqual(got.ExecutionIDs, []string{"exec-a", "exec-b", "exec-c"}) {
		t.Fatalf("execution IDs are not deterministic: %v", got.ExecutionIDs)
	}
}

func TestCalibrateJoinExecutionFeedbackEvenMedianAvoidsOverflow(t *testing.T) {
	got, err := CalibrateJoinExecutionFeedback([]JoinExecutionFeedback{
		{PlanID: "plan", ExecutionID: "a", ActualRowsAfterStep: []uint64{^uint64(0)}},
		{PlanID: "plan", ExecutionID: "b", ActualRowsAfterStep: []uint64{^uint64(0) - 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := ^uint64(0) - 1; got.MedianRowsAfterStep[0] != want {
		t.Fatalf("median = %d, want %d", got.MedianRowsAfterStep[0], want)
	}
}

func TestCalibrateJoinExecutionFeedbackRejectsMixedOrDuplicateSamples(t *testing.T) {
	tests := []struct {
		name string
		samples []JoinExecutionFeedback
	}{
		{name: "no samples", samples: nil},
		{name: "missing plan", samples: []JoinExecutionFeedback{{ExecutionID: "e", ActualRowsAfterStep: []uint64{1}}}},
		{name: "no stages", samples: []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "e"}}},
		{name: "missing execution", samples: []JoinExecutionFeedback{{PlanID: "p", ActualRowsAfterStep: []uint64{1}}}},
		{name: "duplicate execution", samples: []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "e", ActualRowsAfterStep: []uint64{1}}, {PlanID: "p", ExecutionID: "e", ActualRowsAfterStep: []uint64{2}}}},
		{name: "mixed plan", samples: []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "e1", ActualRowsAfterStep: []uint64{1}}, {PlanID: "q", ExecutionID: "e2", ActualRowsAfterStep: []uint64{2}}}},
		{name: "stage mismatch", samples: []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "e1", ActualRowsAfterStep: []uint64{1}}, {PlanID: "p", ExecutionID: "e2", ActualRowsAfterStep: []uint64{2, 3}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := CalibrateJoinExecutionFeedback(test.samples); err == nil {
				t.Fatal("expected invalid calibration samples to be rejected")
			}
		})
	}
}

func TestCalibrateJoinExecutionFeedbackDoesNotAliasInputs(t *testing.T) {
	rows := []uint64{8, 4}
	samples := []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "e", ActualRowsAfterStep: rows}}
	got, err := CalibrateJoinExecutionFeedback(samples)
	if err != nil {
		t.Fatal(err)
	}
	rows[0] = 999
	samples[0].ActualRowsAfterStep[1] = 777
	if !reflect.DeepEqual(got.MedianRowsAfterStep, []uint64{8, 4}) {
		t.Fatalf("calibration aliases input observations: %+v", got)
	}
}


func TestCalibrateJoinExecutionFeedbackReportsPartialTimestampCoverage(t *testing.T) {
	base := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	got, err := CalibrateJoinExecutionFeedback([]JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "e1", ActualRowsAfterStep: []uint64{10}, ObservedAt: base},
		{PlanID: "p", ExecutionID: "e2", ActualRowsAfterStep: []uint64{12}},
		{PlanID: "p", ExecutionID: "e3", ActualRowsAfterStep: []uint64{11}, ObservedAt: base.Add(time.Hour)},
	})
	if err != nil { t.Fatal(err) }
	if got.TimestampedSampleCount != 2 {
		t.Fatalf("timestamped sample count=%d, want 2", got.TimestampedSampleCount)
	}
	if !got.OldestObservedAt.IsZero() || !got.LatestObservedAt.IsZero() {
		t.Fatal("partial timestamp coverage must not publish a complete time window")
	}
}
