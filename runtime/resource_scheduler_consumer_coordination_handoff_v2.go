package runtime

import (
	"context"
	"fmt"
	"reflect"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2 atomically publishes
// a new group assignment and its complete task-owner fence set. Per-consumer
// leases are acquired independently before this transaction and are verified,
// not rewritten, during handoff.
type ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2 struct {
	store ResourceRecoveryTaskConsumerCoordinationStoreV2
	now   func() time.Time
}

func NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2{store: store, now: time.Now}, nil
}

// CommitHandoff replaces one group's assignment and owner set in one global
// CAS. nextLeases must contain the live leases for every consumer receiving
// tasks; supplied lease values must exactly match the current persisted leases.
func (s *ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2) CommitHandoff(
	ctx context.Context,
	expectedSnapshotRevision uint64,
	nextGroup ResourceRecoveryTaskConsumerGroupState,
	nextLeases map[string]ResourceRecoveryTaskEventConsumerLease,
	nextOwners []ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	return s.commitHandoff(ctx, expectedSnapshotRevision, nextGroup, nextLeases, nextOwners, false)
}

// CommitRecoveryHandoff atomically replaces expired lease generations together
// with the assignment and owner set. A lease may advance exactly one generation
// only when its persisted predecessor is expired. This closes the deadlock
// where Acquire correctly refuses to orphan old owner history, while ordinary
// handoff correctly requires live leases.
func (s *ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2) CommitRecoveryHandoff(
	ctx context.Context,
	expectedSnapshotRevision uint64,
	nextGroup ResourceRecoveryTaskConsumerGroupState,
	nextLeases map[string]ResourceRecoveryTaskEventConsumerLease,
	nextOwners []ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	return s.commitHandoff(ctx, expectedSnapshotRevision, nextGroup, nextLeases, nextOwners, true)
}

