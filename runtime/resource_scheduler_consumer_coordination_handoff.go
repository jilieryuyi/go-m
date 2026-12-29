package runtime

import (
	"context"
	"fmt"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationHandoffStore commits a group
// assignment, its single group lease, and all task-owner fences in one
// aggregate snapshot CAS. Callers must plan from expectedSnapshotRevision.
type ResourceRecoveryTaskConsumerCoordinationHandoffStore struct {
	store ResourceRecoveryTaskConsumerCoordinationStore
}

func NewResourceRecoveryTaskConsumerCoordinationHandoffStore(
	store ResourceRecoveryTaskConsumerCoordinationStore,
) (*ResourceRecoveryTaskConsumerCoordinationHandoffStore, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationHandoffStore{store: store}, nil
}

// CommitHandoff atomically replaces one group's committed assignment, lease,
// and owner-token set. Effects are retained as immutable historical records.
// A stale global revision is returned to the caller; the handoff is never
// silently rebased because its assignment plan may no longer be valid.
func (s *ResourceRecoveryTaskConsumerCoordinationHandoffStore) CommitHandoff(
	ctx context.Context,
	expectedSnapshotRevision uint64,
	nextGroup ResourceRecoveryTaskConsumerGroupState,
	nextLease ResourceRecoveryTaskEventConsumerLease,
	nextOwners []ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil coordination handoff store")
	}
	if ctx == nil {
		return fmt.Errorf("nil coordination handoff context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerGroupState(nextGroup); err != nil {
		return fmt.Errorf("invalid handoff group: %w", err)
	}
	if nextLease.GroupID != nextGroup.GroupID || nextLease.ConsumerID == "" || nextLease.Generation == 0 {
		return fmt.Errorf("handoff lease identity does not match group")
	}
	if !nextLease.ExpiresAt.After(time.Now()) {
		return fmt.Errorf("handoff lease must be live")
	}
	if nextGroup.Rebalance == nil || nextGroup.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted {
		return fmt.Errorf("handoff assignment must be committed")
	}
	if nextGroup.Assignment.GroupID != nextGroup.GroupID || nextGroup.Assignment.Epoch != nextGroup.Epoch {
		return fmt.Errorf("handoff assignment must match the committed group epoch")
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
		return fmt.Errorf("handoff group revision must advance exactly once")
	}
	if oldGroup.Epoch == ^uint64(0) || nextGroup.Epoch != oldGroup.Epoch+1 {
		return fmt.Errorf("handoff assignment epoch must advance exactly once")
	}
	oldLease, hasLease := current.Leases[nextGroup.GroupID]
	if !hasLease {
		return fmt.Errorf("consumer group %q has no current lease", nextGroup.GroupID)
	}
	expectedGeneration := oldLease.Generation
	if oldLease.ConsumerID != nextLease.ConsumerID {
		if expectedGeneration == ^uint64(0) {
			return fmt.Errorf("consumer lease generation overflow")
		}
		expectedGeneration++
	}
	if nextLease.Generation != expectedGeneration {
		return fmt.Errorf("handoff lease generation must be %d", expectedGeneration)
	}

	// The current aggregate schema has one lease per group. Every active task
	// owner in this group must therefore belong to the lease holder.
	expectedTasks := make(map[string]struct{})
	for consumerID, tasks := range nextGroup.Assignment.TasksByConsumer {
		if consumerID != nextLease.ConsumerID && len(tasks) != 0 {
			return fmt.Errorf("group coordination currently supports one lease holder; assignment also contains consumer %q", consumerID)
		}
		for _, taskID := range tasks {
			if taskID == "" {
				return fmt.Errorf("handoff assignment contains an empty task ID")
			}
			if _, duplicate := expectedTasks[taskID]; duplicate {
				return fmt.Errorf("handoff assignment contains duplicate task %q", taskID)
			}
			expectedTasks[taskID] = struct{}{}
		}
	}
	if len(expectedTasks) != len(nextOwners) {
		return fmt.Errorf("handoff owner count %d does not match assigned task count %d", len(nextOwners), len(expectedTasks))
	}
	seenTasks := make(map[string]struct{}, len(nextOwners))
	for _, token := range nextOwners {
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
			return fmt.Errorf("invalid handoff owner: %w", err)
		}
		if token.GroupID != nextGroup.GroupID || token.ConsumerID != nextLease.ConsumerID ||
			token.AssignmentEpoch != nextGroup.Epoch || token.LeaseGeneration != nextLease.Generation {
			return fmt.Errorf("handoff owner token does not match group epoch and lease")
		}
		member, ok := nextGroup.Members[token.ConsumerID]
		if !ok || member.Generation != token.MemberGeneration || !member.ExpiresAt.After(time.Now()) {
			return fmt.Errorf("handoff owner token references a missing, stale, or expired member")
		}
		if _, ok := expectedTasks[token.TaskID]; !ok {
			return fmt.Errorf("handoff owner token references unassigned task %q", token.TaskID)
		}
		if _, duplicate := seenTasks[token.TaskID]; duplicate {
			return fmt.Errorf("duplicate handoff owner for task %q", token.TaskID)
		}
		seenTasks[token.TaskID] = struct{}{}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	next := cloneResourceRecoveryTaskConsumerCoordinationSnapshot(current)
	next.Groups[nextGroup.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(nextGroup)
	next.Leases[nextGroup.GroupID] = nextLease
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

var _ = (*ResourceRecoveryTaskConsumerCoordinationHandoffStore)(nil)
