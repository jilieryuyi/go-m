package runtime

import (
	"fmt"
	"sort"
)

// JoinOrderStageFeedbackRejectionReason is a stable machine-readable reason
// why a feedback item cannot be used under a quality policy.
type JoinOrderStageFeedbackRejectionReason string

const (
	JoinFeedbackRejectStale JoinOrderStageFeedbackRejectionReason = "stale"
	JoinFeedbackRejectUnknownFreshness JoinOrderStageFeedbackRejectionReason = "unknown-freshness"
	JoinFeedbackRejectFuture JoinOrderStageFeedbackRejectionReason = "future-timestamp"
	JoinFeedbackRejectInsufficientSamples JoinOrderStageFeedbackRejectionReason = "insufficient-samples"
	JoinFeedbackRejectExcessiveDispersion JoinOrderStageFeedbackRejectionReason = "excessive-dispersion"
	JoinFeedbackRejectExcessiveEstimateError JoinOrderStageFeedbackRejectionReason = "excessive-estimation-error"
	JoinFeedbackRejectIncompleteProvenance JoinOrderStageFeedbackRejectionReason = "incomplete-provenance"
)

// JoinOrderStageFeedbackQualityEntry associates one quality assessment with
// its stable rejection reasons. Entries are ordered by stage fingerprint.
type JoinOrderStageFeedbackQualityEntry struct {
	Quality JoinOrderStageFeedbackQuality
	RejectionReasons []JoinOrderStageFeedbackRejectionReason
}

// JoinOrderStageFeedbackQualitySummary aggregates counts without weighting or
// collapsing independent evidence dimensions into a score.
type JoinOrderStageFeedbackQualitySummary struct {
	Total int
	Eligible int
	Rejected int
	ByReason map[JoinOrderStageFeedbackRejectionReason]int
}

// AssessJoinOrderStageFeedbackBatchQuality assesses a batch deterministically.
// Duplicate fingerprints are rejected because they make stage-level evidence
// ambiguous. The input slice and its elements are never modified.
func AssessJoinOrderStageFeedbackBatchQuality(
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackQualityPolicy,
) ([]JoinOrderStageFeedbackQualityEntry, JoinOrderStageFeedbackQualitySummary, error) {
	entries := make([]JoinOrderStageFeedbackQualityEntry, 0, len(feedback))
	seen := make(map[string]struct{}, len(feedback))
	summary := JoinOrderStageFeedbackQualitySummary{
		Total: len(feedback),
		ByReason: make(map[JoinOrderStageFeedbackRejectionReason]int),
	}
	for index, item := range feedback {
		if _, exists := seen[item.StageFingerprint]; exists {
			return nil, JoinOrderStageFeedbackQualitySummary{}, fmt.Errorf("duplicate Join feedback stage fingerprint %q at index %d", item.StageFingerprint, index)
		}
		seen[item.StageFingerprint] = struct{}{}
		quality, err := AssessJoinOrderStageFeedbackQuality(item, policy)
		if err != nil {
			return nil, JoinOrderStageFeedbackQualitySummary{}, fmt.Errorf("assess Join feedback at index %d: %w", index, err)
		}
		reasons := make([]JoinOrderStageFeedbackRejectionReason, 0, 7)
		switch quality.Freshness {
		case JoinFeedbackFreshnessStale:
			reasons = append(reasons, JoinFeedbackRejectStale)
		case JoinFeedbackFreshnessUnknown:
			reasons = append(reasons, JoinFeedbackRejectUnknownFreshness)
		case JoinFeedbackFreshnessFuture:
			reasons = append(reasons, JoinFeedbackRejectFuture)
		}
		if !quality.SampleSufficient {
			reasons = append(reasons, JoinFeedbackRejectInsufficientSamples)
		}
		if quality.DispersionStatus == JoinFeedbackThresholdExceeded {
			reasons = append(reasons, JoinFeedbackRejectExcessiveDispersion)
		}
		if quality.EstimationErrorStatus == JoinFeedbackThresholdExceeded {
			reasons = append(reasons, JoinFeedbackRejectExcessiveEstimateError)
		}
		if !quality.ProvenanceComplete {
			reasons = append(reasons, JoinFeedbackRejectIncompleteProvenance)
		}
		entries = append(entries, JoinOrderStageFeedbackQualityEntry{
			Quality: quality,
			RejectionReasons: reasons,
		})
		if len(reasons) == 0 && quality.EligibleByPolicy {
			summary.Eligible++
		} else {
			summary.Rejected++
			for _, reason := range reasons {
				summary.ByReason[reason]++
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Quality.StageFingerprint < entries[j].Quality.StageFingerprint
	})
	return entries, summary, nil
}
