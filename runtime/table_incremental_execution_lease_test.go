package runtime

import (
	"errors"
	"testing"
	"time"
)

func TestIncrementalExecutionTaskLeaseFencesExpiredWorker(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("lease-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	first, ok, err := run.ClaimReadyTaskWithLease("worker-a", 20*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("first claim = %#v, %v, %v", first, ok, err)
	}
	if first.Token == 0 || first.WorkerID != "worker-a" {
		t.Fatalf("invalid first lease: %#v", first)
	}

	renewed, err := run.RenewTaskLease(first, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !renewed.ExpiresAt.After(first.ExpiresAt) {
		t.Fatalf("renewed expiry %v did not advance past %v", renewed.ExpiresAt, first.ExpiresAt)
	}

	// Let the renewed lease expire, then verify ownership transfer increments
	// the fencing token and makes the old worker permanently stale.
	time.Sleep(time.Until(renewed.ExpiresAt) + 5*time.Millisecond)
	second, ok, err := run.ClaimReadyTaskWithLease("worker-b", time.Second)
	if err != nil || !ok {
		t.Fatalf("reclaim = %#v, %v, %v", second, ok, err)
	}
	if second.PlanNodeID != first.PlanNodeID || second.Token <= first.Token {
		t.Fatalf("reclaimed lease did not advance fencing token: first=%#v second=%#v", first, second)
	}
	if err := run.CompleteTaskWithLease(first, nil); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
		t.Fatalf("stale worker completion error = %v, want fenced", err)
	}
	if err := run.CompleteTask(first.PlanNodeID, nil); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
		t.Fatalf("legacy completion bypass error = %v, want fenced", err)
	}
	if err := run.CompleteTaskWithLease(second, nil); err != nil {
		t.Fatal(err)
	}
	if err := validateIncrementalRunSnapshot(run.Snapshot()); err != nil {
		t.Fatalf("completed run snapshot is invalid: %v", err)
	}
}

func TestIncrementalExecutionTaskLeaseRejectsExpiredCompletion(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("lease-expired", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", 15*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim = %#v, %v, %v", lease, ok, err)
	}
	time.Sleep(time.Until(lease.ExpiresAt) + 5*time.Millisecond)
	if err := run.CompleteTaskWithLease(lease, nil); !errors.Is(err, ErrTableIncrementalTaskLeaseExpired) {
		t.Fatalf("expired completion error = %v, want expired", err)
	}
	reclaimed, ok, err := run.ClaimReadyTaskWithLease("worker-2", time.Second)
	if err != nil || !ok {
		t.Fatalf("reclaim = %#v, %v, %v", reclaimed, ok, err)
	}
	if err := run.CompleteTaskWithLease(reclaimed, nil); err != nil {
		t.Fatal(err)
	}
}

func TestIncrementalExecutionTaskLeaseRequiresValidArguments(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("lease-args", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := run.ClaimReadyTaskWithLease("", time.Second); err == nil || ok {
		t.Fatal("empty worker ID should be rejected")
	}
	if _, ok, err := run.ClaimReadyTaskWithLease("worker", 0); err == nil || ok {
		t.Fatal("non-positive lease duration should be rejected")
	}
}

func TestIncrementalExecutionTaskLeaseSnapshotRecoveryClearsOldOwner(t *testing.T) {
	schedule := incrementalTestSchedule()
	run, err := NewTableIncrementalExecutionRun("lease-recovery", schedule)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := run.ClaimReadyTaskWithLease("worker-before-restart", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim = %#v, %v, %v", lease, ok, err)
	}
	snapshot := run.Snapshot()
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		t.Fatalf("leased snapshot is invalid: %v", err)
	}
	restored, err := RestoreTableIncrementalExecutionRun(snapshot, schedule, TableIncrementalExecutionRecoveryOptions{RecoverRunningTasks:true})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range restored.Snapshot().Tasks {
		if task.PlanNodeID == lease.PlanNodeID {
			if task.State != TableIncrementalTaskReady || task.LeaseOwner != "" || task.LeaseToken != 0 || task.LeaseExpiresAt != nil {
				t.Fatalf("recovered task retained old lease: %#v", task)
			}
			return
		}
	}
	t.Fatalf("restored task %q not found", lease.PlanNodeID)
}
