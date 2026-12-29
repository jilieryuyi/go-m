package runtime

import (
	"context"
	"fmt"
)

// ResourceRecoveryTaskConsumerCoordinationGroupStateStore adapts the unified
// coordination snapshot to the legacy group-state store contract. Each group
// mutation is a single global-snapshot CAS, so it composes safely with lease,
// owner, and effect updates made through the same coordination store.
type ResourceRecoveryTaskConsumerCoordinationGroupStateStore struct {
	store ResourceRecoveryTaskConsumerCoordinationStore
}

func NewResourceRecoveryTaskConsumerCoordinationGroupStateStore(
	store ResourceRecoveryTaskConsumerCoordinationStore,
) (*ResourceRecoveryTaskConsumerCoordinationGroupStateStore, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationGroupStateStore{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationGroupStateStore) Load(
	ctx context.Context,
	groupID string,
) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil coordination group-state adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group state context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, err
	}
	if groupID == "" {
		return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("consumer group ID must not be empty")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, err
	}
	state, ok := snapshot.Groups[groupID]
	if !ok {
		return ResourceRecoveryTaskConsumerGroupState{}, false, nil
	}
	return cloneResourceRecoveryTaskConsumerGroupState(state), true, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationGroupStateStore) CompareAndSwap(
	ctx context.Context,
	expectedRevision uint64,
	next ResourceRecoveryTaskConsumerGroupState,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil coordination group-state adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil consumer group state context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerGroupState(next); err != nil {
		return err
	}
	if next.Revision != expectedRevision+1 {
		return fmt.Errorf("next consumer group revision must equal expected revision plus one")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	current, exists := snapshot.Groups[next.GroupID]
	actualRevision := uint64(0)
	if exists {
		actualRevision = current.Revision
	}
	if actualRevision != expectedRevision {
		return fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, actualRevision)
	}
	snapshot.Groups[next.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(next)
	snapshot.Revision++
	return s.store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot)
}

var _ ResourceRecoveryTaskConsumerGroupStateStore = (*ResourceRecoveryTaskConsumerCoordinationGroupStateStore)(nil)
