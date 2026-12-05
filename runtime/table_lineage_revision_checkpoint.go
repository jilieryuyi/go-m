package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var ErrTableLineageRevisionCheckpointTransition = errors.New("invalid lineage revision checkpoint state transition")

// TableLineageRevisionCheckpointState describes the durable lifecycle phase
// recorded for one revision.
type TableLineageRevisionCheckpointState string

const (
	TableLineageRevisionCheckpointRunning   TableLineageRevisionCheckpointState = "running"
	TableLineageRevisionCheckpointPrepared  TableLineageRevisionCheckpointState = "prepared"
	TableLineageRevisionCheckpointCommitted TableLineageRevisionCheckpointState = "committed"
	TableLineageRevisionCheckpointCancelled TableLineageRevisionCheckpointState = "cancelled"
)

// TableLineageRevisionCheckpoint is a stable snapshot of revision identity
// and lifecycle state. Metadata is caller-owned, opaque, and copied by stores.
type TableLineageRevisionCheckpoint struct {
	ExecutionContext string
	Generation       uint64
	State            TableLineageRevisionCheckpointState
	Metadata         map[string]string
}

// TableLineageRevisionCheckpointStore persists revision checkpoints.
// Save must replace a checkpoint with the same execution-context/generation
// identity atomically. Load returns an independent snapshot.
type TableLineageRevisionCheckpointStore interface {
	Save(checkpoint TableLineageRevisionCheckpoint) error
	Load(executionContext string, generation uint64) (TableLineageRevisionCheckpoint, bool, error)
	Delete(executionContext string, generation uint64) (bool, error)
}

// MemoryTableLineageRevisionCheckpointStore is a concurrency-safe in-memory
// checkpoint store intended for tests and process-local execution.
type MemoryTableLineageRevisionCheckpointStore struct {
	mu          sync.RWMutex
	checkpoints map[string]TableLineageRevisionCheckpoint
}

// NewMemoryTableLineageRevisionCheckpointStore creates an empty checkpoint store.
func NewMemoryTableLineageRevisionCheckpointStore() *MemoryTableLineageRevisionCheckpointStore {
	return &MemoryTableLineageRevisionCheckpointStore{
		checkpoints: make(map[string]TableLineageRevisionCheckpoint),
	}
}

// Save atomically stores a validated checkpoint and copies its metadata.
func (s *MemoryTableLineageRevisionCheckpointStore) Save(checkpoint TableLineageRevisionCheckpoint) error {
	if s == nil {
		return fmt.Errorf("revision checkpoint store must not be nil")
	}
	if err := validateTableLineageRevisionCheckpoint(checkpoint); err != nil {
		return err
	}
	copy := cloneTableLineageRevisionCheckpoint(checkpoint)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checkpoints == nil {
		s.checkpoints = make(map[string]TableLineageRevisionCheckpoint)
	}
	key := tableLineageRevisionCheckpointKey(checkpoint.ExecutionContext, checkpoint.Generation)
	if previous, exists := s.checkpoints[key]; exists && !validTableLineageRevisionCheckpointTransition(previous.State, checkpoint.State) {
		return fmt.Errorf("%w: %s -> %s", ErrTableLineageRevisionCheckpointTransition, previous.State, checkpoint.State)
	}
	s.checkpoints[key] = copy
	return nil
}

// Load returns a detached checkpoint snapshot.
func (s *MemoryTableLineageRevisionCheckpointStore) Load(executionContext string, generation uint64) (TableLineageRevisionCheckpoint, bool, error) {
	if s == nil {
		return TableLineageRevisionCheckpoint{}, false, fmt.Errorf("revision checkpoint store must not be nil")
	}
	if executionContext == "" || generation == 0 {
		return TableLineageRevisionCheckpoint{}, false, fmt.Errorf("execution context and non-zero generation are required")
	}
	s.mu.RLock()
	checkpoint, ok := s.checkpoints[tableLineageRevisionCheckpointKey(executionContext, generation)]
	s.mu.RUnlock()
	if !ok {
		return TableLineageRevisionCheckpoint{}, false, nil
	}
	return cloneTableLineageRevisionCheckpoint(checkpoint), true, nil
}

// Delete removes one checkpoint without affecting other generations.
func (s *MemoryTableLineageRevisionCheckpointStore) Delete(executionContext string, generation uint64) (bool, error) {
	if s == nil {
		return false, fmt.Errorf("revision checkpoint store must not be nil")
	}
	if executionContext == "" || generation == 0 {
		return false, fmt.Errorf("execution context and non-zero generation are required")
	}
	key := tableLineageRevisionCheckpointKey(executionContext, generation)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.checkpoints[key]; !ok {
		return false, nil
	}
	delete(s.checkpoints, key)
	return true, nil
}

// List returns all checkpoints in deterministic identity order.
func (s *MemoryTableLineageRevisionCheckpointStore) List() ([]TableLineageRevisionCheckpoint, error) {
	if s == nil {
		return nil, fmt.Errorf("revision checkpoint store must not be nil")
	}
	s.mu.RLock()
	result := make([]TableLineageRevisionCheckpoint, 0, len(s.checkpoints))
	for _, checkpoint := range s.checkpoints {
		result = append(result, cloneTableLineageRevisionCheckpoint(checkpoint))
	}
	s.mu.RUnlock()
	sort.Slice(result, func(i, j int) bool {
		if result[i].ExecutionContext != result[j].ExecutionContext {
			return result[i].ExecutionContext < result[j].ExecutionContext
		}
		return result[i].Generation < result[j].Generation
	})
	return result, nil
}

