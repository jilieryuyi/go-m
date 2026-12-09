package runtime

import (
	"fmt"
	"sync"
)

// JoinAdaptiveDecisionRepository is the storage boundary for ordered
// per-workload optimizer decisions. Append must be atomic and idempotent for
// an identical sequence record; conflicting records must be rejected.
type JoinAdaptiveDecisionRepository interface {
	Append(JoinAdaptiveDecisionRecord) error
	Snapshot(workloadID string) ([]JoinAdaptiveDecisionRecord, error)
}

// JoinAdaptiveDecisionStore is a zero-value-ready in-memory implementation.
// Persistent implementations can satisfy the same contract without changing
// the optimizer journal.
type JoinAdaptiveDecisionStore struct {
	mu sync.RWMutex
	byWorkload map[string][]JoinAdaptiveDecisionRecord
}

var _ JoinAdaptiveDecisionRepository = (*JoinAdaptiveDecisionStore)(nil)

// Append commits one ordered decision. An exact retry of the latest record is
// idempotent; sequence gaps, stale writes, and conflicting retries fail.
func (store *JoinAdaptiveDecisionStore) Append(record JoinAdaptiveDecisionRecord) error {
	if store == nil {
		return fmt.Errorf("Join adaptive decision store is nil")
	}
	if record.WorkloadID == "" || record.Sequence == 0 ||
		record.IncumbentPlanID == "" || record.CandidatePlanID == "" ||
		record.IncumbentPlanID == record.CandidatePlanID ||
		record.IncumbentExecutionID == "" || record.CandidateExecutionID == "" ||
		record.IncumbentExecutionID == record.CandidateExecutionID ||
		record.ObservedAt.IsZero() || record.LastSwitchAt.After(record.ObservedAt) || record.Reason == "" {
		return fmt.Errorf("Join adaptive decision record is incomplete")
	}
	if record.Comparison.BaselinePlanID != record.IncumbentPlanID ||
		record.Comparison.CandidatePlanID != record.CandidatePlanID ||
		record.Comparison.BaselineExecutionID != record.IncumbentExecutionID ||
		record.Comparison.CandidateExecutionID != record.CandidateExecutionID {
		return fmt.Errorf("Join adaptive decision comparison identities do not match record")
	}
	if record.Accepted != record.Switched ||
		(record.Switched && (!record.OutcomeDecision.AcceptCandidate || record.Comparison.Classification != "improvement")) {
		return fmt.Errorf("Join adaptive decision has inconsistent acceptance and switch flags")
	}
	if record.Switched && !record.LastSwitchAt.Equal(record.ObservedAt) {
		return fmt.Errorf("Join adaptive decision switch time must equal its observation time")
	}
	if !record.Switched && record.Sequence == 1 && !record.LastSwitchAt.IsZero() {
		return fmt.Errorf("initial Join adaptive decision cannot reference a prior switch")
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if store.byWorkload == nil {
		store.byWorkload = make(map[string][]JoinAdaptiveDecisionRecord)
	}
	history := store.byWorkload[record.WorkloadID]
	if len(history) > 0 {
		latest := history[len(history)-1]
		if record.Sequence <= latest.Sequence {
			for _, previous := range history {
				if previous.Sequence == record.Sequence {
					if record == previous {
						return nil
					}
					return fmt.Errorf("Join adaptive decision sequence %d conflicts with stored record", record.Sequence)
				}
			}
			return fmt.Errorf("Join adaptive decision sequence %d is older than retained repository history", record.Sequence)
		}
		if record.Sequence != latest.Sequence+1 {
			return fmt.Errorf("Join adaptive decision sequence %d is not the next sequence after %d", record.Sequence, latest.Sequence)
		}
		if record.ObservedAt.Before(latest.ObservedAt) {
			return fmt.Errorf("Join adaptive decision timestamp precedes stored history")
		}
		if record.Switched {
			if !record.LastSwitchAt.Equal(record.ObservedAt) {
				return fmt.Errorf("Join adaptive decision switch time must equal its observation time")
			}
		} else if !record.LastSwitchAt.Equal(latest.LastSwitchAt) {
			return fmt.Errorf("Join adaptive decision changed last-switch time without switching")
		}
		effectiveIncumbent := latest.IncumbentPlanID
		if latest.Switched {
			effectiveIncumbent = latest.CandidatePlanID
		}
		if record.IncumbentPlanID != effectiveIncumbent {
			return fmt.Errorf("Join adaptive decision does not use the stored incumbent plan")
		}
		for _, previous := range history {
			if previous.CandidatePlanID == record.CandidatePlanID &&
				previous.CandidateExecutionID == record.CandidateExecutionID {
				return fmt.Errorf("Join adaptive decision repeats candidate execution evidence")
			}
		}
	}
	store.byWorkload[record.WorkloadID] = append(history, record)
	return nil
}

// Snapshot returns a detached decision history ordered by sequence.
func (store *JoinAdaptiveDecisionStore) Snapshot(workloadID string) ([]JoinAdaptiveDecisionRecord, error) {
	if store == nil || workloadID == "" {
		return nil, fmt.Errorf("Join adaptive decision snapshot requires a store and workload ID")
	}
	store.mu.RLock()
	history := append([]JoinAdaptiveDecisionRecord(nil), store.byWorkload[workloadID]...)
	store.mu.RUnlock()
	return history, nil
}
