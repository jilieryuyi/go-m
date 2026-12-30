package runtime

import (
	"context"
	"testing"
	"time"
)

func TestCoordinationRuntimeV2RecoveryReportsPersistedWorkWithoutMutation(t *testing.T) {
	store, _, leases, _ := newV2HandoffFixture(t)
	snapshot, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	group := snapshot.Groups["g"]
	group.Epoch = 2
	group.Revision++
	group.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID: "g", Epoch: 2, Phase: ResourceRecoveryTaskConsumerRebalancePreparing,
		PendingRevocations: map[string][]string{"a": {"t2"}},
		AcknowledgedRevocations: map[string][]string{"a": {}},
		GrantsByConsumer: map[string][]string{"a": {"t1"}, "b": {"t2"}},
		Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"a": {"t1"}, "b": {"t2"}}},
	}
	snapshot.Groups["g"] = group
	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 1, ExpiresAt: time.Now().Add(-time.Minute),
	}
	snapshot.Leases["g"] = leases
	snapshot.Revision++
	if err := store.CompareAndSwap(context.Background(), snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	runtime, err := NewResourceRecoveryTaskConsumerCoordinationRuntimeV2(store)
	if err != nil { t.Fatal(err) }
	before, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	report, err := runtime.Recover(context.Background())
	if err != nil { t.Fatal(err) }
	if report.Revision != before.Revision || report.GroupCount != 1 || report.OwnerCount != 2 {
		t.Fatalf("recovery summary = %+v", report)
	}
	if report.ActiveLeaseCount != 1 || report.ExpiredLeaseCount != 1 {
		t.Fatalf("lease counts = active %d expired %d", report.ActiveLeaseCount, report.ExpiredLeaseCount)
	}
	if report.PreparingRebalanceCount != 1 || len(report.InFlightRebalanceGroups) != 1 || report.InFlightRebalanceGroups[0] != "g" {
		t.Fatalf("rebalance recovery summary = %+v", report)
	}
	if len(report.ExpiredOwnerFenceTasks) != 2 {
		t.Fatalf("expired owner fences = %v", report.ExpiredOwnerFenceTasks)
	}
	after, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if after.Revision != before.Revision {
		t.Fatalf("recovery inspection mutated revision: %d -> %d", before.Revision, after.Revision)
	}
}
