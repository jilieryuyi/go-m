package runtime

import (
	"fmt"
	"sort"
	"sync"
)

// ResourceRecoveryTaskConsumerRebalancePhase describes the lifecycle of a
// cooperative assignment handoff.
type ResourceRecoveryTaskConsumerRebalancePhase uint8

const (
	ResourceRecoveryTaskConsumerRebalancePreparing ResourceRecoveryTaskConsumerRebalancePhase = iota + 1
	ResourceRecoveryTaskConsumerRebalanceReady
	ResourceRecoveryTaskConsumerRebalanceCommitted
	ResourceRecoveryTaskConsumerRebalanceAborted
)

// ResourceRecoveryTaskConsumerRebalanceSnapshot is a detached view of a
// rebalance transaction. PendingRevocations is keyed by the old owner.
type ResourceRecoveryTaskConsumerRebalanceSnapshot struct {
	GroupID string
	Epoch uint64
	Phase ResourceRecoveryTaskConsumerRebalancePhase
	PendingRevocations map[string][]string
	AcknowledgedRevocations map[string][]string
	GrantsByConsumer map[string][]string
	Assignment ResourceRecoveryTaskConsumerAssignment
}

// ResourceRecoveryTaskConsumerRebalance coordinates the revoke-before-grant
// boundary for one planned assignment. It is an in-process protocol primitive;
// durable epoch fencing must still be enforced by the lease/ownership store.
type ResourceRecoveryTaskConsumerRebalance struct {
	mu sync.Mutex
	groupID string
	epoch uint64
	phase ResourceRecoveryTaskConsumerRebalancePhase
	plan ResourceRecoveryTaskConsumerAssignmentPlan
	pending map[string]map[string]struct{}
	acknowledged map[string]map[string]struct{}
}

// NewResourceRecoveryTaskConsumerRebalance creates a handoff transaction.
// Every task in the plan's Revoke deltas must be acknowledged before Commit
// can publish the new assignment and make grants visible.
func NewResourceRecoveryTaskConsumerRebalance(plan ResourceRecoveryTaskConsumerAssignmentPlan) (*ResourceRecoveryTaskConsumerRebalance, error) {
	if plan.Assignment.GroupID == "" { return nil, fmt.Errorf("rebalance group ID must not be empty") }
	if plan.Assignment.Epoch == 0 { return nil, fmt.Errorf("rebalance epoch must be positive") }
	pending := make(map[string]map[string]struct{})
	acknowledged := make(map[string]map[string]struct{})
	for member, delta := range plan.Deltas {
		if member == "" { return nil, fmt.Errorf("rebalance contains empty consumer ID") }
		for _, task := range delta.Revoke {
			if task == "" { return nil, fmt.Errorf("rebalance contains empty revoked task ID") }
			if pending[member] == nil { pending[member] = make(map[string]struct{}) }
			if acknowledged[member] == nil { acknowledged[member] = make(map[string]struct{}) }
			if _, exists := pending[member][task]; exists { return nil, fmt.Errorf("duplicate revoke for task %q and consumer %q", task, member) }
			pending[member][task] = struct{}{}
		}
	}
	phase := ResourceRecoveryTaskConsumerRebalancePreparing
	if countPendingRevocations(pending) == 0 { phase = ResourceRecoveryTaskConsumerRebalanceReady }
	return &ResourceRecoveryTaskConsumerRebalance{
		groupID: plan.Assignment.GroupID, epoch: plan.Assignment.Epoch,
		phase: phase, plan: cloneResourceRecoveryTaskConsumerAssignmentPlan(plan),
		pending: pending, acknowledged: acknowledged,
	}, nil
}

