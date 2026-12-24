package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// TableIncrementalExecutionCheckpoint is one atomic persistence unit joining
// the scheduler snapshot with the exact lineage revision that owns its writes.
var ErrTableIncrementalExecutionCheckpointConflict = errors.New("incremental execution checkpoint identity or lifecycle conflict")

type TableIncrementalExecutionCheckpoint struct {
	// Version is a monotonically increasing store-assigned version. Zero means
	// the checkpoint has not yet been persisted.
	Version  uint64
	Run      TableIncrementalExecutionRunSnapshot
	Revision TableLineageRevisionCheckpoint
}

// TableIncrementalExecutionCheckpointStore persists a run and its revision
// identity together. Save must be atomic for a RunID.
type TableIncrementalExecutionCheckpointStore interface {
	SaveCheckpoint(TableIncrementalExecutionCheckpoint) error
	LoadCheckpoint(runID string) (TableIncrementalExecutionCheckpoint, bool, error)
}

// TableIncrementalExecutionCheckpointCASStore adds optimistic concurrency
// control to a combined checkpoint store.
type TableIncrementalExecutionCheckpointCASStore interface {
	TableIncrementalExecutionCheckpointStore
	CompareAndSwapCheckpoint(checkpoint TableIncrementalExecutionCheckpoint, expectedVersion uint64) error
}

// MemoryTableIncrementalExecutionCheckpointStore is a process-local reference
// implementation of the combined checkpoint contract.
type MemoryTableIncrementalExecutionCheckpointStore struct {
	mu sync.RWMutex
	items map[string]TableIncrementalExecutionCheckpoint
}

func NewMemoryTableIncrementalExecutionCheckpointStore() *MemoryTableIncrementalExecutionCheckpointStore {
	return &MemoryTableIncrementalExecutionCheckpointStore{items: make(map[string]TableIncrementalExecutionCheckpoint)}
}

