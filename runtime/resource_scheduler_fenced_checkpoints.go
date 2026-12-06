package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ResourceRecoveryTaskEventFencedCheckpointStore atomically validates a
// consumer lease and advances its checkpoint in one storage transaction.
type ResourceRecoveryTaskEventFencedCheckpointStore interface {
	SaveFenced(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, checkpoint ResourceRecoveryTaskEventCheckpoint) error
}

// MemoryResourceRecoveryTaskEventConsumerStateStore stores leases and
// checkpoints under one mutex, providing an atomic in-process fencing boundary.
// It implements both the lease and checkpoint store contracts.
type MemoryResourceRecoveryTaskEventConsumerStateStore struct {
	mu sync.Mutex
	leases map[string]ResourceRecoveryTaskEventConsumerLease
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

func NewMemoryResourceRecoveryTaskEventConsumerStateStore() *MemoryResourceRecoveryTaskEventConsumerStateStore {
	return &MemoryResourceRecoveryTaskEventConsumerStateStore{
		leases: make(map[string]ResourceRecoveryTaskEventConsumerLease),
		checkpoints: make(map[string]ResourceRecoveryTaskEventCheckpoint),
	}
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer state store") }
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	now := time.Now()
	current, exists := s.leases[groupID]
	if exists && current.ExpiresAt.After(now) {
		if current.ConsumerID != consumerID {
			return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%w: group %q owned by %q", ErrResourceRecoveryConsumerLeaseHeld, groupID, current.ConsumerID)
		}
		current.ExpiresAt = now.Add(ttl)
		current.UpdatedAt = now
		s.leases[groupID] = current
		return current, nil
	}
	generation := uint64(1)
	if exists {
		generation = current.Generation + 1
		if generation == 0 { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow") }
	}
	lease := ResourceRecoveryTaskEventConsumerLease{GroupID: groupID, ConsumerID: consumerID, Generation: generation, ExpiresAt: now.Add(ttl), UpdatedAt: now}
	s.leases[groupID] = lease
	return lease, nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) Renew(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer state store") }
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
	}
	now := time.Now()
	current.ExpiresAt = now.Add(ttl)
	current.UpdatedAt = now
	s.leases[lease.GroupID] = current
	return current, nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) Release(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil consumer lease context") }
	if err := ctx.Err(); err != nil { return err }
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 { return fmt.Errorf("invalid consumer lease identity") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation { return ErrResourceRecoveryConsumerLeaseLost }
	current.ExpiresAt = time.Time{}
	current.UpdatedAt = time.Now()
	s.leases[lease.GroupID] = current
	return nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil consumer state store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, ok := s.checkpoints[consumerID]
	return checkpoint, ok, nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(ctx, checkpoint)
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) SaveFenced(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 { return fmt.Errorf("invalid consumer lease identity") }
	if checkpoint.ConsumerID == "" || checkpoint.ConsumerID != lease.ConsumerID {
		return fmt.Errorf("checkpoint consumer %q does not match lease consumer %q", checkpoint.ConsumerID, lease.ConsumerID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	return s.saveLocked(ctx, checkpoint)
}

func (s *MemoryResourceRecoveryTaskEventConsumerStateStore) saveLocked(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if err := ctx.Err(); err != nil { return err }
	if s.checkpoints == nil { s.checkpoints = make(map[string]ResourceRecoveryTaskEventCheckpoint) }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence {
		return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence)
	}
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	s.checkpoints[checkpoint.ConsumerID] = checkpoint
	return nil
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
	_ ResourceRecoveryTaskEventCheckpointStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
	_ ResourceRecoveryTaskEventFencedCheckpointStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
)

// FileResourceRecoveryTaskEventConsumerStateStore persists lease generations
// and checkpoints in one versioned file. Each SaveFenced operation validates
// ownership and commits the checkpoint in the same atomic file replacement.
// A single instance serializes operations; multiple processes must not share
// this file concurrently.
type FileResourceRecoveryTaskEventConsumerStateStore struct {
	mu sync.Mutex
	path string
	leases map[string]ResourceRecoveryTaskEventConsumerLease
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

type resourceRecoveryConsumerStateSnapshot struct {
	Version int `json:"version"`
	Leases map[string]ResourceRecoveryTaskEventConsumerLease `json:"leases"`
	Checkpoints map[string]ResourceRecoveryTaskEventCheckpoint `json:"checkpoints"`
}

func NewFileResourceRecoveryTaskEventConsumerStateStore(path string) (*FileResourceRecoveryTaskEventConsumerStateStore, error) {
	if path == "" { return nil, fmt.Errorf("consumer state path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve consumer state path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create consumer state directory: %w", err) }
	s := &FileResourceRecoveryTaskEventConsumerStateStore{path:absolute, leases:make(map[string]ResourceRecoveryTaskEventConsumerLease), checkpoints:make(map[string]ResourceRecoveryTaskEventCheckpoint)}
	data, err := os.ReadFile(absolute)
	if err != nil && !os.IsNotExist(err) { return nil, fmt.Errorf("read consumer state: %w", err) }
	if err == nil {
		if err := os.Chmod(absolute, 0600); err != nil { return nil, fmt.Errorf("secure consumer state file: %w", err) }
		var snapshot resourceRecoveryConsumerStateSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil { return nil, fmt.Errorf("decode consumer state: %w", err) }
		if snapshot.Version != 1 { return nil, fmt.Errorf("unsupported consumer state version %d", snapshot.Version) }
		for id, lease := range snapshot.Leases {
			if id == "" || lease.GroupID != id || lease.ConsumerID == "" || lease.Generation == 0 { return nil, fmt.Errorf("invalid consumer lease entry %q", id) }
			s.leases[id] = lease
		}
		for id, checkpoint := range snapshot.Checkpoints {
			if id == "" || checkpoint.ConsumerID != id { return nil, fmt.Errorf("invalid consumer checkpoint entry %q", id) }
			s.checkpoints[id] = checkpoint
		}
	}
	return s, nil
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) persistLocked(ctx context.Context, leases map[string]ResourceRecoveryTaskEventConsumerLease, checkpoints map[string]ResourceRecoveryTaskEventCheckpoint) error {
	if err := ctx.Err(); err != nil { return err }
	data, err := json.MarshalIndent(resourceRecoveryConsumerStateSnapshot{Version:1, Leases:leases, Checkpoints:checkpoints}, "", "  ")
	if err != nil { return fmt.Errorf("encode consumer state: %w", err) }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".consumer-state-*.tmp")
	if err != nil { return fmt.Errorf("create consumer state temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure consumer state temporary file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write consumer state: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync consumer state: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close consumer state: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil { return fmt.Errorf("install consumer state: %w", err) }
	if directory, err := os.Open(dir); err == nil { _ = directory.Sync(); _ = directory.Close() }
	return nil
}

func cloneResourceRecoveryConsumerLeases(source map[string]ResourceRecoveryTaskEventConsumerLease) map[string]ResourceRecoveryTaskEventConsumerLease {
	out := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(source))
	for key, value := range source { out[key] = value }
	return out
}

func cloneResourceRecoveryConsumerCheckpoints(source map[string]ResourceRecoveryTaskEventCheckpoint) map[string]ResourceRecoveryTaskEventCheckpoint {
	out := make(map[string]ResourceRecoveryTaskEventCheckpoint, len(source))
	for key, value := range source { out[key] = value }
	return out
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer state store") }
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	current, exists := s.leases[groupID]
	if exists && current.ExpiresAt.After(now) && current.ConsumerID != consumerID {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%w: group %q owned by %q", ErrResourceRecoveryConsumerLeaseHeld, groupID, current.ConsumerID)
	}
	generation := uint64(1)
	if exists {
		generation = current.Generation
		if !current.ExpiresAt.After(now) {
			generation++
			if generation == 0 { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow") }
		}
	}
	lease := ResourceRecoveryTaskEventConsumerLease{GroupID:groupID, ConsumerID:consumerID, Generation:generation, ExpiresAt:now.Add(ttl), UpdatedAt:now}
	next := cloneResourceRecoveryConsumerLeases(s.leases)
	next[groupID] = lease
	if err := s.persistLocked(ctx, next, s.checkpoints); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.leases = next
	return lease, nil
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) Renew(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer state store") }
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) { return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost }
	now := time.Now()
	current.ExpiresAt = now.Add(ttl)
	current.UpdatedAt = now
	next := cloneResourceRecoveryConsumerLeases(s.leases)
	next[lease.GroupID] = current
	if err := s.persistLocked(ctx, next, s.checkpoints); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	s.leases = next
	return current, nil
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) Release(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil consumer lease context") }
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation { return ErrResourceRecoveryConsumerLeaseLost }
	current.ExpiresAt = time.Time{}
	current.UpdatedAt = time.Now()
	next := cloneResourceRecoveryConsumerLeases(s.leases)
	next[lease.GroupID] = current
	if err := s.persistLocked(ctx, next, s.checkpoints); err != nil { return err }
	s.leases = next
	return nil
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil consumer state store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, ok := s.checkpoints[consumerID]
	return checkpoint, ok, nil
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(ctx, checkpoint, nil)
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) SaveFenced(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil consumer state store") }
	if ctx == nil { return fmt.Errorf("nil checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 { return fmt.Errorf("invalid consumer lease identity") }
	if checkpoint.ConsumerID == "" || checkpoint.ConsumerID != lease.ConsumerID { return fmt.Errorf("checkpoint consumer %q does not match lease consumer %q", checkpoint.ConsumerID, lease.ConsumerID) }
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) { return ErrResourceRecoveryConsumerLeaseLost }
	return s.saveLocked(ctx, checkpoint, &lease)
}

func (s *FileResourceRecoveryTaskEventConsumerStateStore) saveLocked(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint, lease *ResourceRecoveryTaskEventConsumerLease) error {
	if err := ctx.Err(); err != nil { return err }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence { return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence) }
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	next := cloneResourceRecoveryConsumerCheckpoints(s.checkpoints)
	next[checkpoint.ConsumerID] = checkpoint
	if err := s.persistLocked(ctx, s.leases, next); err != nil { return err }
	s.checkpoints = next
	return nil
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
	_ ResourceRecoveryTaskEventCheckpointStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
	_ ResourceRecoveryTaskEventFencedCheckpointStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
)