func validateTableLineageRevisionCheckpoint(checkpoint TableLineageRevisionCheckpoint) error {
	if checkpoint.ExecutionContext == "" || checkpoint.Generation == 0 {
		return fmt.Errorf("execution context and non-zero generation are required")
	}
	switch checkpoint.State {
	case TableLineageRevisionCheckpointRunning, TableLineageRevisionCheckpointPrepared,
		TableLineageRevisionCheckpointCommitted, TableLineageRevisionCheckpointCancelled:
	default:
		return fmt.Errorf("invalid revision checkpoint state %q", checkpoint.State)
	}
	for key := range checkpoint.Metadata {
		if key == "" {
			return fmt.Errorf("revision checkpoint metadata key must not be empty")
		}
	}
	return nil
}

func cloneTableLineageRevisionCheckpoint(checkpoint TableLineageRevisionCheckpoint) TableLineageRevisionCheckpoint {
	clone := checkpoint
	if checkpoint.Metadata != nil {
		clone.Metadata = make(map[string]string, len(checkpoint.Metadata))
		for key, value := range checkpoint.Metadata {
			clone.Metadata[key] = value
		}
	}
	return clone
}

func tableLineageRevisionCheckpointKey(executionContext string, generation uint64) string {
	return fmt.Sprintf("%d:%s:%d", len(executionContext), executionContext, generation)
}

// Checkpoint returns a detached checkpoint snapshot for this revision.
func (r *TableLineageRevision) Checkpoint(state TableLineageRevisionCheckpointState, metadata map[string]string) (TableLineageRevisionCheckpoint, error) {
	if r == nil {
		return TableLineageRevisionCheckpoint{}, fmt.Errorf("lineage revision must not be nil")
	}
	checkpoint := TableLineageRevisionCheckpoint{
		ExecutionContext: r.executionContext,
		Generation:       r.generation,
		State:            state,
		Metadata:         metadata,
	}
	if err := validateTableLineageRevisionCheckpoint(checkpoint); err != nil {
		return TableLineageRevisionCheckpoint{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed && state != r.terminalState {
		return TableLineageRevisionCheckpoint{}, ErrTableLineageRevisionClosed
	}
	if err := r.ctx.Err(); err != nil && state != TableLineageRevisionCheckpointCancelled && !(r.closed && state == r.terminalState) {
		return TableLineageRevisionCheckpoint{}, err
	}
	return cloneTableLineageRevisionCheckpoint(checkpoint), nil
}

// SaveCheckpoint snapshots this revision and persists it through the supplied
// store. The store operation is outside cache commit semantics: applications
// that need crash durability must coordinate checkpoint writes with their
// external transaction or use an idempotent commit protocol.
func (r *TableLineageRevision) SaveCheckpoint(store TableLineageRevisionCheckpointStore, state TableLineageRevisionCheckpointState, metadata map[string]string) error {
	if store == nil {
		return fmt.Errorf("revision checkpoint store must not be nil")
	}
	if r == nil {
		return fmt.Errorf("lineage revision must not be nil")
	}
	checkpoint := TableLineageRevisionCheckpoint{
		ExecutionContext: r.executionContext,
		Generation:       r.generation,
		State:            state,
		Metadata:         metadata,
	}
	if err := validateTableLineageRevisionCheckpoint(checkpoint); err != nil {
		return err
	}
	// Hold the revision lock through persistence so an explicit Cancel,
	// Finish, or Commit cannot overtake this checkpoint write.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed && state != r.terminalState {
		return ErrTableLineageRevisionClosed
	}
	if err := r.ctx.Err(); err != nil && state != TableLineageRevisionCheckpointCancelled && !(r.closed && state == r.terminalState) {
		return err
	}
	return store.Save(cloneTableLineageRevisionCheckpoint(checkpoint))
}


// validTableLineageRevisionCheckpointTransition permits idempotent updates,
// forward progress, and cancellation before commit. Terminal states cannot
// transition to a different state.
func validTableLineageRevisionCheckpointTransition(previous, next TableLineageRevisionCheckpointState) bool {
	if previous == next {
		return true
	}
	switch previous {
	case TableLineageRevisionCheckpointRunning:
		return next == TableLineageRevisionCheckpointPrepared || next == TableLineageRevisionCheckpointCommitted || next == TableLineageRevisionCheckpointCancelled
	case TableLineageRevisionCheckpointPrepared:
		return next == TableLineageRevisionCheckpointCommitted || next == TableLineageRevisionCheckpointCancelled
	default:
		return false
	}
}


// ResumeCheckpoint loads a checkpoint and asks the coordinator to adopt its
// generation. A missing checkpoint is reported as a normal lookup miss; stale
// and terminal checkpoints are rejected by Resume.
func (c *TableLineageRevisionCoordinator) ResumeCheckpoint(parent context.Context, store TableLineageRevisionCheckpointStore, executionContext string, generation uint64) (*TableLineageRevision, bool, error) {
	if store == nil {
		return nil, false, fmt.Errorf("revision checkpoint store must not be nil")
	}
	checkpoint, ok, err := store.Load(executionContext, generation)
	if err != nil || !ok {
		return nil, ok, err
	}
	revision, err := c.Resume(parent, checkpoint)
	if err != nil {
		return nil, true, err
	}
	return revision, true, nil
}
