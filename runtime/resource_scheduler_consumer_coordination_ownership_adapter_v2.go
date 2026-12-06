package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2 persists owner
// fences and immutable effects in the same v2 snapshot as per-consumer leases.
type ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2 struct {
	store ResourceRecoveryTaskConsumerCoordinationStoreV2
}

func NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) update(
	ctx context.Context,
	change func(*ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error),
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for attempt := 0; attempt < 16; attempt++ {
		snapshot, err := s.store.Load(ctx)
		if err != nil {
			return err
		}
		next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
		changed, err := change(&next)
		if err != nil || !changed {
			return err
		}
		if snapshot.Revision == ^uint64(0) {
			return fmt.Errorf("consumer coordination revision overflow")
		}
		next.Revision = snapshot.Revision + 1
		// Keep the persisted Outbox materialized indexes in the same CAS as
		// the canonical records so readers never observe a mixed revision.
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&next)
		err = s.store.CompareAndSwap(ctx, snapshot.Revision, next)
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !isResourceRecoveryTaskConsumerCoordinationRevisionConflict(err) {
			return err
		}
	}
	return fmt.Errorf("v2 coordination ownership update exceeded conflict retry limit")
}

func findResourceRecoveryTaskConsumerOwnerV2(
	snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	key resourceRecoveryTaskConsumerTaskKey,
) (int, bool) {
	for i := range snapshot.Owners {
		owner := snapshot.Owners[i]
		if owner.GroupID == key.groupID && owner.TaskID == key.taskID {
			return i, true
		}
	}
	return 0, false
}

func validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	now time.Time,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	group, ok := snapshot.Groups[token.GroupID]
	if !ok {
		return fmt.Errorf("consumer group %q does not exist", token.GroupID)
	}
	if group.Epoch != token.AssignmentEpoch || group.Assignment.Epoch != token.AssignmentEpoch {
		return fmt.Errorf("stale assignment epoch")
	}
	if group.Rebalance == nil || group.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted ||
		group.Rebalance.Epoch != group.Epoch || group.Rebalance.Assignment.GroupID != group.GroupID ||
		group.Rebalance.Assignment.Epoch != group.Epoch {
		return fmt.Errorf("consumer group assignment is not committed at the current epoch")
	}
	if group.Assignment.GroupID != group.GroupID {
		return fmt.Errorf("consumer group assignment identity mismatch")
	}
	member, ok := group.Members[token.ConsumerID]
	if !ok || member.Generation != token.MemberGeneration || !member.ExpiresAt.After(now) {
		return fmt.Errorf("stale or expired consumer member generation")
	}
	lease, ok := snapshot.Leases[token.GroupID][token.ConsumerID]
	if !ok || lease.Generation != token.LeaseGeneration || !lease.ExpiresAt.After(now) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	assigned := false
	for _, taskID := range group.Assignment.TasksByConsumer[token.ConsumerID] {
		if taskID == token.TaskID {
			assigned = true
			break
		}
	}
	if !assigned {
		return fmt.Errorf("consumer %q does not own task %q in committed assignment", token.ConsumerID, token.TaskID)
	}
	return nil
}

// ActivateOwnership installs the active task fence after verifying the
// current committed assignment, live member and that consumer's live lease.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ActivateOwnership(
	ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil {
			return false, err
		}
		key := resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID}
		index, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot, key)
		if exists {
			current := snapshot.Owners[index]
			if token.AssignmentEpoch < current.AssignmentEpoch {
				return false, fmt.Errorf("ownership assignment epoch cannot move backwards")
			}
			if token.AssignmentEpoch == current.AssignmentEpoch {
				if token.ConsumerID != current.ConsumerID {
					return false, fmt.Errorf("task owner cannot change within assignment epoch %d", token.AssignmentEpoch)
				}
				if token.MemberGeneration < current.MemberGeneration || token.LeaseGeneration < current.LeaseGeneration {
					return false, fmt.Errorf("ownership generation cannot move backwards")
				}
				if token.MemberGeneration == current.MemberGeneration && token.LeaseGeneration == current.LeaseGeneration {
					return false, nil
				}
			}
			snapshot.Owners[index] = token
		} else {
			snapshot.Owners = append(snapshot.Owners, token)
		}
		return true, nil
	})
}

// CommitFenced verifies the current token and records the effect in the same
// global CAS operation. Effect IDs are immutable and idempotent per task.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitFenced(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID string,
	payload []byte,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	if effectID == "" {
		return fmt.Errorf("effect ID must not be empty")
	}
	hash := sha256.Sum256(payload)
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil {
			return false, err
		}
		index, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot,
			resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID})
		if !exists || snapshot.Owners[index] != token {
			return false, fmt.Errorf("stale task ownership token")
		}
		for _, previous := range snapshot.Effects {
			if previous.GroupID == token.GroupID && previous.TaskID == token.TaskID && previous.EffectID == effectID {
				if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) {
					return false, fmt.Errorf("effect ID %q was already committed with different payload", effectID)
				}
				return false, nil
			}
		}
		snapshot.Effects = append(snapshot.Effects, ResourceRecoveryTaskConsumerFencedEffect{
			GroupID: token.GroupID, TaskID: token.TaskID, EffectID: effectID,
			ConsumerID: token.ConsumerID, AssignmentEpoch: token.AssignmentEpoch,
			MemberGeneration: token.MemberGeneration, LeaseGeneration: token.LeaseGeneration,
			Payload: append([]byte(nil), payload...), PayloadHash: hash, CommittedAt: time.Now(),
		})
		return true, nil
	})
}

// GetEffect returns a detached copy of an immutable effect record.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetEffect(
	ctx context.Context, groupID, taskID, effectID string,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, err
	}
	if groupID == "" || taskID == "" || effectID == "" {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("effect lookup identity must not be empty")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, err
	}
	for _, effect := range snapshot.Effects {
		if effect.GroupID == groupID && effect.TaskID == taskID && effect.EffectID == effectID {
			return cloneResourceRecoveryTaskConsumerFencedEffect(effect), true, nil
		}
	}
	return ResourceRecoveryTaskConsumerFencedEffect{}, false, nil
}

var (
	_ ResourceRecoveryTaskConsumerOwnershipActivator = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2)(nil)
	_ ResourceRecoveryTaskConsumerFencedEffectStore = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2)(nil)
)
