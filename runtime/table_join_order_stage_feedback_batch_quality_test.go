package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestAssessJoinOrderStageFeedbackBatchQualitySortsAndAggregates(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	good := qualityFeedbackFixture(now)
	good.StageFingerprint = "z-good"
	stale := qualityFeedbackFixture(now)
	stale.StageFingerprint = "a-stale"
	stale.ObservedAt = now.Add(-48 * time.Hour)
	stale.LatestObservedAt = now.Add(-47 * time.Hour)
	partial := qualityFeedbackFixture(now)
	partial.StageFingerprint = "m-partial"
	partial.TimestampedSampleCount = 2
	input := []JoinOrderStageFeedback{good, stale, partial}
	before := append([]JoinOrderStageFeedback(nil), input...)
	entries, summary, err := AssessJoinOrderStageFeedbackBatchQuality(input, qualityPolicyFixture(now))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatal("batch assessment mutated input")
	}
	if len(entries) != 3 || entries[0].Quality.StageFingerprint != "a-stale" ||
		entries[1].Quality.StageFingerprint != "m-partial" ||
		entries[2].Quality.StageFingerprint != "z-good" {
		t.Fatalf("entries are not deterministically sorted: %+v", entries)
	}
	if summary.Total != 3 || summary.Eligible != 1 || summary.Rejected != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.ByReason[JoinFeedbackRejectStale] != 1 ||
		summary.ByReason[JoinFeedbackRejectUnknownFreshness] != 1 ||
		summary.ByReason[JoinFeedbackRejectIncompleteProvenance] != 1 {
		t.Fatalf("unexpected rejection counts: %+v", summary.ByReason)
	}
	if !reflect.DeepEqual(entries[0].RejectionReasons, []JoinOrderStageFeedbackRejectionReason{
		JoinFeedbackRejectStale,
	}) {
		t.Fatalf("stale reasons = %v", entries[0].RejectionReasons)
	}
}

func TestAssessJoinOrderStageFeedbackBatchQualityRejectsDuplicateAndMalformedEntries(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	feedback := qualityFeedbackFixture(now)
	_, _, err := AssessJoinOrderStageFeedbackBatchQuality(
		[]JoinOrderStageFeedback{feedback, feedback}, qualityPolicyFixture(now))
	if err == nil {
		t.Fatal("expected duplicate fingerprint error")
	}
	malformed := feedback
	malformed.TimestampedSampleCount = malformed.SampleCount + 1
	_, _, err = AssessJoinOrderStageFeedbackBatchQuality(
		[]JoinOrderStageFeedback{malformed}, qualityPolicyFixture(now))
	if err == nil {
		t.Fatal("expected malformed item error")
	}
}

func TestAssessJoinOrderStageFeedbackBatchQualityEmptyBatch(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	entries, summary, err := AssessJoinOrderStageFeedbackBatchQuality(
		nil, qualityPolicyFixture(now))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || summary.Total != 0 || summary.Eligible != 0 ||
		summary.Rejected != 0 || len(summary.ByReason) != 0 {
		t.Fatalf("empty batch result = %+v %+v", entries, summary)
	}
}
