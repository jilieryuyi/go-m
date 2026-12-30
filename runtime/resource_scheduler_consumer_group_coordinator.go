package runtime

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// ResourceRecoveryTaskConsumerGroupCoordinator applies cooperative rebalance
// transitions through the durable group-state CAS boundary. A new coordinator
// instance can resume an in-flight transition by loading the same group state.
type ResourceRecoveryTaskConsumerGroupCoordinator struct {
	store ResourceRecoveryTaskConsumerGroupStateStore
}

func NewResourceRecoveryTaskConsumerGroupCoordinator(store ResourceRecoveryTaskConsumerGroupStateStore) (*ResourceRecoveryTaskConsumerGroupCoordinator, error) {
	if store == nil { return nil, fmt.Errorf("nil consumer group state store") }
	return &ResourceRecoveryTaskConsumerGroupCoordinator{store:store}, nil
}

func cloneResourceRecoveryTaskConsumerRebalanceSnapshot(in ResourceRecoveryTaskConsumerRebalanceSnapshot) ResourceRecoveryTaskConsumerRebalanceSnapshot {
	out := in
	out.PendingRevocations = make(map[string][]string, len(in.PendingRevocations))
	for member, tasks := range in.PendingRevocations {
		out.PendingRevocations[member] = append([]string(nil), tasks...)
	}
	out.AcknowledgedRevocations = make(map[string][]string, len(in.AcknowledgedRevocations))
	for member, tasks := range in.AcknowledgedRevocations {
		out.AcknowledgedRevocations[member] = append([]string(nil), tasks...)
	}
	out.GrantsByConsumer = make(map[string][]string, len(in.GrantsByConsumer))
	for member, tasks := range in.GrantsByConsumer {
		out.GrantsByConsumer[member] = append([]string(nil), tasks...)
	}
	out.Assignment = cloneResourceRecoveryTaskConsumerAssignment(in.Assignment)
	return out
}

func countResourceRecoveryTaskConsumerPending(snapshot ResourceRecoveryTaskConsumerRebalanceSnapshot) int {
	total := 0
	for _, tasks := range snapshot.PendingRevocations { total += len(tasks) }
	return total
}

func (c *ResourceRecoveryTaskConsumerGroupCoordinator) Load(ctx context.Context, groupID string) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if c == nil || c.store == nil { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group coordinator") }
	return c.store.Load(ctx, groupID)
}

// Begin persists Preparing/Ready before any revoke is acknowledged. The
// assignment epoch must be exactly the next group epoch.
func (c *ResourceRecoveryTaskConsumerGroupCoordinator) Begin(ctx context.Context, expectedRevision uint64, plan ResourceRecoveryTaskConsumerAssignmentPlan) (ResourceRecoveryTaskConsumerGroupState, error) {
	if c == nil || c.store == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil consumer group coordinator") }
	transaction, err := NewResourceRecoveryTaskConsumerRebalance(plan)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	snapshot := transaction.Snapshot()
	current, exists, err := c.store.Load(ctx, snapshot.GroupID)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	actualRevision := uint64(0)
	if exists { actualRevision = current.Revision }
	if actualRevision != expectedRevision { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, actualRevision) }
	if current.Rebalance != nil && current.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted && current.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceAborted {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group already has an active rebalance")
	}
	if snapshot.Epoch != current.Epoch+1 { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance epoch %d must equal next group epoch %d", snapshot.Epoch, current.Epoch+1) }
	current.GroupID = snapshot.GroupID
	current.Revision = expectedRevision+1
	current.Epoch = snapshot.Epoch
	current.UpdatedAt = time.Now()
	if current.Members == nil { current.Members = make(map[string]ResourceRecoveryTaskConsumerGroupMember) }
	current.Rebalance = &snapshot
	if err := c.store.CompareAndSwap(ctx, expectedRevision, current); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	return cloneResourceRecoveryTaskConsumerGroupState(current), nil
}

