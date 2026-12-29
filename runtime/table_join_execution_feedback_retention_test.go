package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestRetainJoinExecutionFeedbackAppliesAgeAndCapacityBounds(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return now.Add(time.Duration(minutes) * time.Minute) }
	samples := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "old", ObservedAt: at(-120), ActualRowsAfterStep: []uint64{1}},
		{PlanID: "p", ExecutionID: "recent-b", ObservedAt: at(-20), ActualRowsAfterStep: []uint64{2}},
		{PlanID: "p", ExecutionID: "recent-a", ObservedAt: at(-20), ActualRowsAfterStep: []uint64{3}},
		{PlanID: "p", ExecutionID: "newest", ObservedAt: at(-1), ActualRowsAfterStep: []uint64{4}},
		{PlanID: "p", ExecutionID: "unknown", ActualRowsAfterStep: []uint64{5}},
	}
	got, err := RetainJoinExecutionFeedback("p", samples, JoinExecutionFeedbackRetentionPolicy{
		Now: now, MaxAge: time.Hour, MaxSamples: 2,
	})
	if err != nil { t.Fatal(err) }
	if got.DroppedExpired != 1 || got.DroppedUntimestamped != 1 || got.DroppedByCapacity != 1 {
		t.Fatalf("drop counts = %+v", got)
	}
	wantIDs := []string{"recent-a", "newest"}
	ids := make([]string, len(got.Retained))
	for i, sample := range got.Retained { ids[i] = sample.ExecutionID }
	if !reflect.DeepEqual(ids, wantIDs) { t.Fatalf("retained IDs=%v, want %v", ids, wantIDs) }
}

func TestRetainJoinExecutionFeedbackIsDeterministicAndDetached(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	samples := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "b", ObservedAt: now, ActualRowsAfterStep: []uint64{2}},
		{PlanID: "p", ExecutionID: "a", ObservedAt: now, ActualRowsAfterStep: []uint64{1}},
	}
	got, err := RetainJoinExecutionFeedback("p", samples, JoinExecutionFeedbackRetentionPolicy{MaxSamples: 2})
	if err != nil { t.Fatal(err) }
	if got.Retained[0].ExecutionID != "a" || got.Retained[1].ExecutionID != "b" {
		t.Fatalf("equal-time order is not deterministic: %+v", got.Retained)
	}
	got.Retained[0].ActualRowsAfterStep[0] = 99
	if samples[1].ActualRowsAfterStep[0] != 1 { t.Fatal("retained sample aliases caller-owned cardinality slice") }
}

func TestRetainJoinExecutionFeedbackRejectsInvalidPolicyAndEvidence(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	valid := JoinExecutionFeedback{PlanID: "p", ExecutionID: "e", ObservedAt: now, ActualRowsAfterStep: []uint64{1}}
	tests := []struct {
		name string
		planID string
		samples []JoinExecutionFeedback
		policy JoinExecutionFeedbackRetentionPolicy
	}{
		{"empty plan", "", []JoinExecutionFeedback{valid}, JoinExecutionFeedbackRetentionPolicy{MaxSamples: 1}},
		{"zero capacity", "p", []JoinExecutionFeedback{valid}, JoinExecutionFeedbackRetentionPolicy{}},
		{"negative age", "p", []JoinExecutionFeedback{valid}, JoinExecutionFeedbackRetentionPolicy{MaxAge: -time.Second, MaxSamples: 1}},
		{"missing clock", "p", []JoinExecutionFeedback{valid}, JoinExecutionFeedbackRetentionPolicy{MaxAge: time.Hour, MaxSamples: 1}},
		{"wrong plan", "p", []JoinExecutionFeedback{{PlanID: "other", ExecutionID: "e"}}, JoinExecutionFeedbackRetentionPolicy{MaxSamples: 1}},
		{"empty execution", "p", []JoinExecutionFeedback{{PlanID: "p"}}, JoinExecutionFeedbackRetentionPolicy{MaxSamples: 1}},
		{"duplicate execution", "p", []JoinExecutionFeedback{valid, valid}, JoinExecutionFeedbackRetentionPolicy{MaxSamples: 2}},
		{"future timestamp", "p", []JoinExecutionFeedback{{PlanID: "p", ExecutionID: "future", ObservedAt: now.Add(time.Second)}}, JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := RetainJoinExecutionFeedback(test.planID, test.samples, test.policy); err == nil {
				t.Fatal("expected invalid retention input to be rejected")
			}
		})
	}
}

func TestRetainJoinExecutionFeedbackKeepsBoundaryTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	boundary := now.Add(-time.Hour)
	sample := JoinExecutionFeedback{PlanID: "p", ExecutionID: "boundary", ObservedAt: boundary}
	got, err := RetainJoinExecutionFeedback("p", []JoinExecutionFeedback{sample},
		JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 1})
	if err != nil { t.Fatal(err) }
	if len(got.Retained) != 1 || got.DroppedExpired != 0 {
		t.Fatalf("sample exactly at age cutoff should be retained: %+v", got)
	}
}


func TestCalibrateRetainedJoinExecutionFeedbackUsesOnlyRetainedWindow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	samples := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "expired", ObservedAt: now.Add(-2 * time.Hour), ActualRowsAfterStep: []uint64{1000}},
		{PlanID: "p", ExecutionID: "fresh-a", ObservedAt: now.Add(-2 * time.Minute), ActualRowsAfterStep: []uint64{10}},
		{PlanID: "p", ExecutionID: "fresh-b", ObservedAt: now.Add(-time.Minute), ActualRowsAfterStep: []uint64{20}},
	}
	calibration, retained, err := CalibrateRetainedJoinExecutionFeedback("p", samples,
		JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 2})
	if err != nil { t.Fatal(err) }
	if retained.DroppedExpired != 1 || calibration.SampleCount != 2 {
		t.Fatalf("retention/calibration mismatch: retained=%+v calibration=%+v", retained, calibration)
	}
	if calibration.MedianRowsAfterStep[0] != 15 {
		t.Fatalf("median=%d, want 15 from fresh samples only", calibration.MedianRowsAfterStep[0])
	}
}

func TestCalibrateRetainedJoinExecutionFeedbackRejectsEmptyWindow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	sample := JoinExecutionFeedback{PlanID: "p", ExecutionID: "expired", ObservedAt: now.Add(-2 * time.Hour), ActualRowsAfterStep: []uint64{1}}
	_, retained, err := CalibrateRetainedJoinExecutionFeedback("p", []JoinExecutionFeedback{sample},
		JoinExecutionFeedbackRetentionPolicy{Now: now, MaxAge: time.Hour, MaxSamples: 2})
	if err == nil { t.Fatal("expected empty retained window to fail calibration") }
	if retained.DroppedExpired != 1 || len(retained.Retained) != 0 {
		t.Fatalf("retention diagnostics lost on empty window: %+v", retained)
	}
}
