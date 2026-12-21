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
	workloadIndexes map[string]*joinAdaptiveDecisionWorkloadIndex
}

type joinAdaptiveDecisionCandidateKey struct {
	planID string
	executionID string
}

type joinAdaptiveDecisionWorkloadIndex struct {
	bySequence map[uint64]JoinAdaptiveDecisionRecord
	candidateExecutions map[joinAdaptiveDecisionCandidateKey]struct{}
	parent *joinAdaptiveDecisionWorkloadIndex
}

func (index *joinAdaptiveDecisionWorkloadIndex) recordAtSequence(sequence uint64) (JoinAdaptiveDecisionRecord, bool) {
	for current := index; current != nil; current = current.parent {
		if record, ok := current.bySequence[sequence]; ok {
			return record, true
		}
	}
	return JoinAdaptiveDecisionRecord{}, false
}

func (index *joinAdaptiveDecisionWorkloadIndex) hasCandidateExecution(key joinAdaptiveDecisionCandidateKey) bool {
	for current := index; current != nil; current = current.parent {
		if _, ok := current.candidateExecutions[key]; ok {
			return true
		}
	}
	return false
}

func newJoinAdaptiveDecisionWorkloadIndex(history []JoinAdaptiveDecisionRecord) *joinAdaptiveDecisionWorkloadIndex {
	index := &joinAdaptiveDecisionWorkloadIndex{
		bySequence: make(map[uint64]JoinAdaptiveDecisionRecord, len(history)),
		candidateExecutions: make(map[joinAdaptiveDecisionCandidateKey]struct{}, len(history)),
	}
	for _, record := range history {
		index.bySequence[record.Sequence] = record
		index.candidateExecutions[joinAdaptiveDecisionCandidateKey{
			planID: record.CandidatePlanID, executionID: record.CandidateExecutionID,
		}] = struct{}{}
	}
	return index
}

var _ JoinAdaptiveDecisionRepository = (*JoinAdaptiveDecisionStore)(nil)

// validateJoinAdaptiveDecisionAppend checks a record against one immutable
// workload history. It returns duplicate=true for an exact retry without
// allocating or modifying the history.
func validateJoinAdaptiveDecisionAppend(record JoinAdaptiveDecisionRecord, history []JoinAdaptiveDecisionRecord) (duplicate bool, err error) {
	return validateJoinAdaptiveDecisionAppendIndexed(record, history, nil)
}

func validateJoinAdaptiveDecisionAppendIndexed(record JoinAdaptiveDecisionRecord, history []JoinAdaptiveDecisionRecord, index *joinAdaptiveDecisionWorkloadIndex) (duplicate bool, err error) {
	if record.WorkloadID == "" || record.Sequence == 0 ||
		record.IncumbentPlanID == "" || record.CandidatePlanID == "" ||
		record.IncumbentPlanID == record.CandidatePlanID ||
		record.IncumbentExecutionID == "" || record.CandidateExecutionID == "" ||
		record.IncumbentExecutionID == record.CandidateExecutionID ||
		record.ObservedAt.IsZero() || record.LastSwitchAt.After(record.ObservedAt) || record.Reason == "" {
		return false, fmt.Errorf("Join adaptive decision record is incomplete")
	}
	if record.Comparison.BaselinePlanID != record.IncumbentPlanID ||
		record.Comparison.CandidatePlanID != record.CandidatePlanID ||
		record.Comparison.BaselineExecutionID != record.IncumbentExecutionID ||
		record.Comparison.CandidateExecutionID != record.CandidateExecutionID {
		return false, fmt.Errorf("Join adaptive decision comparison identities do not match record")
	}
	if record.Accepted != record.Switched ||
		(record.Switched && (!record.OutcomeDecision.AcceptCandidate || record.Comparison.Classification != "improvement")) {
		return false, fmt.Errorf("Join adaptive decision has inconsistent acceptance and switch flags")
	}
	if record.Switched && !record.LastSwitchAt.Equal(record.ObservedAt) {
		return false, fmt.Errorf("Join adaptive decision switch time must equal its observation time")
	}
	if !record.Switched && record.Sequence == 1 && !record.LastSwitchAt.IsZero() {
		return false, fmt.Errorf("initial Join adaptive decision cannot reference a prior switch")
	}
	if len(history) == 0 {
		return false, nil
	}
	latest := history[len(history)-1]
	if record.Sequence <= latest.Sequence {
		if index != nil {
			if previous, ok := index.recordAtSequence(record.Sequence); ok {
				if record == previous {
					return true, nil
				}
				return false, fmt.Errorf("Join adaptive decision sequence %d conflicts with stored record", record.Sequence)
			}
		} else {
			for _, previous := range history {
				if previous.Sequence == record.Sequence {
					if record == previous {
						return true, nil
					}
					return false, fmt.Errorf("Join adaptive decision sequence %d conflicts with stored record", record.Sequence)
				}
			}
		}
		return false, fmt.Errorf("Join adaptive decision sequence %d is older than retained repository history", record.Sequence)
	}
	if record.Sequence != latest.Sequence+1 {
		return false, fmt.Errorf("Join adaptive decision sequence %d is not the next sequence after %d", record.Sequence, latest.Sequence)
	}
	if record.ObservedAt.Before(latest.ObservedAt) {
		return false, fmt.Errorf("Join adaptive decision timestamp precedes stored history")
	}
	if record.Switched {
		if !record.LastSwitchAt.Equal(record.ObservedAt) {
			return false, fmt.Errorf("Join adaptive decision switch time must equal its observation time")
		}
	} else if !record.LastSwitchAt.Equal(latest.LastSwitchAt) {
		return false, fmt.Errorf("Join adaptive decision changed last-switch time without switching")
	}
	effectiveIncumbent := latest.IncumbentPlanID
	if latest.Switched {
		effectiveIncumbent = latest.CandidatePlanID
	}
	if record.IncumbentPlanID != effectiveIncumbent {
		return false, fmt.Errorf("Join adaptive decision does not use the stored incumbent plan")
	}
	key := joinAdaptiveDecisionCandidateKey{planID: record.CandidatePlanID, executionID: record.CandidateExecutionID}
	if index != nil {
		if index.hasCandidateExecution(key) {
			return false, fmt.Errorf("Join adaptive decision repeats candidate execution evidence")
		}
	} else {
		for _, previous := range history {
			if previous.CandidatePlanID == record.CandidatePlanID &&
				previous.CandidateExecutionID == record.CandidateExecutionID {
				return false, fmt.Errorf("Join adaptive decision repeats candidate execution evidence")
			}
		}
	}
	return false, nil
}