// AcknowledgeRevoke durably records one completed revoke. Duplicate acknowledgments
// are idempotent, including after the group process has restarted.
func (c *ResourceRecoveryTaskConsumerGroupCoordinator) AcknowledgeRevoke(ctx context.Context, expectedRevision uint64, groupID, memberID, taskID string, epoch uint64) (ResourceRecoveryTaskConsumerGroupState, error) {
	if c == nil || c.store == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil consumer group coordinator") }
	state, exists, err := c.store.Load(ctx, groupID)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if !exists { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group %q does not exist", groupID) }
	if state.Epoch != epoch { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group epoch %d does not match %d", state.Epoch, epoch) }
	snapshot := state.Rebalance
	if snapshot == nil || snapshot.Epoch != epoch { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance epoch mismatch") }
	// A caller may have lost the CAS response after the acknowledgement was
	// durably committed. Recognize that exact operation before enforcing the
	// expected revision so retrying with its original revision is idempotent.
	if state.Revision != expectedRevision {
		if snapshot.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted &&
			snapshot.Phase != ResourceRecoveryTaskConsumerRebalanceAborted {
			for _, acknowledged := range snapshot.AcknowledgedRevocations[memberID] {
				if acknowledged == taskID { return cloneResourceRecoveryTaskConsumerGroupState(state), nil }
				}
		}
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, state.Revision)
	}

	if snapshot.Phase == ResourceRecoveryTaskConsumerRebalanceCommitted || snapshot.Phase == ResourceRecoveryTaskConsumerRebalanceAborted {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance is terminal")
	}
	tasks, ok := snapshot.PendingRevocations[memberID]
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer %q has no pending revocations", memberID) }
	index := sort.SearchStrings(tasks, taskID)
	if index == len(tasks) || tasks[index] != taskID {
		for _, acknowledged := range snapshot.AcknowledgedRevocations[memberID] {
			if acknowledged == taskID { return cloneResourceRecoveryTaskConsumerGroupState(state), nil }
		}
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("task %q is not a pending or acknowledged revoke for consumer %q", taskID, memberID)
	}
	tasks = append(tasks[:index], tasks[index+1:]...)
	snapshot.PendingRevocations[memberID] = tasks
	snapshot.AcknowledgedRevocations[memberID] = append(snapshot.AcknowledgedRevocations[memberID], taskID)
	sort.Strings(snapshot.AcknowledgedRevocations[memberID])
	if countResourceRecoveryTaskConsumerPending(*snapshot) == 0 { snapshot.Phase = ResourceRecoveryTaskConsumerRebalanceReady }
	return c.saveNext(ctx, expectedRevision, state)
}

// Commit is the only operation that publishes the target assignment. No grant
// can be read from a Preparing or Ready transaction.
func (c *ResourceRecoveryTaskConsumerGroupCoordinator) Commit(ctx context.Context, expectedRevision uint64, groupID string, epoch uint64) (ResourceRecoveryTaskConsumerGroupState, error) {
	state, err := c.loadExpected(ctx, expectedRevision, groupID, epoch)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if state.Rebalance == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group has no rebalance") }
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceCommitted { return cloneResourceRecoveryTaskConsumerGroupState(state), nil }
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceAborted { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance is aborted") }
	if countResourceRecoveryTaskConsumerPending(*state.Rebalance) != 0 { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("cannot commit while %d revocations remain", countResourceRecoveryTaskConsumerPending(*state.Rebalance)) }
	state.Rebalance.Phase = ResourceRecoveryTaskConsumerRebalanceCommitted
	state.Assignment = cloneResourceRecoveryTaskConsumerAssignment(state.Rebalance.Assignment)
	return c.saveNext(ctx, expectedRevision, state)
}

func (c *ResourceRecoveryTaskConsumerGroupCoordinator) Abort(ctx context.Context, expectedRevision uint64, groupID string, epoch uint64) (ResourceRecoveryTaskConsumerGroupState, error) {
	state, err := c.loadExpected(ctx, expectedRevision, groupID, epoch)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if state.Rebalance == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group has no rebalance") }
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceCommitted { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("committed rebalance cannot be aborted") }
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceAborted { return cloneResourceRecoveryTaskConsumerGroupState(state), nil }
	state.Rebalance.Phase = ResourceRecoveryTaskConsumerRebalanceAborted
	return c.saveNext(ctx, expectedRevision, state)
}

// Grants is deliberately read-only and is gated by the durable Committed phase.
func (c *ResourceRecoveryTaskConsumerGroupCoordinator) Grants(ctx context.Context, groupID, memberID string, epoch uint64) ([]string, error) {
	state, ok, err := c.Load(ctx, groupID)
	if err != nil { return nil, err }
	if !ok || state.Rebalance == nil { return nil, fmt.Errorf("consumer group has no rebalance") }
	if state.Epoch != epoch || state.Rebalance.Epoch != epoch { return nil, fmt.Errorf("stale assignment epoch") }
	if state.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted { return nil, fmt.Errorf("grants are unavailable before durable commit") }
	grants, ok := state.Rebalance.GrantsByConsumer[memberID]
	if !ok { return []string{}, nil }
	return append([]string(nil), grants...), nil
}

func (c *ResourceRecoveryTaskConsumerGroupCoordinator) loadExpected(ctx context.Context, expectedRevision uint64, groupID string, epoch uint64) (ResourceRecoveryTaskConsumerGroupState, error) {
	if c == nil || c.store == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil consumer group coordinator") }
	state, ok, err := c.store.Load(ctx, groupID)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group %q does not exist", groupID) }
	if state.Revision != expectedRevision { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, state.Revision) }
	if state.Epoch != epoch { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group epoch %d does not match %d", state.Epoch, epoch) }
	if state.Rebalance == nil || state.Rebalance.Epoch != epoch { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance epoch mismatch") }
	return state, nil
}

func (c *ResourceRecoveryTaskConsumerGroupCoordinator) saveNext(ctx context.Context, expectedRevision uint64, state ResourceRecoveryTaskConsumerGroupState) (ResourceRecoveryTaskConsumerGroupState, error) {
	state.Revision = expectedRevision+1
	state.UpdatedAt = time.Now()
	if err := c.store.CompareAndSwap(ctx, expectedRevision, state); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	return cloneResourceRecoveryTaskConsumerGroupState(state), nil
}

 
// CommitFenced activates every target task-owner token before publishing the
// committed assignment. Grants remain unavailable until the subsequent group
// state CAS succeeds. Activation is idempotent, so a caller can retry after a
// crash between activation and assignment publication.
func (c *ResourceRecoveryTaskConsumerGroupCoordinator) CommitFenced(
	ctx context.Context,
	expectedRevision uint64,
	groupID string,
	epoch uint64,
	tokens []ResourceRecoveryTaskConsumerOwnershipToken,
	activator ResourceRecoveryTaskConsumerOwnershipActivator,
) (ResourceRecoveryTaskConsumerGroupState, error) {
	if c == nil || c.store == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil consumer group coordinator") }
	if activator == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("nil ownership activator") }
	state, err := c.loadExpected(ctx, expectedRevision, groupID, epoch)
	if err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	if state.Rebalance == nil { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("consumer group has no rebalance") }
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceCommitted {
		return cloneResourceRecoveryTaskConsumerGroupState(state), nil
	}
	if state.Rebalance.Phase == ResourceRecoveryTaskConsumerRebalanceAborted { return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("rebalance is aborted") }
	if countResourceRecoveryTaskConsumerPending(*state.Rebalance) != 0 {
		return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("cannot commit while %d revocations remain", countResourceRecoveryTaskConsumerPending(*state.Rebalance))
	}
	if err := validateResourceRecoveryTaskConsumerAssignmentTokens(state, tokens); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, err }
	// Sort to make activation order deterministic. Partial activation is safe:
	// no grants are published, and retrying the same tokens is idempotent.
	ordered := append([]ResourceRecoveryTaskConsumerOwnershipToken(nil), tokens...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].TaskID != ordered[j].TaskID { return ordered[i].TaskID < ordered[j].TaskID }
		return ordered[i].ConsumerID < ordered[j].ConsumerID
	})
	for _, token := range ordered {
		if err := activator.ActivateOwnership(ctx, token); err != nil {
			return ResourceRecoveryTaskConsumerGroupState{}, fmt.Errorf("activate ownership for task %q: %w", token.TaskID, err)
		}
	}
	state.Rebalance.Phase = ResourceRecoveryTaskConsumerRebalanceCommitted
	state.Assignment = cloneResourceRecoveryTaskConsumerAssignment(state.Rebalance.Assignment)
	return c.saveNext(ctx, expectedRevision, state)
}