// AcknowledgeRevoke records that a member has stopped using a task from the
// previous assignment. Repeated acknowledgements are idempotent.
func (r *ResourceRecoveryTaskConsumerRebalance) AcknowledgeRevoke(groupID, memberID, taskID string, epoch uint64) error {
	if r == nil { return fmt.Errorf("nil consumer rebalance") }
	if groupID == "" || memberID == "" || taskID == "" { return fmt.Errorf("group, consumer, and task IDs must not be empty") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if groupID != r.groupID { return fmt.Errorf("rebalance group %q does not match %q", groupID, r.groupID) }
	if epoch != r.epoch { return fmt.Errorf("rebalance epoch %d does not match %d", epoch, r.epoch) }
	if r.phase == ResourceRecoveryTaskConsumerRebalanceCommitted || r.phase == ResourceRecoveryTaskConsumerRebalanceAborted {
		return fmt.Errorf("rebalance is terminal")
	}
	memberTasks := r.pending[memberID]
	if _, ok := memberTasks[taskID]; !ok {
		if _, acknowledged := r.acknowledged[memberID][taskID]; acknowledged { return nil }
		return fmt.Errorf("task %q is not pending revocation from consumer %q", taskID, memberID)
	}
	delete(memberTasks, taskID)
	if r.acknowledged[memberID] == nil { r.acknowledged[memberID] = make(map[string]struct{}) }
	r.acknowledged[memberID][taskID] = struct{}{}
	if countPendingRevocations(r.pending) == 0 { r.phase = ResourceRecoveryTaskConsumerRebalanceReady }
	return nil
}

// Commit atomically advances the in-memory transaction to Committed only
// after all required revocations have been acknowledged.
func (r *ResourceRecoveryTaskConsumerRebalance) Commit(groupID string, epoch uint64) (ResourceRecoveryTaskConsumerAssignment, error) {
	if r == nil { return ResourceRecoveryTaskConsumerAssignment{}, fmt.Errorf("nil consumer rebalance") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if groupID != r.groupID { return ResourceRecoveryTaskConsumerAssignment{}, fmt.Errorf("rebalance group %q does not match %q", groupID, r.groupID) }
	if epoch != r.epoch { return ResourceRecoveryTaskConsumerAssignment{}, fmt.Errorf("rebalance epoch %d does not match %d", epoch, r.epoch) }
	if r.phase == ResourceRecoveryTaskConsumerRebalanceCommitted { return cloneResourceRecoveryTaskConsumerAssignment(r.plan.Assignment), nil }
	if r.phase == ResourceRecoveryTaskConsumerRebalanceAborted { return ResourceRecoveryTaskConsumerAssignment{}, fmt.Errorf("rebalance is aborted") }
	if countPendingRevocations(r.pending) != 0 { return ResourceRecoveryTaskConsumerAssignment{}, fmt.Errorf("cannot commit while %d revocations remain", countPendingRevocations(r.pending)) }
	r.phase = ResourceRecoveryTaskConsumerRebalanceCommitted
	return cloneResourceRecoveryTaskConsumerAssignment(r.plan.Assignment), nil
}

// Grants returns no tasks until the transaction has committed.
func (r *ResourceRecoveryTaskConsumerRebalance) Grants(memberID string) ([]string, error) {
	if r == nil { return nil, fmt.Errorf("nil consumer rebalance") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase != ResourceRecoveryTaskConsumerRebalanceCommitted { return nil, fmt.Errorf("grants are unavailable before rebalance commit") }
	grants, ok := r.plan.Deltas[memberID]
	if !ok { return []string{}, nil }
	return append([]string(nil), grants.Grant...), nil
}

// Abort terminates a transaction before commit. A committed assignment cannot
// be rolled back by this in-memory coordinator.
func (r *ResourceRecoveryTaskConsumerRebalance) Abort(groupID string, epoch uint64) error {
	if r == nil { return fmt.Errorf("nil consumer rebalance") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if groupID != r.groupID || epoch != r.epoch { return fmt.Errorf("rebalance identity mismatch") }
	if r.phase == ResourceRecoveryTaskConsumerRebalanceCommitted { return fmt.Errorf("committed rebalance cannot be aborted") }
	if r.phase == ResourceRecoveryTaskConsumerRebalanceAborted { return nil }
	r.phase = ResourceRecoveryTaskConsumerRebalanceAborted
	return nil
}

// Snapshot returns a detached transaction view.
func (r *ResourceRecoveryTaskConsumerRebalance) Snapshot() ResourceRecoveryTaskConsumerRebalanceSnapshot {
	if r == nil { return ResourceRecoveryTaskConsumerRebalanceSnapshot{} }
	r.mu.Lock()
	defer r.mu.Unlock()
	pending := make(map[string][]string, len(r.pending))
	for member, tasks := range r.pending {
		values := make([]string, 0, len(tasks))
		for task := range tasks { values = append(values, task) }
		sort.Strings(values)
		pending[member] = values
	}
	acknowledged := make(map[string][]string, len(r.plan.Deltas))
	grants := make(map[string][]string, len(r.plan.Deltas))
	for member, delta := range r.plan.Deltas {
		acknowledgedTasks := make([]string, 0, len(r.acknowledged[member]))
		for task := range r.acknowledged[member] { acknowledgedTasks = append(acknowledgedTasks, task) }
		sort.Strings(acknowledgedTasks)
		acknowledged[member] = acknowledgedTasks
		grants[member] = append([]string(nil), delta.Grant...)
	}
	return ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID: r.groupID, Epoch: r.epoch, Phase: r.phase,
		PendingRevocations: pending, AcknowledgedRevocations: acknowledged,
		GrantsByConsumer: grants,
		Assignment: cloneResourceRecoveryTaskConsumerAssignment(r.plan.Assignment),
	}
}

func countPendingRevocations(pending map[string]map[string]struct{}) int {
	total := 0
	for _, tasks := range pending { total += len(tasks) }
	return total
}

func cloneResourceRecoveryTaskConsumerAssignment(in ResourceRecoveryTaskConsumerAssignment) ResourceRecoveryTaskConsumerAssignment {
	out := ResourceRecoveryTaskConsumerAssignment{GroupID: in.GroupID, Epoch: in.Epoch, TasksByConsumer: make(map[string][]string, len(in.TasksByConsumer))}
	for member, tasks := range in.TasksByConsumer { out.TasksByConsumer[member] = append([]string(nil), tasks...) }
	return out
}

func cloneResourceRecoveryTaskConsumerAssignmentPlan(in ResourceRecoveryTaskConsumerAssignmentPlan) ResourceRecoveryTaskConsumerAssignmentPlan {
	out := ResourceRecoveryTaskConsumerAssignmentPlan{
		Assignment: cloneResourceRecoveryTaskConsumerAssignment(in.Assignment),
		Deltas: make(map[string]ResourceRecoveryTaskConsumerAssignmentDelta, len(in.Deltas)),
		MovedTasks: append([]string(nil), in.MovedTasks...),
	}
	for member, delta := range in.Deltas {
		out.Deltas[member] = ResourceRecoveryTaskConsumerAssignmentDelta{
			Revoke: append([]string(nil), delta.Revoke...),
			Grant: append([]string(nil), delta.Grant...),
		}
	}
	return out
}
