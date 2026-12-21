package runtime

import (
	"context"
	"fmt"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationRuntimeV2 wires every v2 adapter
// around one aggregate store. The shared store is the transaction boundary
// for group state, per-consumer leases, owners and effects.
type ResourceRecoveryTaskConsumerCoordinationRuntimeV2 struct {
	Store       ResourceRecoveryTaskConsumerCoordinationStoreV2
	Groups      *ResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2
	Leases      *ResourceRecoveryTaskConsumerCoordinationLeaseStoreV2
	Ownership   *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2
	Handoff     *ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2
	Coordinator *ResourceRecoveryTaskConsumerGroupCoordinator
}

// NewResourceRecoveryTaskConsumerCoordinationRuntimeV2 constructs a complete
// v2 coordination runtime over the supplied memory, file or custom store.
func NewResourceRecoveryTaskConsumerCoordinationRuntimeV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationRuntimeV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 coordination store")
	}
	groups, err := NewResourceRecoveryTaskConsumerCoordinationGroupStateStoreV2(store)
	if err != nil { return nil, err }
	leases, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(store)
	if err != nil { return nil, err }
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { return nil, err }
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { return nil, err }
	coordinator, err := NewResourceRecoveryTaskConsumerGroupCoordinator(groups)
	if err != nil { return nil, err }
	return &ResourceRecoveryTaskConsumerCoordinationRuntimeV2{
		Store: store, Groups: groups, Leases: leases, Ownership: ownership,
		Handoff: handoff, Coordinator: coordinator,
	}, nil
}

// NewMemoryResourceRecoveryTaskConsumerCoordinationRuntimeV2 creates an
// isolated in-memory v2 runtime suitable for tests and embedded deployments.
func NewMemoryResourceRecoveryTaskConsumerCoordinationRuntimeV2() (*ResourceRecoveryTaskConsumerCoordinationRuntimeV2, error) {
	return NewResourceRecoveryTaskConsumerCoordinationRuntimeV2(
		NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2(),
	)
}

// NewFileResourceRecoveryTaskConsumerCoordinationRuntimeV2 opens a durable
// v2 runtime backed by the versioned, atomically replaced coordination file.
func NewFileResourceRecoveryTaskConsumerCoordinationRuntimeV2(path string) (*ResourceRecoveryTaskConsumerCoordinationRuntimeV2, error) {
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { return nil, err }
	return NewResourceRecoveryTaskConsumerCoordinationRuntimeV2(store)
}

// CommitRebalance atomically publishes a ready cooperative rebalance together
// with all task owner tokens. It intentionally avoids GroupCoordinator's
// legacy two-step CommitFenced sequence: v2 assignment publication and owner
// replacement must occur in one aggregate CAS.
func (r *ResourceRecoveryTaskConsumerCoordinationRuntimeV2) CommitRebalance(
	ctx context.Context,
	expectedGroupRevision uint64,
	groupID string,
	epoch uint64,
	tokens []ResourceRecoveryTaskConsumerOwnershipToken,
) (ResourceRecoveryTaskConsumerGroupState, error) {
	if r == nil || r.Store == nil || r.Coordinator == nil || r.Handoff == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("incomplete v2 coordination runtime")
	}
	if ctx == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil v2 rebalance context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	state, ok, err := r.Coordinator.Load(ctx, groupID)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group %q does not exist", groupID) }
	if state.Revision != expectedGroupRevision {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedGroupRevision, state.Revision)
	}
	if state.Epoch != epoch || state.Rebalance == nil || state.Rebalance.Epoch != epoch {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("stale or missing rebalance epoch")
	}
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceCommitted {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance is already committed")
	}
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceAborted {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance is aborted")
	}
	if countResourceRecoveryTaskConsumerPending(*state.Rebalance) != 0 {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("cannot publish v2 handoff while revocations remain")
	}
	if err := validateResourceRecoveryTaskConsumerAssignmentTokens(state, tokens); err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, err
	}

	snapshot, err := r.Store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if snapshot.Groups[groupID].Revision != expectedGroupRevision {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group changed during v2 handoff preparation")
	}
	leases := make(map[string]ResourceRecoveryTaskEventConsumerLease)
	for consumerID, tasks := range state.Rebalance.Assignment.TasksByConsumer {
		if len(tasks) == 0 { continue }
		lease, exists := snapshot.Leases[groupID][consumerID]
		if !exists || !lease.ExpiresAt.After(time.Now()) {
			return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("assigned consumer %q has no live v2 lease", consumerID)
		}
		leases[consumerID] = lease
	}
	next := cloneResourceRecoveryTaskConsumerGroupState(state)
	next.Revision++
	next.Rebalance.Phase = ResourceRecoveryTaskConsumerRebalanceCommitted
	next.Assignment = cloneResourceRecoveryTaskConsumerAssignment(next.Rebalance.Assignment)
	if err := r.Handoff.CommitHandoff(ctx, snapshot.Revision, next, leases, tokens); err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, err
	}
	return cloneResourceRecoveryTaskConsumerGroupState(next), nil
}