func validateResourceRecoveryTaskConsumerAssignmentTokens(
	state ResourceRecoveryTaskConsumerGroupState,
	tokens []ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if state.Rebalance == nil { return fmt.Errorf("consumer group has no rebalance") }
	assignment := state.Rebalance.Assignment
	expected := make(map[string]string)
	for consumerID, tasks := range assignment.TasksByConsumer {
		member, ok := state.Members[consumerID]
		if !ok || member.ConsumerID != consumerID || member.Generation == 0 || !member.ExpiresAt.After(time.Now()) {
			return fmt.Errorf("target consumer %q is not a live group member", consumerID)
		}
		for _, taskID := range tasks {
			if taskID == "" { return fmt.Errorf("target assignment contains empty task ID") }
			if previous, exists := expected[taskID]; exists {
				return fmt.Errorf("task %q is assigned to both %q and %q", taskID, previous, consumerID)
			}
			expected[taskID] = consumerID
		}
	}
	if len(tokens) != len(expected) { return fmt.Errorf("ownership token count %d does not match target task count %d", len(tokens), len(expected)) }
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
		if token.GroupID != state.GroupID || token.AssignmentEpoch != state.Rebalance.Epoch {
			return fmt.Errorf("ownership token for task %q has mismatched group or assignment epoch", token.TaskID)
		}
		consumerID, ok := expected[token.TaskID]
		if !ok || consumerID != token.ConsumerID { return fmt.Errorf("ownership token consumer does not match target assignment for task %q", token.TaskID) }
		if _, duplicate := seen[token.TaskID]; duplicate { return fmt.Errorf("duplicate ownership token for task %q", token.TaskID) }
		member := state.Members[consumerID]
		if token.MemberGeneration != member.Generation { return fmt.Errorf("ownership token member generation mismatch for consumer %q", consumerID) }
		seen[token.TaskID] = struct{}{}
	}
	return nil
}
