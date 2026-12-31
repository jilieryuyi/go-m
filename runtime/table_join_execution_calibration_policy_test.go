package runtime

import (
	"reflect"
	"testing"
	"time"
)

func calibrationFixture() JoinExecutionCalibration {
	return JoinExecutionCalibration{
		PlanID: "plan-fingerprint", SampleCount: 4,
		ExecutionIDs: []string{"e1", "e2", "e3", "e4"},
		MedianRowsAfterStep: []uint64{100, 20},
		MinRowsAfterStep: []uint64{95, 19},
		MaxRowsAfterStep: []uint64{105, 21},
	}
}

func TestAssessJoinExecutionCalibrationAcceptsStableSufficientSamples(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}
	got, err := AssessJoinExecutionCalibration(plan, calibrationFixture(), JoinExecutionCalibrationPolicy{
		MinSamples: 3, MaxRelativeSpreadPercent: 10,
	})
	if err != nil { t.Fatal(err) }
	if !got.Accepted || got.SampleCount != 4 || len(got.RelativeSpreadPercent) != 2 {
		t.Fatalf("assessment = %+v", got)
	}
	if !reflect.DeepEqual(got.EstimatedRowsAfterStep, []uint64{80, 25}) {
		t.Fatalf("assessment changed optimizer estimates: %v", got.EstimatedRowsAfterStep)
	}
}

func TestAssessJoinExecutionCalibrationRejectsInsufficientSamplesWithoutError(t *testing.T) {
	calibration := calibrationFixture()
	calibration.SampleCount = 2
	calibration.ExecutionIDs = calibration.ExecutionIDs[:2]
	got, err := AssessJoinExecutionCalibration(JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}, calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 10})
	if err != nil { t.Fatal(err) }
	if got.Accepted || got.Reason == "" { t.Fatalf("expected explicit insufficient-sample rejection: %+v", got) }
}

func TestAssessJoinExecutionCalibrationRejectsUnstableStage(t *testing.T) {
	calibration := calibrationFixture()
	calibration.MaxRowsAfterStep[1] = 40
	got, err := AssessJoinExecutionCalibration(JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}, calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 10})
	if err != nil { t.Fatal(err) }
	if got.Accepted || got.Reason == "" || got.RelativeSpreadPercent[1] <= 10 {
		t.Fatalf("expected stage dispersion rejection: %+v", got)
	}
}

func TestAssessJoinExecutionCalibrationRejectsMalformedEvidence(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}
	policy := JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10}
	tests := []struct {
		name string
		mutate func(*JoinExecutionCalibration)
	}{
		{"missing plan", func(c *JoinExecutionCalibration) { c.PlanID = "" }},
		{"duplicate execution", func(c *JoinExecutionCalibration) { c.ExecutionIDs[1] = c.ExecutionIDs[0] }},
		{"empty execution", func(c *JoinExecutionCalibration) { c.ExecutionIDs[0] = "" }},
		{"sample mismatch", func(c *JoinExecutionCalibration) { c.SampleCount++ }},
		{"timestamped sample overflow", func(c *JoinExecutionCalibration) { c.TimestampedSampleCount = c.SampleCount + 1 }},
		{"stage mismatch", func(c *JoinExecutionCalibration) { c.MedianRowsAfterStep = c.MedianRowsAfterStep[:1] }},
		{"inconsistent range", func(c *JoinExecutionCalibration) { c.MinRowsAfterStep[0] = 101 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calibration := calibrationFixture()
			test.mutate(&calibration)
			if _, err := AssessJoinExecutionCalibration(plan, calibration, policy); err == nil {
				t.Fatal("expected malformed calibration to be rejected")
			}
		})
	}
}

func TestAssessJoinExecutionCalibrationSpreadHandlesUint64Bounds(t *testing.T) {
	calibration := JoinExecutionCalibration{
		PlanID: "p", SampleCount: 2, ExecutionIDs: []string{"a", "b"},
		MedianRowsAfterStep: []uint64{^uint64(0)/2 + 1},
		MinRowsAfterStep: []uint64{0},
		MaxRowsAfterStep: []uint64{^uint64(0)},
	}
	got, err := AssessJoinExecutionCalibration(JoinOrderPlan{EstimatedRowsAfterStep: []uint64{1}}, calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10000})
	if err != nil { t.Fatal(err) }
	if got.RelativeSpreadPercent[0] != 200 {
		t.Fatalf("spread = %d%%, want 200%%", got.RelativeSpreadPercent[0])
	}
}


func TestAssessJoinExecutionCalibrationReportsMedianEstimateErrorWithoutRejectingStableFeedback(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}
	calibration := calibrationFixture()
	got, err := AssessJoinExecutionCalibration(plan, calibration, JoinExecutionCalibrationPolicy{
		MinSamples: 3, MaxRelativeSpreadPercent: 10,
	})
	if err != nil { t.Fatal(err) }
	if !got.Accepted { t.Fatalf("stable feedback should remain accepted by default: %+v", got) }
	want := []uint64{25, 20}
	if !reflect.DeepEqual(got.MedianRelativeErrorPercent, want) {
		t.Fatalf("median relative error=%v, want %v", got.MedianRelativeErrorPercent, want)
	}
}

