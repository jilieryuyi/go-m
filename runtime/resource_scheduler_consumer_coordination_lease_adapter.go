package runtime

import (
	"context"
	"fmt"
	"runtime"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationLeaseStore adapts lease operations
// to the aggregate coordination snapshot. Every mutation uses the global CAS.
type ResourceRecoveryTaskConsumerCoordinationLeaseStore struct {
	store ResourceRecoveryTaskConsumerCoordinationStore
}

func NewResourceRecoveryTaskConsumerCoordinationLeaseStore(
	store ResourceRecoveryTaskConsumerCoordinationStore,
) (*ResourceRecoveryTaskConsumerCoordinationLeaseStore, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationLeaseStore{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStore) mutate(
	ctx context.Context,
	groupID string,
	update func(ResourceRecoveryTaskConsumerCoordinationSnapshot, time.Time) (ResourceRecoveryTaskEventConsumerLease, error),
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil coordination lease adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	if groupID == "" {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer group ID must not be empty")
	}
	// Retry only aggregate revision conflicts. All domain checks are repeated
	// against the latest snapshot on every attempt.
	for attempt := 0; attempt < coordinationOwnershipConflictRetryLimit; attempt++ {
		snapshot, err := s.store.Load(ctx)
		if err != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		lease, err := update(snapshot, time.Now())
		if err != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		next := cloneResourceRecoveryTaskConsumerCoordinationSnapshot(snapshot)
		next.Leases[groupID] = lease
		next.Revision = snapshot.Revision + 1
		err = s.store.CompareAndSwap(ctx, snapshot.Revision, next)
		if err == nil {
			return lease, nil
		}
		if err := ctx.Err(); err != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		// The store contract reports stale revisions as conflicts. Do not
		// retry validation or I/O errors, which may be permanent.
		if !isResourceRecoveryTaskConsumerCoordinationRevisionConflict(err) {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		runtime.Gosched()
	}
	return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer coordination lease update exceeded conflict retry limit")
}

func isResourceRecoveryTaskConsumerCoordinationRevisionConflict(err error) bool {
	if err == nil {
		return false
	}
	const prefix = "coordination revision conflict:"
	return len(err.Error()) >= len(prefix) && err.Error()[:len(prefix)] == prefix
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStore) Acquire(
	ctx context.Context, groupID, consumerID string, ttl time.Duration,
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	return s.mutate(ctx, groupID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		current, exists := snapshot.Leases[groupID]
		if exists && current.ExpiresAt.After(now) {
			if current.ConsumerID != consumerID {
				return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%w: group %q owned by %q until %s", ErrResourceRecoveryConsumerLeaseHeld, groupID, current.ConsumerID, current.ExpiresAt.UTC().Format(time.RFC3339Nano))
			}
			current.ExpiresAt = now.Add(ttl)
			current.UpdatedAt = now
			return current, nil
		}
		generation := uint64(1)
		if exists {
			generation = current.Generation + 1
			if generation == 0 {
				return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow")
			}
		}
		return ResourceRecoveryTaskEventConsumerLease{
			GroupID: groupID, ConsumerID: consumerID, Generation: generation,
			ExpiresAt: now.Add(ttl), UpdatedAt: now,
		}, nil
	})
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStore) Renew(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration,
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	return s.mutate(ctx, lease.GroupID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		current, ok := snapshot.Leases[lease.GroupID]
		if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(now) {
			return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
		}
		current.ExpiresAt = now.Add(ttl)
		current.UpdatedAt = now
		return current, nil
	})
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStore) Validate(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil coordination lease adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 {
		return fmt.Errorf("invalid consumer lease identity")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	current, ok := snapshot.Leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	return nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStore) Release(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil coordination lease adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 {
		return fmt.Errorf("invalid consumer lease identity")
	}
	_, err := s.mutate(ctx, lease.GroupID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		current, ok := snapshot.Leases[lease.GroupID]
		if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation {
			return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
		}
		current.ExpiresAt = time.Time{}
		current.UpdatedAt = now
		return current, nil
	})
	return err
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*ResourceRecoveryTaskConsumerCoordinationLeaseStore)(nil)
	_ ResourceRecoveryTaskEventConsumerLeaseValidator = (*ResourceRecoveryTaskConsumerCoordinationLeaseStore)(nil)
)
