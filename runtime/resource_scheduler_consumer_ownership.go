package runtime

import (
	"context"
	"fmt"
	"time"
)

// ResourceRecoveryTaskConsumerOwnershipToken binds task ownership to both the
// committed assignment epoch and the current lease/member generations.
type ResourceRecoveryTaskConsumerOwnershipToken struct {
	GroupID string
	ConsumerID string
	TaskID string
	AssignmentEpoch uint64
	MemberGeneration uint64
	LeaseGeneration uint64
}

// NewResourceRecoveryTaskConsumerOwnershipToken issues a token only for a task
// in the committed assignment and a lease with matching group/consumer identity.
func NewResourceRecoveryTaskConsumerOwnershipToken(
	state ResourceRecoveryTaskConsumerGroupState,
	lease ResourceRecoveryTaskEventConsumerLease,
	taskID string,
) (ResourceRecoveryTaskConsumerOwnershipToken, error) {
	if taskID == "" { return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("task ID must not be empty") }
	if state.GroupID == "" || state.Epoch == 0 { return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("invalid consumer group state") }
	if state.Rebalance == nil || state.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted {
		return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("consumer group assignment is not committed")
	}
	if state.Assignment.Epoch != state.Epoch { return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("group assignment epoch is not current") }
	if lease.GroupID != state.GroupID || lease.ConsumerID == "" || lease.Generation == 0 || !lease.ExpiresAt.After(time.Now()) {
		return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("lease does not identify a live owner of this group")
	}
	member, ok := state.Members[lease.ConsumerID]
	if !ok || member.ConsumerID != lease.ConsumerID || member.Generation == 0 || !member.ExpiresAt.After(time.Now()) {
		return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("consumer is not a live registered group member")
	}
	owned := false
	for _, assignedTask := range state.Assignment.TasksByConsumer[lease.ConsumerID] {
		if assignedTask == taskID { owned = true; break }
	}
	if !owned { return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("consumer %q does not own task %q", lease.ConsumerID, taskID) }
	return ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID:state.GroupID, ConsumerID:lease.ConsumerID, TaskID:taskID,
		AssignmentEpoch:state.Epoch, MemberGeneration:member.Generation,
		LeaseGeneration:lease.Generation,
	}, nil
}

// ValidateResourceRecoveryTaskConsumerOwnershipToken checks the current group
// snapshot and current lease generation against a previously issued token.
// It is a point-in-time check, not an atomic side-effect transaction.
func ValidateResourceRecoveryTaskConsumerOwnershipToken(
	ctx context.Context,
	groups ResourceRecoveryTaskConsumerGroupStateStore,
	leases ResourceRecoveryTaskEventConsumerLeaseValidator,
	token ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if ctx == nil { return fmt.Errorf("nil ownership validation context") }
	if err := ctx.Err(); err != nil { return err }
	if groups == nil || leases == nil { return fmt.Errorf("nil ownership validation store") }
	if token.GroupID == "" || token.ConsumerID == "" || token.TaskID == "" || token.AssignmentEpoch == 0 || token.MemberGeneration == 0 || token.LeaseGeneration == 0 {
		return fmt.Errorf("invalid ownership token")
	}
	state, ok, err := groups.Load(ctx, token.GroupID)
	if err != nil { return err }
	if !ok { return fmt.Errorf("consumer group %q does not exist", token.GroupID) }
	if state.Epoch != token.AssignmentEpoch || state.Assignment.Epoch != token.AssignmentEpoch {
		return fmt.Errorf("stale assignment epoch")
	}
	if state.Rebalance == nil || state.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted {
		return fmt.Errorf("consumer group assignment is not committed")
	}
	member, ok := state.Members[token.ConsumerID]
	if !ok || member.Generation != token.MemberGeneration || !member.ExpiresAt.After(time.Now()) {
		return fmt.Errorf("stale or expired consumer member generation")
	}
	owned := false
	for _, taskID := range state.Assignment.TasksByConsumer[token.ConsumerID] {
		if taskID == token.TaskID { owned = true; break }
	}
	if !owned { return fmt.Errorf("consumer no longer owns task %q", token.TaskID) }
	lease := ResourceRecoveryTaskEventConsumerLease{
		GroupID:token.GroupID, ConsumerID:token.ConsumerID, Generation:token.LeaseGeneration,
	}
	if err := leases.Validate(ctx, lease); err != nil { return err }
	return nil
}

// ResourceRecoveryTaskConsumerOwnershipActivator installs the token that
// becomes authoritative at the fenced effect boundary. Activation must happen
// before the new consumer is allowed to execute the task.
type ResourceRecoveryTaskConsumerOwnershipActivator interface {
	ActivateOwnership(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken) error
}

// ResourceRecoveryTaskConsumerFencedEffectStore is the required atomic
// side-effect boundary for strict fencing. Implementations must compare the
// token's group/epoch/member/lease generations and apply the effect in the same
// transaction (or equivalent serialization boundary). Calling the standalone
// validator and then writing to an unrelated sink is not race-free.
type ResourceRecoveryTaskConsumerFencedEffectStore interface {
	CommitFenced(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken, effectID string, effect []byte) error
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseValidator = (*MemoryResourceRecoveryTaskEventConsumerLeaseStore)(nil)
	_ ResourceRecoveryTaskEventConsumerLeaseValidator = (*FileResourceRecoveryTaskEventConsumerLeaseStore)(nil)
)
