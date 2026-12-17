package runtime

import (
	"context"
	"fmt"
	"runtime"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2 implements the
// existing lease lifecycle contract over the v2 per-consumer lease map.
type ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2 struct {
	store ResourceRecoveryTaskConsumerCoordinationStoreV2
}

func NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2) mutate(
	ctx context.Context,
	groupID, consumerID string,
	update func(ResourceRecoveryTaskConsumerCoordinationSnapshotV2, time.Time) (ResourceRecoveryTaskEventConsumerLease, error),
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil v2 coordination lease adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil v2 consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	if groupID == "" || consumerID == "" {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer group ID and consumer ID must not be empty")
	}
	for attempt := 0; attempt < coordinationOwnershipConflictRetryLimit; attempt++ {
		snapshot, err := s.store.Load(ctx)
		if err != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		lease, err := update(snapshot, time.Now())
		if err != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
		if next.Leases[groupID] == nil {
			next.Leases[groupID] = make(map[string]ResourceRecoveryTaskEventConsumerLease)
		}
		next.Leases[groupID][consumerID] = lease
		if snapshot.Revision == ^uint64(0) {
			return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer coordination revision overflow")
		}
		next.Revision = snapshot.Revision + 1
		err = s.store.CompareAndSwap(ctx, snapshot.Revision, next)
		if err == nil {
			return lease, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ResourceRecoveryTaskEventConsumerLease{}, ctxErr
		}
		if !isResourceRecoveryTaskConsumerCoordinationRevisionConflict(err) {
			return ResourceRecoveryTaskEventConsumerLease{}, err
		}
		runtime.Gosched()
	}
	return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("v2 coordination lease update exceeded conflict retry limit")
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2) Acquire(
	ctx context.Context, groupID, consumerID string, ttl time.Duration,
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	return s.mutate(ctx, groupID, consumerID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		if _, ok := snapshot.Groups[groupID]; !ok {
			return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer group %q does not exist", groupID)
		}
		current, exists := snapshot.Leases[groupID][consumerID]
		if exists && current.ExpiresAt.After(now) {
			current.ExpiresAt = now.Add(ttl)
			current.UpdatedAt = now
			return current, nil
		}
		generation := uint64(1)
		if exists {
			if current.Generation == ^uint64(0) {
				return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow")
			}
			generation = current.Generation + 1
			for _, owner := range snapshot.Owners {
				if owner.GroupID == groupID && owner.ConsumerID == consumerID && owner.LeaseGeneration == current.Generation {
					return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("cannot replace expired lease while task owner %q still references generation %d", owner.TaskID, current.Generation)
				}
			}
		}
		return ResourceRecoveryTaskEventConsumerLease{
			GroupID: groupID, ConsumerID: consumerID, Generation: generation,
			ExpiresAt: now.Add(ttl), UpdatedAt: now,
		}, nil
	})
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2) Renew(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration,
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	return s.mutate(ctx, lease.GroupID, lease.ConsumerID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		current, ok := snapshot.Leases[lease.GroupID][lease.ConsumerID]
		if !ok || current.Generation != lease.Generation || !current.ExpiresAt.After(now) {
			return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
		}
		current.ExpiresAt = now.Add(ttl)
		current.UpdatedAt = now
		return current, nil
	})
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2) Validate(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination lease adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 consumer lease context")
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
	current, ok := snapshot.Leases[lease.GroupID][lease.ConsumerID]
	if !ok || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	return nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2) Release(
	ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination lease adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 {
		return fmt.Errorf("invalid consumer lease identity")
	}
	_, err := s.mutate(ctx, lease.GroupID, lease.ConsumerID, func(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2, now time.Time) (ResourceRecoveryTaskEventConsumerLease, error) {
		current, ok := snapshot.Leases[lease.GroupID][lease.ConsumerID]
		if !ok || current.Generation != lease.Generation {
			return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
		}
		current.ExpiresAt = time.Time{}
		current.UpdatedAt = now
		return current, nil
	})
	return err
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2)(nil)
	_ ResourceRecoveryTaskEventConsumerLeaseValidator = (*ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2)(nil)
)
