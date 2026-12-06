package runtime

import (
	"testing"
	"time"
)

func TestClaimReadyTasksWithLeasePrioritizesExpiredAndSortsEachClass(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-order", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 5,
		Stages: []TableIncrementalExecutionStage{{Index: 0, Tasks: []TableIncrementalExecutionTask{
			{PlanNodeID:"ready-z"}, {PlanNodeID:"expired-b"}, {PlanNodeID:"ready-a"}, {PlanNodeID:"expired-a"}, {PlanNodeID:"ready-m"},
		}}},
	})
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	run.mu.Lock()
	for _, id := range []string{"expired-a", "expired-b"} {
		status := &run.snapshot.Tasks[run.taskIndex[id]]
		status.State = TableIncrementalTaskRunning
		status.Attempt = 1
		status.LeaseOwner = "old-worker"
		status.LeaseToken = 1
		expiredAt := now.Add(-time.Minute)
		status.LeaseExpiresAt = &expiredAt
	}
	run.mu.Unlock()

	leases, err := run.ClaimReadyTasksWithLease("batch-worker", time.Minute, 4)
	if err != nil { t.Fatal(err) }
	want := []string{"expired-a", "expired-b", "ready-a", "ready-m"}
	if len(leases) != len(want) { t.Fatalf("claimed %d leases, want %d", len(leases), len(want)) }
	for i, lease := range leases {
		if lease.PlanNodeID != want[i] { t.Fatalf("lease[%d]=%q, want %q", i, lease.PlanNodeID, want[i]) }
		if lease.WorkerID != "batch-worker" || lease.Token != 2 { t.Fatalf("lease[%d] has incorrect ownership/token: %#v", i, lease) }
	}
	if got := run.Snapshot().Tasks[run.taskIndex["ready-z"]].State; got != TableIncrementalTaskReady {
		t.Fatalf("unselected task state=%q, want ready", got)
	}
}

func TestClaimReadyTasksWithLeaseIsAtomicOnAttemptOverflow(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-overflow", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 2,
		Stages: []TableIncrementalExecutionStage{{Index: 0, Tasks: []TableIncrementalExecutionTask{{PlanNodeID:"a"},{PlanNodeID:"b"}}}},
	})
	if err != nil { t.Fatal(err) }
	run.mu.Lock()
	run.snapshot.Tasks[run.taskIndex["b"]].Attempt = int(^uint(0)>>1)
	run.mu.Unlock()
	leases, err := run.ClaimReadyTasksWithLease("worker", time.Minute, 2)
	if err == nil || leases != nil { t.Fatalf("leases=%#v err=%v; want atomic rejection", leases, err) }
	for _, task := range run.Snapshot().Tasks {
		if task.State != TableIncrementalTaskReady || task.Attempt != 0 {
			t.Fatalf("task mutated after rejected batch: %#v", task)
		}
	}
}

func TestClaimReadyTasksWithLeaseValidatesArguments(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-validation", TableIncrementalExecutionSchedule{})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{worker string; duration time.Duration; limit int}{
		{"", time.Second, 1}, {"worker", 0, 1}, {"worker", time.Second, 0},
	} {
		if _, err := run.ClaimReadyTasksWithLease(tc.worker, tc.duration, tc.limit); err == nil {
			t.Fatalf("expected validation error for %#v", tc)
		}
	}
}
