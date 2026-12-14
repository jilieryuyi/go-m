package runtime

import (
	"fmt"
	"sort"
	"time"
)

// JoinExecutionFeedbackRetentionPolicy bounds the evidence set used for
// recalibration. A zero MaxAge disables age filtering; MaxSamples is always
// required so retained execution history has a deterministic memory bound.
type JoinExecutionFeedbackRetentionPolicy struct {
	Now time.Time
	MaxAge time.Duration
	MaxSamples int
}

// JoinExecutionFeedbackRetentionResult is a detached, deterministic snapshot
// of retained feedback and the number of samples excluded by retention.
type JoinExecutionFeedbackRetentionResult struct {
	PlanID string
	Retained []JoinExecutionFeedback
	DroppedExpired int
	DroppedUntimestamped int
	DroppedByCapacity int
}

// RetainJoinExecutionFeedback keeps the newest independent executions for one
// exact plan. It rejects malformed identities and duplicate execution IDs
// rather than silently allowing ambiguous evidence into calibration.
func RetainJoinExecutionFeedback(
	planID string,
	samples []JoinExecutionFeedback,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionFeedbackRetentionResult, error) {
	if planID == "" {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention requires a non-empty plan ID")
	}
	if policy.MaxSamples < 1 {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention maximum samples must be positive")
	}
	if policy.MaxAge < 0 {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention maximum age cannot be negative")
	}
	if policy.MaxAge > 0 && policy.Now.IsZero() {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention requires a reference time when maximum age is enabled")
	}

	result := JoinExecutionFeedbackRetentionResult{PlanID: planID}
	seen := make(map[string]struct{}, len(samples))
	candidates := make([]JoinExecutionFeedback, 0, len(samples))
	cutoff := time.Time{}
	if policy.MaxAge > 0 {
		cutoff = policy.Now.Add(-policy.MaxAge)
	}
	for i, sample := range samples {
		if sample.PlanID != planID {
			return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback sample %d belongs to plan %q; expected %q", i, sample.PlanID, planID)
		}
		if sample.ExecutionID == "" {
			return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback sample %d has an empty execution ID", i)
		}
		if _, exists := seen[sample.ExecutionID]; exists {
			return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback repeats execution ID %q", sample.ExecutionID)
		}
		seen[sample.ExecutionID] = struct{}{}

		if policy.MaxAge > 0 {
			if sample.ObservedAt.IsZero() {
				result.DroppedUntimestamped++
				continue
			}
			if sample.ObservedAt.After(policy.Now) {
				return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback execution %q is timestamped in the future", sample.ExecutionID)
			}
			if sample.ObservedAt.Before(cutoff) {
				result.DroppedExpired++
				continue
			}
		}
		candidates = append(candidates, sample.Clone())
	}

	// Rank by retention preference first: newest observation wins, and the
	// execution ID breaks equal-timestamp ties deterministically. Trimming
	// must run against that order; trimming the tail of an ascending sort
	// would keep the greater execution ID and contradict the documented
	// tie-break.
	sort.SliceStable(candidates, func(i, j int) bool {
		return joinExecutionFeedbackPreferred(candidates[i], candidates[j])
	})
	if len(candidates) > policy.MaxSamples {
		result.DroppedByCapacity = len(candidates) - policy.MaxSamples
		candidates = candidates[:policy.MaxSamples]
	}
	// Report retained evidence in ascending observation order so downstream
	// consumers see a stable, chronological window.
	sort.SliceStable(candidates, func(i, j int) bool {
		return joinExecutionFeedbackEarlier(candidates[i], candidates[j])
	})
	result.Retained = candidates
	return result, nil
}

// joinExecutionFeedbackPreferred orders by retention preference: a newer
// observation supersedes an older one, and equal timestamps prefer the
// lexicographically smaller execution ID.
func joinExecutionFeedbackPreferred(left, right JoinExecutionFeedback) bool {
	if left.ObservedAt.Equal(right.ObservedAt) {
		return left.ExecutionID < right.ExecutionID
	}
	if left.ObservedAt.IsZero() { return false }
	if right.ObservedAt.IsZero() { return true }
	return left.ObservedAt.After(right.ObservedAt)
}

// joinExecutionFeedbackEarlier yields a chronological window that keeps the
// same deterministic tie-break as the preference order. It is not the inverse
// of joinExecutionFeedbackPreferred because both orderings resolve equal
// timestamps toward the smaller execution ID.
func joinExecutionFeedbackEarlier(left, right JoinExecutionFeedback) bool {
	if left.ObservedAt.Equal(right.ObservedAt) {
		return left.ExecutionID < right.ExecutionID
	}
	if left.ObservedAt.IsZero() { return true }
	if right.ObservedAt.IsZero() { return false }
	return left.ObservedAt.Before(right.ObservedAt)
}


// CalibrateRetainedJoinExecutionFeedback applies retention before computing
// medians and spread. This is the preferred bounded-history entry point for
// callers that keep execution feedback across repeated optimizer runs.
func CalibrateRetainedJoinExecutionFeedback(
	planID string,
	samples []JoinExecutionFeedback,
	retentionPolicy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionCalibration, JoinExecutionFeedbackRetentionResult, error) {
	retained, err := RetainJoinExecutionFeedback(planID, samples, retentionPolicy)
	if err != nil {
		return JoinExecutionCalibration{}, JoinExecutionFeedbackRetentionResult{}, err
	}
	if len(retained.Retained) == 0 {
		return JoinExecutionCalibration{}, retained, fmt.Errorf("Join feedback retention produced no samples for calibration")
	}
	calibration, err := CalibrateJoinExecutionFeedback(retained.Retained)
	if err != nil {
		return JoinExecutionCalibration{}, retained, err
	}
	return calibration, retained, nil
}
