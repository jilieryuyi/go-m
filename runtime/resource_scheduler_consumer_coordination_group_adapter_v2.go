package runtime

import (
	"context"
	"fmt"
	"reflect"
)

// ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2 adapts group
// state operations to the v2 aggregate CAS store.
type ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2 struct {
	store ResourceRecoveryTaskConsumerCoordinationStoreV2
}

func NewResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2) Load(
	ctx context.Context, groupID string,
) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil v2 group-state adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil v2 group-state context")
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

func (s *ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2) CompareAndSwap(
	ctx context.Context, expectedGroupRevision uint64, nextGroup ResourceRecoveryTaskConsumerGroupState,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 group-state adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 group-state context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerGroupState(nextGroup); err != nil {
		return err
	}
	if expectedGroupRevision == ^uint64(0) || nextGroup.Revision != expectedGroupRevision+1 {
		return fmt.Errorf("next group revision must equal expected revision plus one")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	current, exists := snapshot.Groups[nextGroup.GroupID]
	actual := uint64(0)
	if exists {
		actual = current.Revision
	}
	if actual != expectedGroupRevision {
		return fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedGroupRevision, actual)
	}
	if exists {
		if nextGroup.Epoch < current.Epoch {
			return fmt.Errorf("consumer group epoch cannot move backwards")
		}
		if nextGroup.Epoch != current.Epoch || !reflect.DeepEqual(nextGroup.Assignment, current.Assignment) {
			hasOwnerHistory := false
			for _, owner := range snapshot.Owners {
				if owner.GroupID == nextGroup.GroupID { hasOwnerHistory = true; break }
			}
			stagingNextEpoch := current.Epoch < ^uint64(0) &&
				nextGroup.Epoch == current.Epoch+1 &&
				reflect.DeepEqual(nextGroup.Assignment, current.Assignment) &&
				nextGroup.Rebalance != nil &&
				(nextGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalancePreparing ||
					nextGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceReady) &&
				nextGroup.Rebalance.Epoch == nextGroup.Epoch
			continuingStagedRebalance := nextGroup.Epoch == current.Epoch &&
				reflect.DeepEqual(nextGroup.Assignment, current.Assignment) &&
				current.Rebalance != nil && nextGroup.Rebalance != nil &&
				current.Rebalance.Epoch == current.Epoch && nextGroup.Rebalance.Epoch == current.Epoch &&
				(nextGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalancePreparing ||
					nextGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceReady ||
					nextGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceAborted)
			if hasOwnerHistory && !stagingNextEpoch && !continuingStagedRebalance {
				return fmt.Errorf("group assignment changes with active owner history must use atomic v2 handoff")
			}
		}
	}
	if snapshot.Revision == ^uint64(0) {
		return fmt.Errorf("consumer coordination revision overflow")
	}
	next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
	next.Groups[nextGroup.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(nextGroup)
	next.Revision = snapshot.Revision + 1
	return s.store.CompareAndSwap(ctx, snapshot.Revision, next)
}

var _ ResourceRecoveryTaskConsumerGroupStateStore = (*ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2)(nil)