func (s *MemoryTableIncrementalExecutionCheckpointStore) SaveCheckpoint(checkpoint TableIncrementalExecutionCheckpoint) error {
	if s == nil {
		return fmt.Errorf("incremental execution checkpoint store must not be nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = make(map[string]TableIncrementalExecutionCheckpoint)
	}
	return s.saveCheckpointLocked(checkpoint)
}

// CompareAndSwapCheckpoint persists a checkpoint only when its current store
// version equals expectedVersion. Pass zero to create a new RunID. The stored
// version is incremented atomically and can be read through LoadCheckpoint.
func (s *MemoryTableIncrementalExecutionCheckpointStore) CompareAndSwapCheckpoint(checkpoint TableIncrementalExecutionCheckpoint, expectedVersion uint64) error {
	if s == nil {
		return fmt.Errorf("incremental execution checkpoint store must not be nil")
	}
	if checkpoint.Run.RunID == "" {
		return fmt.Errorf("incremental execution checkpoint run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = make(map[string]TableIncrementalExecutionCheckpoint)
	}
	previous, exists := s.items[checkpoint.Run.RunID]
	actualVersion := uint64(0)
	if exists {
		actualVersion = previous.Version
	}
	if actualVersion != expectedVersion {
		return fmt.Errorf("%w: checkpoint version is %d, expected %d", ErrTableIncrementalExecutionCheckpointConflict, actualVersion, expectedVersion)
	}
	return s.saveCheckpointLocked(checkpoint)
}

func (s *MemoryTableIncrementalExecutionCheckpointStore) saveCheckpointLocked(checkpoint TableIncrementalExecutionCheckpoint) error {
	if s == nil {
		return fmt.Errorf("incremental execution checkpoint store must not be nil")
	}
	if checkpoint.Run.RunID == "" {
		return fmt.Errorf("incremental execution checkpoint run ID must not be empty")
	}
	if err := validateIncrementalRunSnapshot(checkpoint.Run); err != nil {
		return err
	}
	// Fence attempts to rebind an already-persisted RunID before validating
	// the incoming run/revision pair. Otherwise a modified revision identity
	// is reported as an internal pair mismatch instead of the stable conflict
	// sentinel promised by the checkpoint-store contract.
	if previous, exists := s.items[checkpoint.Run.RunID]; exists {
		if previous.Run.ScheduleFingerprint != checkpoint.Run.ScheduleFingerprint ||
			previous.Run.BeforeVersionID != checkpoint.Run.BeforeVersionID ||
			previous.Run.AfterVersionID != checkpoint.Run.AfterVersionID ||
			previous.Revision.ExecutionContext != checkpoint.Revision.ExecutionContext ||
			previous.Revision.Generation != checkpoint.Revision.Generation {
			return ErrTableIncrementalExecutionCheckpointConflict
		}
	}
	if checkpoint.Run.RevisionExecutionContext != checkpoint.Revision.ExecutionContext ||
		checkpoint.Run.RevisionGeneration != checkpoint.Revision.Generation {
		return fmt.Errorf("run and revision checkpoint identities do not match")
	}
	if err := validateTableLineageRevisionCheckpoint(checkpoint.Revision); err != nil {
		return err
	}
	switch checkpoint.Revision.State {
	case TableLineageRevisionCheckpointCommitted:
		if checkpoint.Run.State != TableIncrementalRunSucceeded {
			return fmt.Errorf("committed revision requires a succeeded execution run")
		}
	case TableLineageRevisionCheckpointCancelled:
		if checkpoint.Run.State != TableIncrementalRunCancelled && checkpoint.Run.State != TableIncrementalRunFailed {
			return fmt.Errorf("cancelled revision requires a cancelled or failed execution run")
		}
	default:
		if checkpoint.Run.State == TableIncrementalRunCancelled || checkpoint.Run.State == TableIncrementalRunFailed {
			return fmt.Errorf("non-terminal revision checkpoint cannot accompany a terminal unsuccessful run")
		}
	}
	copy := cloneTableIncrementalExecutionCheckpoint(checkpoint)

	if previous, exists := s.items[checkpoint.Run.RunID]; exists {
		if !validTableLineageRevisionCheckpointTransition(previous.Revision.State, checkpoint.Revision.State) {
			return fmt.Errorf("%w: revision state %s -> %s", ErrTableIncrementalExecutionCheckpointConflict, previous.Revision.State, checkpoint.Revision.State)
		}
		if previous.Run.State == TableIncrementalRunSucceeded && checkpoint.Run.State != TableIncrementalRunSucceeded ||
			previous.Run.State == TableIncrementalRunFailed && checkpoint.Run.State != TableIncrementalRunFailed ||
			previous.Run.State == TableIncrementalRunCancelled && checkpoint.Run.State != TableIncrementalRunCancelled {
			return fmt.Errorf("%w: terminal run state %s cannot be reopened as %s", ErrTableIncrementalExecutionCheckpointConflict, previous.Run.State, checkpoint.Run.State)
		}
	}
	if previous, exists := s.items[checkpoint.Run.RunID]; exists {
		if previous.Version == ^uint64(0) {
			return fmt.Errorf("incremental execution checkpoint version exhausted")
		}
		copy.Version = previous.Version + 1
	} else {
		copy.Version = 1
	}
	s.items[checkpoint.Run.RunID] = copy
	return nil

}
func (s *MemoryTableIncrementalExecutionCheckpointStore) LoadCheckpoint(runID string) (TableIncrementalExecutionCheckpoint, bool, error) {
	if s == nil {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("incremental execution checkpoint store must not be nil")
	}
	if runID == "" {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("run ID must not be empty")
	}
	s.mu.RLock()
	checkpoint, ok := s.items[runID]
	s.mu.RUnlock()
	if !ok {
		return TableIncrementalExecutionCheckpoint{}, false, nil
	}
	return cloneTableIncrementalExecutionCheckpoint(checkpoint), true, nil
}

func cloneTableIncrementalExecutionCheckpoint(in TableIncrementalExecutionCheckpoint) TableIncrementalExecutionCheckpoint {
	return TableIncrementalExecutionCheckpoint{
		Version: in.Version,
		Run: cloneIncrementalRunSnapshot(in.Run),
		Revision: cloneTableLineageRevisionCheckpoint(in.Revision),
	}
}

// BindRevision attaches one live revision to this run. The identity is copied
// into the run snapshot so ordinary run persistence cannot lose the generation.
func (r *TableIncrementalExecutionRun) BindRevision(revision *TableLineageRevision) error {
	if r == nil || revision == nil {
		return fmt.Errorf("execution run and lineage revision are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if revision.ExecutionContext() == "" || revision.Generation() == 0 {
		return fmt.Errorf("lineage revision has invalid identity")
	}
	if err := revision.Context().Err(); err != nil {
		return err
	}
	if r.revision != nil {
		if r.revision == revision {
			return nil
		}
		return fmt.Errorf("execution run is already bound to a lineage revision")
	}
	if r.snapshot.RevisionExecutionContext != "" &&
		(r.snapshot.RevisionExecutionContext != revision.ExecutionContext() ||
			r.snapshot.RevisionGeneration != revision.Generation()) {
		return fmt.Errorf("lineage revision does not match restored run identity")
	}
	r.revision = revision
	r.snapshot.RevisionExecutionContext = revision.ExecutionContext()
	r.snapshot.RevisionGeneration = revision.Generation()
	r.snapshot.UpdatedAt = time.Now().UTC()
	return nil
}

// BoundRevision returns the current in-process revision binding, if any.
func (r *TableIncrementalExecutionRun) BoundRevision() (*TableLineageRevision, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.revision, r.revision != nil
}

// CancelWithRevision cancels the scheduler first, then fences all subsequent
// cache writes through the bound revision. A late worker completion is rejected
// by the scheduler's existing terminal-state check.
func (r *TableIncrementalExecutionRun) CancelWithRevision() error {
	if r == nil {
		return fmt.Errorf("execution run is nil")
	}
	if err := r.Cancel(); err != nil {
		return err
	}
	r.mu.Lock()
	revision := r.revision
	r.mu.Unlock()
	if revision != nil {
		revision.Cancel()
	}
	return nil
}

// AbortRevision releases a failed run's revision without publishing results.
// The scheduler must already be in its failed terminal state.
func (r *TableIncrementalExecutionRun) AbortRevision() error {
	if r == nil {
		return fmt.Errorf("execution run is nil")
	}
	r.mu.Lock()
	if r.snapshot.State != TableIncrementalRunFailed {
		state := r.snapshot.State
		r.mu.Unlock()
		return fmt.Errorf("execution run must be failed before aborting its revision; state is %q", state)
	}
	revision := r.revision
	r.mu.Unlock()
	if revision == nil {
		return fmt.Errorf("execution run has no bound lineage revision")
	}
	revision.Cancel()
	return nil
}

// CommitRevision is the only successful completion path that publishes this
// run's cache batch. It requires every scheduled task to have succeeded and
// delegates the generation-fenced publish/invalidate transaction to Revision.
func (r *TableIncrementalExecutionRun) CommitRevision(entries []TableLineageCacheEntry, obsoleteKeys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(obsoleteKeys)}
	if r == nil {
		return result, fmt.Errorf("execution run is nil")
	}
	r.mu.Lock()
	if r.snapshot.State != TableIncrementalRunSucceeded {
		state := r.snapshot.State
		r.mu.Unlock()
		return result, fmt.Errorf("execution run must be succeeded before revision commit; state is %q", state)
	}
	revision := r.revision
	if revision == nil ||
		r.snapshot.RevisionExecutionContext != revision.ExecutionContext() ||
		r.snapshot.RevisionGeneration != revision.Generation() {
		r.mu.Unlock()
		return result, fmt.Errorf("execution run has no matching lineage revision binding")
	}
	r.mu.Unlock()
	return revision.Commit(entries, obsoleteKeys, reason)
}

// CheckpointWithRevision writes scheduler and revision state as one checkpoint
// object. The store must implement atomic SaveCheckpoint; using separate stores
// cannot provide cross-store crash atomicity.
func (r *TableIncrementalExecutionRun) CheckpointWithRevision(store TableIncrementalExecutionCheckpointStore, state TableLineageRevisionCheckpointState, metadata map[string]string) error {
	if r == nil || store == nil {
		return fmt.Errorf("execution run and combined checkpoint store are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	revision := r.revision
	if revision == nil ||
		r.snapshot.RevisionExecutionContext != revision.ExecutionContext() ||
		r.snapshot.RevisionGeneration != revision.Generation() {
		return fmt.Errorf("execution run has no matching lineage revision binding")
	}
	revisionCheckpoint, err := revision.Checkpoint(state, metadata)
	if err != nil {
		return err
	}
	checkpoint := TableIncrementalExecutionCheckpoint{
		Run: cloneIncrementalRunSnapshot(r.snapshot),
		Revision: revisionCheckpoint,
	}
	return store.SaveCheckpoint(checkpoint)
}

// CheckpointWithRevisionCAS persists scheduler and lineage state using an
// expected store version. This is the preferred path when multiple executors
// may checkpoint the same RunID.
func (r *TableIncrementalExecutionRun) CheckpointWithRevisionCAS(
	store TableIncrementalExecutionCheckpointCASStore,
	expectedVersion uint64,
	state TableLineageRevisionCheckpointState,
	metadata map[string]string,
) error {
	if r == nil || store == nil {
		return fmt.Errorf("execution run and CAS checkpoint store are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	revision := r.revision
	if revision == nil ||
		r.snapshot.RevisionExecutionContext != revision.ExecutionContext() ||
		r.snapshot.RevisionGeneration != revision.Generation() {
		return fmt.Errorf("execution run has no matching lineage revision binding")
	}
	revisionCheckpoint, err := revision.Checkpoint(state, metadata)
	if err != nil {
		return err
	}
	if r.checkpointVersion != expectedVersion {
		return fmt.Errorf("%w: run checkpoint version is %d, caller expected %d", ErrTableIncrementalExecutionCheckpointConflict, r.checkpointVersion, expectedVersion)
	}
	if expectedVersion == ^uint64(0) {
		return fmt.Errorf("incremental execution checkpoint version exhausted")
	}
	checkpoint := TableIncrementalExecutionCheckpoint{
		Run: cloneIncrementalRunSnapshot(r.snapshot),
		Revision: revisionCheckpoint,
	}
	if err := store.CompareAndSwapCheckpoint(checkpoint, expectedVersion); err != nil {
		return err
	}
	r.checkpointVersion = expectedVersion + 1
	return nil
}

// CheckpointVersion returns the last store version successfully observed by
// or written through this run instance. A newly created run starts at zero.
func (r *TableIncrementalExecutionRun) CheckpointVersion() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.checkpointVersion
}

// RestoreTableIncrementalExecutionRunWithRevision validates the scheduler
// snapshot first, then adopts the exact cache generation from the revision
// checkpoint. It never allocates a replacement generation during recovery.
func RestoreTableIncrementalExecutionRunWithRevision(
	parent context.Context,
	checkpoint TableIncrementalExecutionCheckpoint,
	schedule TableIncrementalExecutionSchedule,
	coordinator *TableLineageRevisionCoordinator,
	options TableIncrementalExecutionRecoveryOptions,
) (*TableIncrementalExecutionRun, error) {
	if checkpoint.Run.RevisionExecutionContext == "" || checkpoint.Run.RevisionGeneration == 0 {
		return nil, fmt.Errorf("run checkpoint has no lineage revision identity")
	}
	if checkpoint.Run.RevisionExecutionContext != checkpoint.Revision.ExecutionContext ||
		checkpoint.Run.RevisionGeneration != checkpoint.Revision.Generation {
		return nil, fmt.Errorf("run and revision checkpoint identities do not match")
	}
	runSnapshot := cloneIncrementalRunSnapshot(checkpoint.Run)
	// The public legacy restore path deliberately rejects revision-bound snapshots.
	// Identity has already been checked above; BindRevision restores it below.
	runSnapshot.RevisionExecutionContext = ""
	runSnapshot.RevisionGeneration = 0
	run, err := RestoreTableIncrementalExecutionRun(runSnapshot, schedule, options)
	if err != nil {
		return nil, err
	}
	revision, err := coordinator.Resume(parent, checkpoint.Revision)
	if err != nil {
		return nil, err
	}
	if err := run.BindRevision(revision); err != nil {
		revision.Cancel()
		return nil, err
	}
	run.mu.Lock()
	run.checkpointVersion = checkpoint.Version
	run.mu.Unlock()
	return run, nil
}

// RestoreTableIncrementalExecutionRunFromStore loads a combined checkpoint and
// returns found=false for an ordinary missing-run lookup.
func RestoreTableIncrementalExecutionRunFromStore(
	parent context.Context,
	store TableIncrementalExecutionCheckpointStore,
	runID string,
	schedule TableIncrementalExecutionSchedule,
	coordinator *TableLineageRevisionCoordinator,
	options TableIncrementalExecutionRecoveryOptions,
) (*TableIncrementalExecutionRun, bool, error) {
	if store == nil {
		return nil, false, fmt.Errorf("incremental execution checkpoint store must not be nil")
	}
	checkpoint, found, err := store.LoadCheckpoint(runID)
	if err != nil || !found {
		return nil, found, err
	}
	run, err := RestoreTableIncrementalExecutionRunWithRevision(parent, checkpoint, schedule, coordinator, options)
	if err != nil {
		return nil, true, err
	}
	return run, true, nil
}
