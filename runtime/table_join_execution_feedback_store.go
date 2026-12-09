package runtime

import (
	"fmt"
	"sort"
	"sync"
)

// JoinExecutionFeedbackStore is a concurrency-safe, in-memory store for
// immutable-by-contract execution feedback. Evidence is partitioned by exact
// PlanID and keyed by ExecutionID. The zero value is ready for use.
type JoinExecutionFeedbackStore struct {
	mu sync.RWMutex
	byPlan map[string]map[string]JoinExecutionFeedback
}

// Add inserts one execution observation. Repeating an identical execution is
// idempotent; reusing its identity for different evidence is rejected.
func (store *JoinExecutionFeedbackStore) Add(feedback JoinExecutionFeedback) (bool, error) {
	if feedback.PlanID == "" {
		return false, fmt.Errorf("Join feedback store requires a non-empty plan ID")
	}
	if feedback.ExecutionID == "" {
		return false, fmt.Errorf("Join feedback store requires a non-empty execution ID")
	}
	candidate := feedback.Clone()

	store.mu.Lock()
	defer store.mu.Unlock()
	if store.byPlan == nil {
		store.byPlan = make(map[string]map[string]JoinExecutionFeedback)
	}
	executions := store.byPlan[candidate.PlanID]
	if executions == nil {
		executions = make(map[string]JoinExecutionFeedback)
		store.byPlan[candidate.PlanID] = executions
	}
	if existing, exists := executions[candidate.ExecutionID]; exists {
		if sameJoinExecutionFeedback(existing, candidate) {
			return false, nil
		}
		return false, fmt.Errorf("Join execution ID %q for plan %q already exists with different evidence", candidate.ExecutionID, candidate.PlanID)
	}
	executions[candidate.ExecutionID] = candidate
	return true, nil
}

// Snapshot returns a detached and deterministic view of one plan's evidence.
// Ordering is chronological; unknown timestamps sort before known timestamps,
// with ExecutionID as a stable tie-breaker.
func (store *JoinExecutionFeedbackStore) Snapshot(planID string) ([]JoinExecutionFeedback, error) {
	if planID == "" {
		return nil, fmt.Errorf("Join feedback snapshot requires a non-empty plan ID")
	}
	store.mu.RLock()
	executions := store.byPlan[planID]
	out := make([]JoinExecutionFeedback, 0, len(executions))
	for _, feedback := range executions {
		out = append(out, feedback.Clone())
	}
	store.mu.RUnlock()
	sortJoinExecutionFeedback(out)
	return out, nil
}

// Retain applies age and capacity bounds atomically with respect to Add and
// Snapshot. The retention calculation runs while holding the write lock so
// no concurrent insertion can be lost between snapshot and replacement.
func (store *JoinExecutionFeedbackStore) Retain(
	planID string,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionFeedbackRetentionResult, error) {
	if planID == "" {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention requires a non-empty plan ID")
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	executions := store.byPlan[planID]
	samples := make([]JoinExecutionFeedback, 0, len(executions))
	for _, feedback := range executions {
		samples = append(samples, feedback.Clone())
	}
	result, err := RetainJoinExecutionFeedback(planID, samples, policy)
	if err != nil {
		return JoinExecutionFeedbackRetentionResult{}, err
	}
	if len(result.Retained) == 0 {
		delete(store.byPlan, planID)
		return result, nil
	}
	retained := make(map[string]JoinExecutionFeedback, len(result.Retained))
	for _, feedback := range result.Retained {
		retained[feedback.ExecutionID] = feedback.Clone()
	}
	store.byPlan[planID] = retained
	return result, nil
}

// Count reports the number of stored executions for one exact plan.
func (store *JoinExecutionFeedbackStore) Count(planID string) (int, error) {
	if planID == "" {
		return 0, fmt.Errorf("Join feedback count requires a non-empty plan ID")
	}
	store.mu.RLock()
	count := len(store.byPlan[planID])
	store.mu.RUnlock()
	return count, nil
}

func sameJoinExecutionFeedback(left, right JoinExecutionFeedback) bool {
	if left.PlanID != right.PlanID || left.ExecutionID != right.ExecutionID ||
		!left.ObservedAt.Equal(right.ObservedAt) ||
		len(left.ActualRowsAfterStep) != len(right.ActualRowsAfterStep) {
		return false
	}
	for i := range left.ActualRowsAfterStep {
		if left.ActualRowsAfterStep[i] != right.ActualRowsAfterStep[i] {
			return false
		}
	}
	return true
}

func sortJoinExecutionFeedback(samples []JoinExecutionFeedback) {
	sort.Slice(samples, func(i, j int) bool {
		left, right := samples[i], samples[j]
		if left.ObservedAt.Equal(right.ObservedAt) {
			return left.ExecutionID < right.ExecutionID
		}
		if left.ObservedAt.IsZero() {
			return true
		}
		if right.ObservedAt.IsZero() {
			return false
		}
		return left.ObservedAt.Before(right.ObservedAt)
	})
}