func (s *ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2) commitHandoff(
	ctx context.Context,
	expectedSnapshotRevision uint64,
	nextGroup ResourceRecoveryTaskConsumerGroupState,
	nextLeases map[string]ResourceRecoveryTaskEventConsumerLease,
	nextOwners []ResourceRecoveryTaskConsumerOwnershipToken,
	allowExpiredLeaseTakeover bool,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination handoff store")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 coordination handoff context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	clock := s.now
	if clock == nil {
		clock = time.Now
	}
	// Capture one instant for all lease and member expiry checks. A single
	// handoff must not observe different wall-clock values mid-validation.
	now := clock()
	if err := validateResourceRecoveryTaskConsumerGroupState(nextGroup); err != nil {
		return fmt.Errorf("invalid v2 handoff group: %w", err)
	}
	if nextGroup.Rebalance == nil || nextGroup.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted {
		return fmt.Errorf("v2 handoff assignment must be committed")
	}
	if nextGroup.Assignment.GroupID != nextGroup.GroupID || nextGroup.Assignment.Epoch != nextGroup.Epoch ||
		nextGroup.Rebalance.Epoch != nextGroup.Epoch || nextGroup.Rebalance.Assignment.GroupID != nextGroup.GroupID || nextGroup.Rebalance.Assignment.Epoch != nextGroup.Epoch || !reflect.DeepEqual(nextGroup.Rebalance.Assignment, nextGroup.Assignment) {
		return fmt.Errorf("v2 handoff assignment must match committed group epoch")
	}
	if nextLeases == nil {
		return fmt.Errorf("v2 handoff leases map must not be nil")
	}
	current, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	if current.Revision != expectedSnapshotRevision {
		return fmt.Errorf("coordination revision conflict: expected %d, actual %d", expectedSnapshotRevision, current.Revision)
	}
	if expectedSnapshotRevision == ^uint64(0) {
		return fmt.Errorf("consumer coordination revision overflow")
	}
	oldGroup, exists := current.Groups[nextGroup.GroupID]
	if !exists {
		return fmt.Errorf("consumer group %q does not exist", nextGroup.GroupID)
	}
	if oldGroup.Revision == ^uint64(0) || nextGroup.Revision != oldGroup.Revision+1 {
		return fmt.Errorf("v2 handoff group revision must advance exactly once")
	}
	directEpochAdvance := oldGroup.Epoch < ^uint64(0) && nextGroup.Epoch == oldGroup.Epoch+1
	stagedRebalanceCommit := nextGroup.Epoch == oldGroup.Epoch &&
		oldGroup.Rebalance != nil &&
		(oldGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceReady ||
			oldGroup.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalancePreparing) &&
		oldGroup.Rebalance.Epoch == nextGroup.Epoch &&
		reflect.DeepEqual(oldGroup.Rebalance.Assignment, nextGroup.Assignment) &&
		countResourceRecoveryTaskConsumerPending(*oldGroup.Rebalance) == 0
	if !directEpochAdvance && !stagedRebalanceCommit {
		return fmt.Errorf("v2 handoff must advance exactly one epoch or finalize the current ready rebalance")
	}

	assignedTasks := make(map[string]string)
	assignedConsumers := make(map[string]struct{})
	for consumerID, tasks := range nextGroup.Assignment.TasksByConsumer {
		for _, taskID := range tasks {
			if consumerID == "" || taskID == "" {
				return fmt.Errorf("v2 handoff assignment contains empty consumer or task ID")
			}
			if previous, duplicate := assignedTasks[taskID]; duplicate {
				return fmt.Errorf("v2 handoff task %q assigned to both %q and %q", taskID, previous, consumerID)
			}
			assignedTasks[taskID] = consumerID
			assignedConsumers[consumerID] = struct{}{}
		}
	}
	if len(assignedTasks) != len(nextOwners) {
		return fmt.Errorf("v2 handoff owner count %d does not match assigned task count %d", len(nextOwners), len(assignedTasks))
	}
	for consumerID, lease := range nextLeases {
		if _, assigned := assignedConsumers[consumerID]; !assigned {
			return fmt.Errorf("v2 handoff includes lease for unassigned consumer %q", consumerID)
		}
		if consumerID == "" || lease.GroupID != nextGroup.GroupID || lease.ConsumerID != consumerID || lease.Generation == 0 {
			return fmt.Errorf("invalid v2 handoff lease identity for consumer %q", consumerID)
		}
		persisted, ok := current.Leases[nextGroup.GroupID][consumerID]
		if !ok {
			return fmt.Errorf("v2 handoff lease for consumer %q has no persisted predecessor", consumerID)
		}
		if persisted != lease {
			validTakeover := allowExpiredLeaseTakeover &&
				!persisted.ExpiresAt.After(now) &&
				persisted.Generation < ^uint64(0) &&
				lease.Generation == persisted.Generation+1 &&
				lease.UpdatedAt.After(persisted.UpdatedAt)
			if !validTakeover {
				return fmt.Errorf("v2 handoff lease for consumer %q is not the current persisted lease or a valid expired-lease takeover", consumerID)
			}
		}
		if !lease.ExpiresAt.After(now) {
			return fmt.Errorf("v2 handoff lease for consumer %q is expired", consumerID)
		}
	}
	for _, consumerID := range assignedTasks {
		if _, ok := nextLeases[consumerID]; !ok {
			return fmt.Errorf("v2 handoff has no lease for assigned consumer %q", consumerID)
		}
		member, ok := nextGroup.Members[consumerID]
		if !ok || member.ConsumerID != consumerID || !member.ExpiresAt.After(now) {
			return fmt.Errorf("v2 handoff assigned consumer %q is not a live group member", consumerID)
		}
	}

	seen := make(map[string]struct{}, len(nextOwners))
	for _, token := range nextOwners {
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
			return fmt.Errorf("invalid v2 handoff owner: %w", err)
		}
		if token.GroupID != nextGroup.GroupID || token.AssignmentEpoch != nextGroup.Epoch {
			return fmt.Errorf("v2 handoff owner does not match group and assignment epoch")
		}
		consumerID, ok := assignedTasks[token.TaskID]
		if !ok || consumerID != token.ConsumerID {
			return fmt.Errorf("v2 handoff owner does not match task assignment")
		}
		member := nextGroup.Members[token.ConsumerID]
		lease := nextLeases[token.ConsumerID]
		if token.MemberGeneration != member.Generation || token.LeaseGeneration != lease.Generation {
			return fmt.Errorf("v2 handoff owner generation does not match member and lease")
		}
		if _, duplicate := seen[token.TaskID]; duplicate {
			return fmt.Errorf("duplicate v2 handoff owner for task %q", token.TaskID)
		}
		seen[token.TaskID] = struct{}{}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(current)
	next.Groups[nextGroup.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(nextGroup)
	// Publish the lease generations in the same aggregate snapshot as the
	// assignment and owner tokens. In recovery mode these values may advance;
	// omitting this write would leave new owners fenced by the old lease.
	groupLeases := next.Leases[nextGroup.GroupID]
	if groupLeases == nil {
		groupLeases = make(map[string]ResourceRecoveryTaskEventConsumerLease, len(nextLeases))
		next.Leases[nextGroup.GroupID] = groupLeases
	}
	for consumerID, lease := range nextLeases {
		groupLeases[consumerID] = lease
	}
	owners := make([]ResourceRecoveryTaskConsumerOwnershipToken, 0, len(current.Owners)+len(nextOwners))
	for _, owner := range current.Owners {
		if owner.GroupID != nextGroup.GroupID {
			owners = append(owners, owner)
		}
	}
	owners = append(owners, nextOwners...)
	next.Owners = owners
	next.Revision = expectedSnapshotRevision + 1
	return s.store.CompareAndSwap(ctx, expectedSnapshotRevision, next)
}

var _ = (*ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2)(nil)
