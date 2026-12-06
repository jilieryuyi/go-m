package runtime

import (
	"context"
	"fmt"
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
