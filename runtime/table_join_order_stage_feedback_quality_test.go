package runtime

import (
	"testing"
	"time"
)

func qualityFeedbackFixture(now time.Time) JoinOrderStageFeedback {
	oldest := now.Add(-time.Hour)
	return JoinOrderStageFeedback{
		StageFingerprint: "stage-fingerprint",
		SampleCount: 4,
		ObservedRows: 120,
		WeightPercent: 50,
		ObservedAt: oldest,
		SourcePlanID: "source-plan",
		TimestampedSampleCount: 4,
		LatestObservedAt: now.Add(-30 * time.Minute),
		RelativeSpreadPercent: 8,
		MedianRelativeErrorPercent: 75,
	}
}

func qualityPolicyFixture(now time.Time) JoinOrderStageFeedbackQualityPolicy {
	return JoinOrderStageFeedbackQualityPolicy{
		Now: now,
		MaxAge: 24 * time.Hour,
		MinSamples: 3,
		MaxRelativeSpreadPercent: 10,
	}
}

func TestAssessJoinOrderStageFeedbackQualityKeepsDimensionsSeparate(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	feedback := qualityFeedbackFixture(now)
	got, err := AssessJoinOrderStageFeedbackQuality(feedback, qualityPolicyFixture(now))
	if err != nil {
		t.Fatal(err)
	}
	if got.Freshness != JoinFeedbackFreshnessFresh || got.Age != time.Hour {
		t.Fatalf("freshness/age = %q/%v", got.Freshness, got.Age)
	}
	if !got.SampleSufficient || got.SampleCount != 4 {
		t.Fatalf("sample sufficiency = %+v", got)
	}
	if got.TimestampCoverageBasisPoints != 10000 || !got.HasCompleteTimestampWindow {
		t.Fatalf("timestamp coverage = %+v", got)
	}
	if got.DispersionStatus != JoinFeedbackThresholdWithin || got.RelativeSpreadPercent != 8 {
		t.Fatalf("dispersion = %+v", got)
	}
	if got.EstimationErrorStatus != JoinFeedbackThresholdDiagnosticOnly || got.MedianRelativeErrorPercent != 75 {
		t.Fatalf("estimate error should remain diagnostic-only: %+v", got)
	}
	if !got.ProvenanceComplete || !got.EligibleByPolicy {
		t.Fatalf("complete fresh evidence should be eligible: %+v", got)
	}
}

func TestAssessJoinOrderStageFeedbackQualityDistinguishesPartialTimestampCoverage(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	feedback := qualityFeedbackFixture(now)
	feedback.TimestampedSampleCount = 2
	got, err := AssessJoinOrderStageFeedbackQuality(feedback, qualityPolicyFixture(now))
	if err != nil {
		t.Fatal(err)
	}
	if got.TimestampCoverageBasisPoints != 5000 {
		t.Fatalf("coverage = %d basis points, want 5000", got.TimestampCoverageBasisPoints)
	}
	if got.Freshness != JoinFeedbackFreshnessUnknown || got.HasCompleteTimestampWindow || got.ProvenanceComplete || got.EligibleByPolicy {
		t.Fatalf("partial timestamps must remain freshness-unknown: %+v", got)
	}
}

func TestAssessJoinOrderStageFeedbackQualityReportsStaleFutureAndUnknown(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	policy := qualityPolicyFixture(now)
	tests := []struct {
		name string
		mutate func(*JoinOrderStageFeedback)
		want JoinFeedbackFreshness
	}{
		{"stale", func(f *JoinOrderStageFeedback) { f.ObservedAt = now.Add(-48*time.Hour); f.LatestObservedAt = now.Add(-47*time.Hour) }, JoinFeedbackFreshnessStale},
		{"future", func(f *JoinOrderStageFeedback) { f.ObservedAt = now.Add(time.Minute); f.LatestObservedAt = now.Add(time.Hour) }, JoinFeedbackFreshnessFuture},
		{"unknown", func(f *JoinOrderStageFeedback) { f.ObservedAt = time.Time{} }, JoinFeedbackFreshnessUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			feedback := qualityFeedbackFixture(now)
			test.mutate(&feedback)
			got, err := AssessJoinOrderStageFeedbackQuality(feedback, policy)
			if err != nil {
				t.Fatal(err)
			}
			if got.Freshness != test.want || got.EligibleByPolicy {
				t.Fatalf("quality = %+v, want freshness %q and ineligible", got, test.want)
			}
		})
	}
}

func TestAssessJoinOrderStageFeedbackQualityAppliesIndependentThresholds(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	feedback := qualityFeedbackFixture(now)
	policy := qualityPolicyFixture(now)
	policy.MinSamples = 5
	policy.MaxRelativeSpreadPercent = 5
	policy.MaxMedianRelativeErrorPercent = 50
	got, err := AssessJoinOrderStageFeedbackQuality(feedback, policy)
	if err != nil {
		t.Fatal(err)
	}
	if got.SampleSufficient {
		t.Fatal("four samples should not satisfy a five-sample minimum")
	}
	if got.DispersionStatus != JoinFeedbackThresholdExceeded {
		t.Fatalf("dispersion status = %q", got.DispersionStatus)
	}
	if got.EstimationErrorStatus != JoinFeedbackThresholdExceeded {
		t.Fatalf("estimate error status = %q", got.EstimationErrorStatus)
	}
	if got.EligibleByPolicy {
		t.Fatal("evidence failing independent policy gates must not be eligible")
	}
}

func TestAssessJoinOrderStageFeedbackQualityRejectsMalformedEvidenceAndPolicy(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	feedback := qualityFeedbackFixture(now)
	policy := qualityPolicyFixture(now)
	tests := []struct {
		name string
		feedback JoinOrderStageFeedback
		policy JoinOrderStageFeedbackQualityPolicy
	}{
		{"missing fingerprint", func() JoinOrderStageFeedback { f:=feedback; f.StageFingerprint=""; return f }(), policy},
		{"timestamp count overflow", func() JoinOrderStageFeedback { f:=feedback; f.TimestampedSampleCount=5; return f }(), policy},
		{"missing now", feedback, JoinOrderStageFeedbackQualityPolicy{MaxAge: time.Hour, MinSamples: 1}},
		{"missing max age", feedback, JoinOrderStageFeedbackQualityPolicy{Now: now, MinSamples: 1}},
		{"missing minimum samples", feedback, JoinOrderStageFeedbackQualityPolicy{Now: now, MaxAge: time.Hour}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := AssessJoinOrderStageFeedbackQuality(test.feedback, test.policy); err == nil {
				t.Fatal("expected invalid evidence or policy error")
			}
		})
	}
}
