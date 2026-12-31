package runtime

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// ResourceRecoveryTaskConsumerCoordinationRecoveryReport describes persisted
// state that an operator or a restarted coordinator must reconcile. Recovery
// inspection is deliberately read-only: it never silently deletes owners,
// renews leases or acknowledges revocations.
type ResourceRecoveryTaskConsumerCoordinationRecoveryReport struct {
	Revision uint64
	GroupCount int
	ActiveLeaseCount int
	ExpiredLeaseCount int
	OwnerCount int
	ExpiredOwnerFenceTasks []string
	InFlightRebalanceGroups []string
	PreparingRebalanceCount int
	ReadyRebalanceCount int
}

// Recover validates and inventories the durable v2 snapshot after process
// startup. The returned report is deterministic and does not mutate storage.
func (r *ResourceRecoveryTaskConsumerCoordinationRuntimeV2) Recover(
	ctx context.Context,
) (ResourceRecoveryTaskConsumerCoordinationRecoveryReport, error) {
	if r == nil || r.Store == nil {
		return ResourceRecoveryTaskConsumerCoordinationRecoveryReport{}, fmt.Errorf("incomplete v2 coordination runtime")
	}
	if ctx == nil { return ResourceRecoveryTaskConsumerCoordinationRecoveryReport{}, fmt.Errorf("nil v2 recovery context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerCoordinationRecoveryReport{}, err }
	snapshot, err := r.Store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerCoordinationRecoveryReport{}, err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return ResourceRecoveryTaskConsumerCoordinationRecoveryReport{}, fmt.Errorf("v2 coordination recovery validation failed: %w", err)
	}
	now := time.Now()
	report := ResourceRecoveryTaskConsumerCoordinationRecoveryReport{
		Revision: snapshot.Revision,
		GroupCount: len(snapshot.Groups),
		OwnerCount: len(snapshot.Owners),
		ExpiredOwnerFenceTasks: []string{},
		InFlightRebalanceGroups: []string{},
	}
	for _, leases := range snapshot.Leases {
		for _, lease := range leases {
			if lease.ExpiresAt.After(now) { report.ActiveLeaseCount++ } else { report.ExpiredLeaseCount++ }
		}
	}
	for _, owner := range snapshot.Owners {
		group := snapshot.Groups[owner.GroupID]
		member := group.Members[owner.ConsumerID]
		lease := snapshot.Leases[owner.GroupID][owner.ConsumerID]
		if !member.ExpiresAt.After(now) || !lease.ExpiresAt.After(now) {
			report.ExpiredOwnerFenceTasks = append(report.ExpiredOwnerFenceTasks, owner.GroupID+"/"+owner.TaskID)
		}
	}
	for groupID, group := range snapshot.Groups {
		if group.Rebalance == nil { continue }
		switch group.Rebalance.Phase {
		case ResourceRecoveryTaskConsumerRebalancePreparing:
			report.PreparingRebalanceCount++
			report.InFlightRebalanceGroups = append(report.InFlightRebalanceGroups, groupID)
		case ResourceRecoveryTaskConsumerRebalanceReady:
			report.ReadyRebalanceCount++
			report.InFlightRebalanceGroups = append(report.InFlightRebalanceGroups, groupID)
		}
	}
	sort.Strings(report.ExpiredOwnerFenceTasks)
	sort.Strings(report.InFlightRebalanceGroups)
	return report, nil
}