// CommitRecoveryRebalance publishes a ready rebalance while atomically
// taking over any expired leases needed by its target assignment. The caller
// supplies a positive TTL for those expired leases. Live leases retain their
// generation and exact persisted expiry; expired leases advance one generation.
// The new owner set and lease generations become visible in the same CAS.
func (r *ResourceRecoveryTaskConsumerCoordinationRuntimeV2) CommitRecoveryRebalance(
	ctx context.Context,
	expectedGroupRevision uint64,
	groupID string,
	epoch uint64,
	recoveryLeaseTTL time.Duration,
) (ResourceRecoveryTaskConsumerGroupState, error) {
	if r == nil || r.Store == nil || r.Coordinator == nil || r.Handoff == nil {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("incomplete v2 coordination runtime")
	}
	if ctx == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil v2 recovery handoff context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if recoveryLeaseTTL <= 0 { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("recovery lease TTL must be positive") }
	state, ok, err := r.Coordinator.Load(ctx, groupID)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group %q does not exist", groupID) }
	if state.Revision != expectedGroupRevision { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedGroupRevision, state.Revision) }
	if state.Epoch != epoch || state.Rebalance == nil || state.Rebalance.Epoch != epoch { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("stale or missing recovery rebalance epoch") }
	if state.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceReady || countResourceRecoveryTaskConsumerPending(*state.Rebalance) != 0 {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("recovery handoff requires a ready rebalance with no pending revocations")
	}
	snapshot, err := r.Store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if snapshot.Groups[groupID].Revision != expectedGroupRevision { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group changed during recovery handoff preparation") }
	now := time.Now()
	leases := make(map[string]ResourceRecoveryTaskEventConsumerLease)
	tokens := make([]ResourceRecoveryTaskConsumerOwnershipToken, 0)
	for consumerID, tasks := range state.Rebalance.Assignment.TasksByConsumer {
		if len(tasks) == 0 { continue }
		member, exists := state.Members[consumerID]
		if !exists || !member.ExpiresAt.After(now) { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("assigned consumer %q is not a live group member", consumerID) }
		lease, exists := snapshot.Leases[groupID][consumerID]
		if !exists { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("assigned consumer %q has no persisted lease", consumerID) }
		if !lease.ExpiresAt.After(now) {
			if lease.Generation == ^uint64(0) { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer lease generation overflow for %q", consumerID) }
			lease.Generation++
			lease.ExpiresAt = now.Add(recoveryLeaseTTL)
			lease.UpdatedAt = now
		}
		leases[consumerID] = lease
		for _, taskID := range tasks {
			tokens = append(tokens, ResourceRecoveryTaskConsumerOwnershipToken{
				GroupID: groupID, ConsumerID: consumerID, TaskID: taskID,
				AssignmentEpoch: epoch, MemberGeneration: member.Generation,
				LeaseGeneration: lease.Generation,
			})
		}
	}
	next := cloneResourceRecoveryTaskConsumerGroupState(state)
	next.Revision++
	next.Rebalance.Phase = ResourceRecoveryTaskConsumerRebalanceCommitted
	next.Assignment = cloneResourceRecoveryTaskConsumerAssignment(next.Rebalance.Assignment)
	if err := r.Handoff.CommitRecoveryHandoff(ctx, snapshot.Revision, next, leases, tokens); err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, err
	}
	return cloneResourceRecoveryTaskConsumerGroupState(next), nil
}

// OwnershipToken issues a token for a task using the consumer's current
// per-consumer lease. The subsequent CommitFenced call remains authoritative.
func (r *ResourceRecoveryTaskConsumerCoordinationRuntimeV2) OwnershipToken(
	ctx context.Context, groupID, consumerID, taskID string,
) (ResourceRecoveryTaskConsumerOwnershipToken, error) {
	if r == nil || r.Coordinator == nil || r.Leases == nil {
		return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("incomplete v2 coordination runtime")
	}
	state, ok, err := r.Coordinator.Load(ctx, groupID)
	if err != nil { return ResourceRecoveryTaskConsumerOwnershipToken{}, err }
	if !ok { return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("consumer group %q does not exist", groupID) }
	if state.Rebalance == nil || state.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted {
		return ResourceRecoveryTaskConsumerOwnershipToken{}, fmt.Errorf("consumer group assignment is not committed")
	}
	snapshot, err := r.Store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerOwnershipToken{}, err }
	lease, ok := snapshot.Leases[groupID][consumerID]
	if !ok { return ResourceRecoveryTaskConsumerOwnershipToken{}, ErrResourceRecoveryConsumerLeaseLost }
	return NewResourceRecoveryTaskConsumerOwnershipToken(state, lease, taskID)
}