// validateAppend checks the record without changing the published index.
func (store *JoinAdaptiveDecisionStore) validateAppend(record JoinAdaptiveDecisionRecord) (bool, error) {
	if store == nil {
		return false, fmt.Errorf("Join adaptive decision store is nil")
	}
	store.mu.RLock()
	duplicate, err := validateJoinAdaptiveDecisionAppendIndexed(record, store.byWorkload[record.WorkloadID], store.workloadIndexes[record.WorkloadID])
	store.mu.RUnlock()
	return duplicate, err
}

// Append commits one ordered decision. An exact retry is idempotent;
// sequence gaps, stale writes, and conflicting retries fail.
func (store *JoinAdaptiveDecisionStore) Append(record JoinAdaptiveDecisionRecord) error {
	if store == nil {
		return fmt.Errorf("Join adaptive decision store is nil")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	history := store.byWorkload[record.WorkloadID]
	index := store.workloadIndexes[record.WorkloadID]
	if index == nil && len(history) > 0 {
		index = newJoinAdaptiveDecisionWorkloadIndex(history)
	}
	duplicate, err := validateJoinAdaptiveDecisionAppendIndexed(record, history, index)
	if err != nil {
		return err
	}
	if duplicate {
		return nil
	}
	if store.byWorkload == nil {
		store.byWorkload = make(map[string][]JoinAdaptiveDecisionRecord)
	}
	if store.workloadIndexes == nil {
		store.workloadIndexes = make(map[string]*joinAdaptiveDecisionWorkloadIndex)
	}
	if index == nil {
		index = newJoinAdaptiveDecisionWorkloadIndex(nil)
	}
	index.bySequence[record.Sequence] = record
	index.candidateExecutions[joinAdaptiveDecisionCandidateKey{
		planID: record.CandidatePlanID, executionID: record.CandidateExecutionID,
	}] = struct{}{}
	store.workloadIndexes[record.WorkloadID] = index
	store.byWorkload[record.WorkloadID] = append(history, record)
	return nil
}

// publishValidatedBatch publishes records that were already validated against a
// detached batch view and durably appended to the journal. It holds the store
// write lock once for the entire batch, pre-grows each touched history, and
// updates all workload indexes before releasing the lock.
func (store *JoinAdaptiveDecisionStore) publishValidatedBatch(records []JoinAdaptiveDecisionRecord) error {
	if store == nil {
		return fmt.Errorf("Join adaptive decision store is nil")
	}
	if len(records) == 0 {
		return nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.byWorkload == nil {
		store.byWorkload = make(map[string][]JoinAdaptiveDecisionRecord)
	}
	if store.workloadIndexes == nil {
		store.workloadIndexes = make(map[string]*joinAdaptiveDecisionWorkloadIndex)
	}
	counts := make(map[string]int)
	for _, record := range records {
		counts[record.WorkloadID]++
	}
	for workloadID, count := range counts {
		history := store.byWorkload[workloadID]
		if store.workloadIndexes[workloadID] == nil && len(history) > 0 {
			store.workloadIndexes[workloadID] = newJoinAdaptiveDecisionWorkloadIndex(history)
		}
		if cap(history)-len(history) < count {
			grown := make([]JoinAdaptiveDecisionRecord, len(history), len(history)+count)
			copy(grown, history)
			store.byWorkload[workloadID] = grown
		}
		if store.workloadIndexes[workloadID] == nil {
			store.workloadIndexes[workloadID] = newJoinAdaptiveDecisionWorkloadIndex(nil)
		}
	}
	for _, record := range records {
		index := store.workloadIndexes[record.WorkloadID]
		index.bySequence[record.Sequence] = record
		index.candidateExecutions[joinAdaptiveDecisionCandidateKey{
			planID: record.CandidatePlanID, executionID: record.CandidateExecutionID,
		}] = struct{}{}
		store.byWorkload[record.WorkloadID] = append(store.byWorkload[record.WorkloadID], record)
	}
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
