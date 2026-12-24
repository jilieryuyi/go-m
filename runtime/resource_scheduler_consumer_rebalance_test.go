package runtime

import (
	"reflect"
	"testing"
)

func TestConsumerRebalanceRequiresAllRevocationsBeforeGrant(t *testing.T) {
	previous := &ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 1, TasksByConsumer: map[string][]string{
		"a": {"t1", "t2", "t3", "t4"}, "b": {"t5", "t6", "t7", "t8"},
	}}
	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 2, []string{"a", "b", "c"}, []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"}, previous)
	if err != nil { t.Fatal(err) }
	rebalance, err := NewResourceRecoveryTaskConsumerRebalance(plan)
	if err != nil { t.Fatal(err) }
	if _, err := rebalance.Grants("c"); err == nil { t.Fatal("grant visible before commit") }
	if _, err := rebalance.Commit("g", 2); err == nil { t.Fatal("commit succeeded with pending revocations") }
	snapshot := rebalance.Snapshot()
	if snapshot.Phase != ResourceRecoveryTaskConsumerRebalancePreparing { t.Fatalf("phase=%v", snapshot.Phase) }
	for member, tasks := range snapshot.PendingRevocations {
		for _, task := range tasks {
			if err := rebalance.AcknowledgeRevoke("g", member, task, 2); err != nil { t.Fatalf("ack %s/%s: %v", member, task, err) }
			if err := rebalance.AcknowledgeRevoke("g", member, task, 2); err != nil { t.Fatalf("duplicate ack %s/%s: %v", member, task, err) }
		}
	}
	readySnapshot := rebalance.Snapshot()
	if readySnapshot.Phase != ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("phase=%v, want ready", readySnapshot.Phase) }
	for member, tasks := range snapshot.PendingRevocations {
		got := readySnapshot.AcknowledgedRevocations[member]
		if !reflect.DeepEqual(got, tasks) { t.Fatalf("acknowledged revocations for %s = %v, want %v", member, got, tasks) }
	}
	assignment, err := rebalance.Commit("g", 2)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(assignment.TasksByConsumer, plan.Assignment.TasksByConsumer) { t.Fatalf("assignment=%v, want %v", assignment.TasksByConsumer, plan.Assignment.TasksByConsumer) }
	grants, err := rebalance.Grants("c")
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(grants, plan.Deltas["c"].Grant) { t.Fatalf("grants=%v, want %v", grants, plan.Deltas["c"].Grant) }
	if err := rebalance.Abort("g", 2); err == nil { t.Fatal("committed rebalance was aborted") }
}

func TestConsumerRebalanceRejectsWrongIdentityAndUnexpectedAck(t *testing.T) {
	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 1, []string{"a"}, []string{"t"}, nil)
	if err != nil { t.Fatal(err) }
	r, err := NewResourceRecoveryTaskConsumerRebalance(plan)
	if err != nil { t.Fatal(err) }
	if err := r.AcknowledgeRevoke("other", "a", "t", 1); err == nil { t.Fatal("wrong group accepted") }
	if err := r.AcknowledgeRevoke("g", "a", "t", 2); err == nil { t.Fatal("wrong epoch accepted") }
	if err := r.AcknowledgeRevoke("g", "a", "unknown", 1); err == nil { t.Fatal("unexpected task accepted") }
	if _, err := r.Commit("g", 2); err == nil { t.Fatal("wrong epoch committed") }
}

func TestConsumerRebalanceAbortIsTerminal(t *testing.T) {
	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 3, []string{"a"}, []string{"t"}, nil)
	if err != nil { t.Fatal(err) }
	r, err := NewResourceRecoveryTaskConsumerRebalance(plan)
	if err != nil { t.Fatal(err) }
	if err := r.Abort("g", 3); err != nil { t.Fatal(err) }
	if _, err := r.Commit("g", 3); err == nil { t.Fatal("aborted transaction committed") }
	if err := r.AcknowledgeRevoke("g", "a", "t", 3); err == nil { t.Fatal("aborted transaction accepted acknowledgement") }
}
