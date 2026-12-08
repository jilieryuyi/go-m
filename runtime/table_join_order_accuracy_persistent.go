package runtime

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrJoinOrderAccuracySnapshotNotFound identifies an absent persisted snapshot.
// Custom stores should wrap this sentinel when Load cannot find prior state.
var ErrJoinOrderAccuracySnapshotNotFound = errors.New("Join accuracy snapshot not found")

// PersistentJoinOrderAccuracyTracker serializes observations with periodic
// persistence. A failed save never rolls back an accepted in-memory observation;
// the pending count remains dirty until a later Flush succeeds.
type PersistentJoinOrderAccuracyTracker struct {
	mu sync.Mutex
	tracker *JoinOrderAccuracyTracker
	store JoinOrderAccuracyStore
	saveEvery int
	pending int
	closed bool
	releaseLock func() error
}

// OpenPersistentJoinOrderAccuracyTracker restores existing state, or creates a
// fresh bounded tracker only when the store explicitly reports not-found.
func OpenPersistentJoinOrderAccuracyTracker(store JoinOrderAccuracyStore, maxSamples, saveEvery int) (*PersistentJoinOrderAccuracyTracker, error) {
	if store == nil {
		return nil, fmt.Errorf("persistent Join accuracy tracker requires a store")
	}
	if saveEvery <= 0 {
		return nil, fmt.Errorf("persistent Join accuracy tracker save interval must be positive")
	}
	var releaseLock func() error
	if locker, ok := store.(JoinOrderAccuracyLifecycleLocker); ok {
		var lockErr error
		releaseLock, lockErr = locker.AcquireLifecycleLock()
		if lockErr != nil {
			return nil, lockErr
		}
		if releaseLock == nil {
			return nil, fmt.Errorf("Join accuracy lifecycle locker returned a nil release function")
		}
	}
	tracker, err := LoadJoinOrderAccuracyTracker(store)
	if err != nil {
		if !errors.Is(err, ErrJoinOrderAccuracySnapshotNotFound) {
			if releaseLock != nil {
				if releaseErr := releaseLock(); releaseErr != nil {
					err = errors.Join(err, fmt.Errorf("release Join accuracy lifecycle lock: %w", releaseErr))
				}
			}
			return nil, err
		}
		tracker, err = NewJoinOrderAccuracyTracker(maxSamples)
		if err != nil {
			if releaseLock != nil {
				if releaseErr := releaseLock(); releaseErr != nil {
					err = errors.Join(err, fmt.Errorf("release Join accuracy lifecycle lock: %w", releaseErr))
				}
			}
			return nil, err
		}
	}
	return &PersistentJoinOrderAccuracyTracker{tracker: tracker, store: store, saveEvery: saveEvery, releaseLock: releaseLock}, nil
}

// Observe adds one explicit execution observation and saves after saveEvery
// accepted observations.
func (persistent *PersistentJoinOrderAccuracyTracker) Observe(expectedPlanID string, relations []JoinOrderRelation, predicates []JoinOrderPredicate, plan JoinOrderPlan, feedback JoinExecutionFeedback) error {
	if persistent == nil {
		return fmt.Errorf("persistent Join accuracy tracker is nil")
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	if persistent.closed {
		return fmt.Errorf("persistent Join accuracy tracker is closed")
	}
	if err := persistent.tracker.Observe(expectedPlanID, relations, predicates, plan, feedback); err != nil {
		return err
	}
	persistent.pending++
	if persistent.pending >= persistent.saveEvery {
		return persistent.flushLocked()
	}
	return nil
}

// ObserveStats ingests a completed, plan-attributed execution statistics snapshot.
func (persistent *PersistentJoinOrderAccuracyTracker) ObserveStats(expectedPlanID string, relations []JoinOrderRelation, predicates []JoinOrderPredicate, plan JoinOrderPlan, snapshot TableExecutionStatsSnapshot, observedAt time.Time) error {
	if persistent == nil {
		return fmt.Errorf("persistent Join accuracy tracker is nil")
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	if persistent.closed {
		return fmt.Errorf("persistent Join accuracy tracker is closed")
	}
	if err := persistent.tracker.ObserveStats(expectedPlanID, relations, predicates, plan, snapshot, observedAt); err != nil {
		return err
	}
	persistent.pending++
	if persistent.pending >= persistent.saveEvery {
		return persistent.flushLocked()
	}
	return nil
}

// Flush persists the complete latest tracker state, if there are unsaved observations.
func (persistent *PersistentJoinOrderAccuracyTracker) Flush() error {
	if persistent == nil {
		return fmt.Errorf("persistent Join accuracy tracker is nil")
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	if persistent.closed {
		return fmt.Errorf("persistent Join accuracy tracker is closed")
	}
	return persistent.flushLocked()
}

func (persistent *PersistentJoinOrderAccuracyTracker) flushLocked() error {
	if persistent.pending == 0 {
		return nil
	}
	if err := SaveJoinOrderAccuracyTracker(persistent.store, persistent.tracker); err != nil {
		return fmt.Errorf("Join accuracy observation committed in memory but not persisted: %w", err)
	}
	persistent.pending = 0
	return nil
}

// Close performs a final flush and then rejects further observations. A failed
// flush leaves the service open so the caller can retry.
func (persistent *PersistentJoinOrderAccuracyTracker) Close() error {
	if persistent == nil {
		return fmt.Errorf("persistent Join accuracy tracker is nil")
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	if persistent.closed {
		return nil
	}
	if err := persistent.flushLocked(); err != nil {
		return err
	}
	if persistent.releaseLock != nil {
		if err := persistent.releaseLock(); err != nil {
			return fmt.Errorf("release Join accuracy lifecycle lock: %w", err)
		}
		persistent.releaseLock = nil
	}
	persistent.closed = true
	return nil
}

// Snapshot returns detached summaries of the current in-memory accuracy data.
func (persistent *PersistentJoinOrderAccuracyTracker) Snapshot() map[string]JoinOrderStageAccuracy {
	if persistent == nil {
		return nil
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	return persistent.tracker.Snapshot()
}

// OptimizeInnerJoinOrder uses current accuracy evidence with existing freshness
// and baseline-regression safeguards.
func (persistent *PersistentJoinOrderAccuracyTracker) OptimizeInnerJoinOrder(relations []JoinOrderRelation, predicates []JoinOrderPredicate, feedback []JoinOrderStageFeedback, freshness JoinOrderStageFeedbackPolicy, policy JoinOrderAdaptiveFeedbackPolicy) (JoinOrderPlan, error) {
	if persistent == nil {
		return JoinOrderPlan{}, fmt.Errorf("persistent Join accuracy tracker is nil")
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	if persistent.closed {
		return JoinOrderPlan{}, fmt.Errorf("persistent Join accuracy tracker is closed")
	}
	return OptimizeInnerJoinOrderWithAccuracyTracker(relations, predicates, feedback, persistent.tracker, freshness, policy)
}

// PendingObservations reports accepted observations since the last successful save.
func (persistent *PersistentJoinOrderAccuracyTracker) PendingObservations() int {
	if persistent == nil {
		return 0
	}
	persistent.mu.Lock()
	defer persistent.mu.Unlock()
	return persistent.pending
}