func TestAssessJoinExecutionCalibrationCanGateMedianEstimateError(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}
	calibration := calibrationFixture()
	got, err := AssessJoinExecutionCalibration(plan, calibration, JoinExecutionCalibrationPolicy{
		MinSamples: 3, MaxRelativeSpreadPercent: 10, MaxMedianRelativeErrorPercent: 20,
	})
	if err != nil { t.Fatal(err) }
	if got.Accepted || got.Reason == "" || got.MedianRelativeErrorPercent[0] != 25 {
		t.Fatalf("expected optional median-error guardrail rejection: %+v", got)
	}
}

func TestAssessJoinExecutionCalibrationMedianErrorHandlesUint64Bounds(t *testing.T) {
	max := ^uint64(0)
	calibration := JoinExecutionCalibration{
		PlanID: "p", SampleCount: 2, ExecutionIDs: []string{"a", "b"},
		MedianRowsAfterStep: []uint64{max}, MinRowsAfterStep: []uint64{max}, MaxRowsAfterStep: []uint64{max},
	}
	got, err := AssessJoinExecutionCalibration(
		JoinOrderPlan{EstimatedRowsAfterStep: []uint64{1}}, calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 0},
	)
	if err != nil { t.Fatal(err) }
	if got.MedianRelativeErrorPercent[0] != max {
		t.Fatalf("median relative error=%d, want saturated uint64 maximum", got.MedianRelativeErrorPercent[0])
	}
}


func TestAssessJoinExecutionCalibrationPreservesDetachedPolicyAndProvenance(t *testing.T) {
	calibration := calibrationFixture()
	calibration.TimestampedSampleCount = 3
	base := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	calibration.OldestObservedAt = base
	calibration.LatestObservedAt = base.Add(2 * time.Hour)
	policy := JoinExecutionCalibrationPolicy{
		MinSamples: 3, MaxRelativeSpreadPercent: 10, MaxMedianRelativeErrorPercent: 50,
	}
	got, err := AssessJoinExecutionCalibration(
		JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}}, calibration, policy,
	)
	if err != nil { t.Fatal(err) }
	if !got.Accepted { t.Fatalf("expected accepted calibration: %+v", got) }
	if got.Policy != policy { t.Fatalf("policy snapshot=%+v, want %+v", got.Policy, policy) }
	if got.Provenance.PlanID != calibration.PlanID ||
		got.Provenance.SampleCount != calibration.SampleCount ||
		got.Provenance.TimestampedSampleCount != 3 ||
		!reflect.DeepEqual(got.Provenance.ExecutionIDs, calibration.ExecutionIDs) ||
		!got.Provenance.OldestObservedAt.Equal(base) ||
		!got.Provenance.LatestObservedAt.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("provenance snapshot incomplete: %+v", got.Provenance)
	}
	got.Provenance.ExecutionIDs[0] = "mutated"
	if calibration.ExecutionIDs[0] == "mutated" {
		t.Fatal("assessment provenance aliases calibration execution IDs")
	}
}


func TestAssessJoinExecutionCalibrationRejectsInconsistentTimestampProvenance(t *testing.T) {
	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		mutate func(*JoinExecutionCalibration)
	}{
		{
			name: "oldest without latest",
			mutate: func(c *JoinExecutionCalibration) {
				c.TimestampedSampleCount = 1
				c.OldestObservedAt = base
			},
		},
		{
			name: "latest without oldest",
			mutate: func(c *JoinExecutionCalibration) {
				c.TimestampedSampleCount = 1
				c.LatestObservedAt = base
			},
		},
		{
			name: "bounds without timestamped samples",
			mutate: func(c *JoinExecutionCalibration) {
				c.OldestObservedAt = base
				c.LatestObservedAt = base.Add(time.Minute)
			},
		},
		{
			name: "fully timestamped samples without bounds",
			mutate: func(c *JoinExecutionCalibration) {
				c.TimestampedSampleCount = c.SampleCount
			},
		},
		{
			name: "latest precedes oldest",
			mutate: func(c *JoinExecutionCalibration) {
				c.TimestampedSampleCount = 2
				c.OldestObservedAt = base.Add(time.Hour)
				c.LatestObservedAt = base
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calibration := calibrationFixture()
			test.mutate(&calibration)
			_, err := AssessJoinExecutionCalibration(
				JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}},
				calibration,
				JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10},
			)
			if err == nil {
				t.Fatal("expected inconsistent timestamp provenance to be rejected")
			}
		})
	}
}

func TestAssessJoinExecutionCalibrationAcceptsPartialTimestampBounds(t *testing.T) {
	calibration := calibrationFixture()
	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	calibration.TimestampedSampleCount = 2
	calibration.OldestObservedAt = base
	calibration.LatestObservedAt = base.Add(time.Minute)

	got, err := AssessJoinExecutionCalibration(
		JoinOrderPlan{EstimatedRowsAfterStep: []uint64{80, 25}},
		calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 10},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Accepted {
		t.Fatalf("partial but internally consistent timestamp provenance should be accepted: %+v", got)
	}
}
