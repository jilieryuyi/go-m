package runtime

import (
	"fmt"
	"math/big"
	"time"
)

type JoinFeedbackFreshness string

const (
	JoinFeedbackFreshnessFresh JoinFeedbackFreshness = "fresh"
	JoinFeedbackFreshnessStale JoinFeedbackFreshness = "stale"
	JoinFeedbackFreshnessUnknown JoinFeedbackFreshness = "unknown"
	JoinFeedbackFreshnessFuture JoinFeedbackFreshness = "future"
)

type JoinFeedbackThresholdStatus string

const (
	JoinFeedbackThresholdUnknown JoinFeedbackThresholdStatus = "unknown"
	JoinFeedbackThresholdWithin JoinFeedbackThresholdStatus = "within"
	JoinFeedbackThresholdExceeded JoinFeedbackThresholdStatus = "exceeded"
	JoinFeedbackThresholdDiagnosticOnly JoinFeedbackThresholdStatus = "diagnostic-only"
)

// JoinOrderStageFeedbackQualityPolicy evaluates evidence at an explicit instant.
// A zero MaxMedianRelativeErrorPercent leaves prediction error diagnostic-only.
type JoinOrderStageFeedbackQualityPolicy struct {
	Now time.Time
	MaxAge time.Duration
	MinSamples int
	MaxRelativeSpreadPercent uint64
	MaxMedianRelativeErrorPercent uint64
}

// JoinOrderStageFeedbackQuality keeps independent quality dimensions visible.
// EligibleByPolicy is an explicit conjunction, not a weighted or opaque score.
type JoinOrderStageFeedbackQuality struct {
	StageFingerprint string
	Freshness JoinFeedbackFreshness
	Age time.Duration
	SampleCount int
	MinSamples int
	SampleSufficient bool
	TimestampedSampleCount int
	TimestampCoverageBasisPoints uint16
	HasCompleteTimestampWindow bool
	DispersionStatus JoinFeedbackThresholdStatus
	RelativeSpreadPercent uint64
	EstimationErrorStatus JoinFeedbackThresholdStatus
	MedianRelativeErrorPercent uint64
	ProvenanceComplete bool
	EligibleByPolicy bool
}

// AssessJoinOrderStageFeedbackQuality reports independent freshness, sample,
// timestamp, dispersion, estimate-error, and provenance dimensions for one
// stage. It does not mutate or automatically filter feedback used by the planner.
func AssessJoinOrderStageFeedbackQuality(
	feedback JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackQualityPolicy,
) (JoinOrderStageFeedbackQuality, error) {
	if policy.Now.IsZero() {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback quality policy requires an explicit current time")
	}
	if policy.MaxAge <= 0 {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback quality maximum age must be positive")
	}
	if policy.MinSamples < 1 {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback quality minimum samples must be positive")
	}
	if policy.MaxRelativeSpreadPercent > 10000 {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback quality maximum spread percent must not exceed 10000")
	}
	if feedback.StageFingerprint == "" || feedback.SampleCount <= 0 {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback quality requires a fingerprint and positive sample count")
	}
	if feedback.TimestampedSampleCount < 0 || feedback.TimestampedSampleCount > feedback.SampleCount {
		return JoinOrderStageFeedbackQuality{}, fmt.Errorf("Join feedback timestamped sample count is outside the sample count")
	}

	out := JoinOrderStageFeedbackQuality{
		StageFingerprint: feedback.StageFingerprint,
		SampleCount: feedback.SampleCount,
		MinSamples: policy.MinSamples,
		SampleSufficient: feedback.SampleCount >= policy.MinSamples,
		TimestampedSampleCount: feedback.TimestampedSampleCount,
		RelativeSpreadPercent: feedback.RelativeSpreadPercent,
		MedianRelativeErrorPercent: feedback.MedianRelativeErrorPercent,
		DispersionStatus: JoinFeedbackThresholdUnknown,
		EstimationErrorStatus: JoinFeedbackThresholdUnknown,
	}
	coverage := new(big.Int).Mul(big.NewInt(int64(feedback.TimestampedSampleCount)), big.NewInt(10000))
	coverage.Quo(coverage, big.NewInt(int64(feedback.SampleCount)))
	out.TimestampCoverageBasisPoints = uint16(coverage.Uint64())

	if feedback.TimestampedSampleCount == feedback.SampleCount &&
		!feedback.ObservedAt.IsZero() && !feedback.LatestObservedAt.IsZero() &&
		!feedback.LatestObservedAt.Before(feedback.ObservedAt) {
		out.HasCompleteTimestampWindow = true
		switch {
		case feedback.ObservedAt.After(policy.Now) || feedback.LatestObservedAt.After(policy.Now):
			out.Freshness = JoinFeedbackFreshnessFuture
		default:
			out.Age = policy.Now.Sub(feedback.ObservedAt)
			if out.Age >= policy.MaxAge {
				out.Freshness = JoinFeedbackFreshnessStale
			} else {
				out.Freshness = JoinFeedbackFreshnessFresh
			}
		}
	} else {
		out.Freshness = JoinFeedbackFreshnessUnknown
	}

	out.ProvenanceComplete = feedback.SourcePlanID != "" &&
		feedback.TimestampedSampleCount == feedback.SampleCount &&
		out.HasCompleteTimestampWindow

	if feedback.SourcePlanID != "" {
		if feedback.RelativeSpreadPercent <= policy.MaxRelativeSpreadPercent {
			out.DispersionStatus = JoinFeedbackThresholdWithin
		} else {
			out.DispersionStatus = JoinFeedbackThresholdExceeded
		}
		if policy.MaxMedianRelativeErrorPercent == 0 {
			out.EstimationErrorStatus = JoinFeedbackThresholdDiagnosticOnly
		} else if feedback.MedianRelativeErrorPercent <= policy.MaxMedianRelativeErrorPercent {
			out.EstimationErrorStatus = JoinFeedbackThresholdWithin
		} else {
			out.EstimationErrorStatus = JoinFeedbackThresholdExceeded
		}
	}

	out.EligibleByPolicy = out.Freshness == JoinFeedbackFreshnessFresh &&
		out.SampleSufficient &&
		out.DispersionStatus == JoinFeedbackThresholdWithin &&
		out.EstimationErrorStatus != JoinFeedbackThresholdExceeded &&
		out.ProvenanceComplete
	return out, nil
}
