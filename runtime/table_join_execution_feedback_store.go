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
	versions [joinExecutionFeedbackStoreVersionSlots]uint64
}

const joinExecutionFeedbackStoreVersionSlots = 64

// joinExecutionFeedbackStoreVersionSlot maps a plan to a bounded generation
// slot. Collisions may cause harmless extra retries, while unrelated plans
// usually avoid invalidating one another without retaining per-plan tombstones.
func joinExecutionFeedbackStoreVersionSlot(planID string) uint8 {
	var hash uint32 = 2166136261
	for i := 0; i < len(planID); i++ {
		hash ^= uint32(planID[i])
		hash *= 16777619
	}
	return uint8(hash % joinExecutionFeedbackStoreVersionSlots)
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
	store.versions[joinExecutionFeedbackStoreVersionSlot(candidate.PlanID)]++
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

// Retain uses optimistic snapshot/commit so filtering and sorting do not
// hold the write lock. A concurrent mutation changes the store version and
// forces this operation to retry rather than overwrite newly added evidence.
const joinExecutionFeedbackStoreMaxOptimisticRetries = 8

func (store *JoinExecutionFeedbackStore) Retain(
	planID string,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionFeedbackRetentionResult, error) {
	if planID == "" {
		return JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join feedback retention requires a non-empty plan ID")
	}
	for attempts := 0; ; attempts++ {
		if attempts >= joinExecutionFeedbackStoreMaxOptimisticRetries {
			// Under sustained write contention, stop retrying indefinitely and
			// complete one retention pass while holding the write lock.
			store.mu.Lock()
			result, err := store.retainLocked(planID, policy)
			store.mu.Unlock()
			return result, err
		}

		store.mu.RLock()
		slot := joinExecutionFeedbackStoreVersionSlot(planID)
		version := store.versions[slot]
		executions := store.byPlan[planID]
		samples := make([]JoinExecutionFeedback, 0, len(executions))
		for _, feedback := range executions {
			samples = append(samples, feedback.Clone())
		}
		store.mu.RUnlock()

		result, err := RetainJoinExecutionFeedback(planID, samples, policy)
		if err != nil {
			return JoinExecutionFeedbackRetentionResult{}, err
		}
		retained := make(map[string]JoinExecutionFeedback, len(result.Retained))
		for _, feedback := range result.Retained {
			retained[feedback.ExecutionID] = feedback.Clone()
		}

		store.mu.Lock()
		if store.versions[slot] != version {
			store.mu.Unlock()
			continue
		}
		if len(retained) == 0 {
			delete(store.byPlan, planID)
		} else {
			if store.byPlan == nil {
				store.byPlan = make(map[string]map[string]JoinExecutionFeedback)
			}
			store.byPlan[planID] = retained
		}
		store.versions[slot]++
		store.mu.Unlock()
		return result, nil
	}
}

// retainLocked performs the complete retention transaction while the caller
// holds store.mu for writing. It is the progress-guaranteeing fallback used
// after repeated optimistic conflicts.
func (store *JoinExecutionFeedbackStore) retainLocked(
	planID string,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionFeedbackRetentionResult, error) {
	executions := store.byPlan[planID]
	samples := make([]JoinExecutionFeedback, 0, len(executions))
	for _, feedback := range executions {
		samples = append(samples, feedback.Clone())
	}
	result, err := RetainJoinExecutionFeedback(planID, samples, policy)
	if err != nil {
		return JoinExecutionFeedbackRetentionResult{}, err
	}
	retained := make(map[string]JoinExecutionFeedback, len(result.Retained))
	for _, feedback := range result.Retained {
		retained[feedback.ExecutionID] = feedback.Clone()
	}
	if len(retained) == 0 {
		delete(store.byPlan, planID)
	} else {
		if store.byPlan == nil {
			store.byPlan = make(map[string]map[string]JoinExecutionFeedback)
		}
		store.byPlan[planID] = retained
	}
	store.versions[joinExecutionFeedbackStoreVersionSlot(planID)]++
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


// Calibrate snapshots one plan under a read lock, then performs the relatively
// expensive median calculation after releasing the lock. Concurrent writers
// can therefore continue while calibration runs.
func (store *JoinExecutionFeedbackStore) Calibrate(planID string) (JoinExecutionCalibration, error) {
	samples, err := store.Snapshot(planID)
	if err != nil {
		return JoinExecutionCalibration{}, err
	}
	if len(samples) == 0 {
		return JoinExecutionCalibration{}, fmt.Errorf("Join feedback store has no samples for plan %q", planID)
	}
	return CalibrateJoinExecutionFeedback(samples)
}

// RetainAndCalibrate atomically applies retention to the stored plan evidence,
// then calibrates the detached retained result without holding the store lock.
func (store *JoinExecutionFeedbackStore) RetainAndCalibrate(
	planID string,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionCalibration, JoinExecutionFeedbackRetentionResult, error) {
	retained, err := store.Retain(planID, policy)
	if err != nil {
		return JoinExecutionCalibration{}, JoinExecutionFeedbackRetentionResult{}, err
	}
	if len(retained.Retained) == 0 {
		return JoinExecutionCalibration{}, retained, fmt.Errorf("Join feedback retention produced no samples for plan %q", planID)
	}
	calibration, err := CalibrateJoinExecutionFeedback(retained.Retained)
	if err != nil {
		return JoinExecutionCalibration{}, retained, err
	}
	return calibration, retained, nil
}

 
// AddBatch inserts a batch atomically under one write lock. Identical
// duplicates within the batch or already in the store are idempotent. If any
// identity conflicts with existing or earlier batch evidence, nothing is
// inserted. The returned count is the number of newly stored executions.
func (store *JoinExecutionFeedbackStore) AddBatch(batch []JoinExecutionFeedback) (int, error) {
	candidates := make([]JoinExecutionFeedback, len(batch))
	withinBatch := make(map[string]map[string]JoinExecutionFeedback)
	for i, feedback := range batch {
		if feedback.PlanID == "" {
			return 0, fmt.Errorf("Join feedback batch item %d requires a non-empty plan ID", i)
		}
		if feedback.ExecutionID == "" {
			return 0, fmt.Errorf("Join feedback batch item %d requires a non-empty execution ID", i)
		}
		candidate := feedback.Clone()
		candidates[i] = candidate
		byExecution := withinBatch[candidate.PlanID]
		if byExecution == nil {
			byExecution = make(map[string]JoinExecutionFeedback)
			withinBatch[candidate.PlanID] = byExecution
		}
		if previous, exists := byExecution[candidate.ExecutionID]; exists {
			if !sameJoinExecutionFeedback(previous, candidate) {
				return 0, fmt.Errorf("Join feedback batch repeats execution ID %q for plan %q with different evidence", candidate.ExecutionID, candidate.PlanID)
			}
			continue
		}
		byExecution[candidate.ExecutionID] = candidate
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	for planID, executions := range withinBatch {
		existing := store.byPlan[planID]
		for executionID, candidate := range executions {
			if previous, exists := existing[executionID]; exists && !sameJoinExecutionFeedback(previous, candidate) {
				return 0, fmt.Errorf("Join execution ID %q for plan %q already exists with different evidence", executionID, planID)
			}
		}
	}
	if store.byPlan == nil {
		store.byPlan = make(map[string]map[string]JoinExecutionFeedback)
	}
	inserted := 0
	var changed [joinExecutionFeedbackStoreVersionSlots]bool
	for _, candidate := range candidates {
		executions := store.byPlan[candidate.PlanID]
		if executions == nil {
			executions = make(map[string]JoinExecutionFeedback)
			store.byPlan[candidate.PlanID] = executions
		}
		if _, exists := executions[candidate.ExecutionID]; exists {
			continue
		}
		executions[candidate.ExecutionID] = candidate
		changed[joinExecutionFeedbackStoreVersionSlot(candidate.PlanID)] = true
		inserted++
	}
	if inserted > 0 {
		for slot, didChange := range changed {
			if didChange {
				store.versions[slot]++
			}
		}
	}
	return inserted, nil
}

// Delete removes one execution. It returns whether an entry existed.
func (store *JoinExecutionFeedbackStore) Delete(planID, executionID string) (bool, error) {
	if planID == "" || executionID == "" {
		return false, fmt.Errorf("Join feedback deletion requires non-empty plan and execution IDs")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	executions := store.byPlan[planID]
	if _, exists := executions[executionID]; !exists {
		return false, nil
	}
	delete(executions, executionID)
	store.versions[joinExecutionFeedbackStoreVersionSlot(planID)]++
	if len(executions) == 0 {
		delete(store.byPlan, planID)
	}
	return true, nil
}

// ClearPlan removes all evidence for one plan and returns the number removed.
func (store *JoinExecutionFeedbackStore) ClearPlan(planID string) (int, error) {
	if planID == "" {
		return 0, fmt.Errorf("Join feedback clear requires a non-empty plan ID")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	count := len(store.byPlan[planID])
	delete(store.byPlan, planID)
	if count > 0 {
		store.versions[joinExecutionFeedbackStoreVersionSlot(planID)]++
	}
	return count, nil
}

// JoinExecutionFeedbackStoreStats is a point-in-time aggregate of store size.
type JoinExecutionFeedbackStoreStats struct {
	PlanCount int
	ExecutionCount int
}

// Stats returns a consistent aggregate count without exposing internal maps.
func (store *JoinExecutionFeedbackStore) Stats() JoinExecutionFeedbackStoreStats {
	store.mu.RLock()
	defer store.mu.RUnlock()
	stats := JoinExecutionFeedbackStoreStats{PlanCount: len(store.byPlan)}
	for _, executions := range store.byPlan {
		stats.ExecutionCount += len(executions)
	}
	return stats
}
