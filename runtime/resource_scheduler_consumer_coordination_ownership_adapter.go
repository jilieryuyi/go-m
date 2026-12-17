package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"runtime"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationOwnershipStore persists the active
// task-owner fence and committed effects in the aggregate coordination store.
type ResourceRecoveryTaskConsumerCoordinationOwnershipStore struct {
	store ResourceRecoveryTaskConsumerCoordinationStore
}

func NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(
	store ResourceRecoveryTaskConsumerCoordinationStore,
) (*ResourceRecoveryTaskConsumerCoordinationOwnershipStore, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationOwnershipStore{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStore) update(
	ctx context.Context,
	change func(*ResourceRecoveryTaskConsumerCoordinationSnapshot) (bool, error),
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil coordination ownership adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for attempt := 0; attempt < coordinationOwnershipConflictRetryLimit; attempt++ {
		snapshot, err := s.store.Load(ctx)
		if err != nil {
			return err
		}
		next := cloneResourceRecoveryTaskConsumerCoordinationSnapshot(snapshot)
		changed, err := change(&next)
		if err != nil || !changed {
			return err
		}
		if snapshot.Revision == ^uint64(0) {
			return fmt.Errorf("consumer coordination revision overflow")
		}
		next.Revision = snapshot.Revision + 1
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
		runtime.Gosched()
	}
	return fmt.Errorf("consumer coordination ownership update exceeded conflict retry limit")
}

func cloneResourceRecoveryTaskConsumerFencedEffect(in ResourceRecoveryTaskConsumerFencedEffect) ResourceRecoveryTaskConsumerFencedEffect {
	out := in
	out.Payload = append([]byte(nil), in.Payload...)
	return out
}

func findResourceRecoveryTaskConsumerOwner(
	snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshot,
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

// ActivateOwnership installs the fence used by CommitFenced. Assignment
// epochs and generations are monotonic; a different consumer cannot take over
// within the same assignment epoch.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStore) ActivateOwnership(
	ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if ctx == nil {
		return fmt.Errorf("nil coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshot) (bool, error) {
		key := resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID}
		index, exists := findResourceRecoveryTaskConsumerOwner(snapshot, key)
		if exists {
			current := snapshot.Owners[index]
			if token.AssignmentEpoch < current.AssignmentEpoch {
				return false, fmt.Errorf("ownership assignment epoch cannot move backwards")
			}
			if token.AssignmentEpoch == current.AssignmentEpoch {
				if token.ConsumerID != current.ConsumerID {
					return false, fmt.Errorf("task owner cannot change within assignment epoch %d", token.AssignmentEpoch)
				}
				if token.MemberGeneration < current.MemberGeneration {
					return false, fmt.Errorf("member generation cannot move backwards")
				}
				if token.LeaseGeneration < current.LeaseGeneration {
					return false, fmt.Errorf("lease generation cannot move backwards")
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

// CommitFenced atomically verifies the active token and appends an immutable,
// idempotent effect record in the same aggregate snapshot CAS.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStore) CommitFenced(
	ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken, effectID string, payload []byte,
) error {
	if ctx == nil {
		return fmt.Errorf("nil coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	if effectID == "" {
		return fmt.Errorf("effect ID must not be empty")
	}
	hash := sha256.Sum256(payload)
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshot) (bool, error) {
		index, exists := findResourceRecoveryTaskConsumerOwner(snapshot,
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

// GetEffect returns a detached copy of a committed effect.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStore) GetEffect(
	ctx context.Context, groupID, taskID, effectID string,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil coordination ownership adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, err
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
	_ ResourceRecoveryTaskConsumerOwnershipActivator = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStore)(nil)
	_ ResourceRecoveryTaskConsumerFencedEffectStore = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStore)(nil)
)
