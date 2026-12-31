package runtime

import (
	"fmt"
	"sync"
	"strings"
	"testing"
	"time"
)

func TestClaimReadyTasksWithLeasePrioritizesExpiredAndSortsEachClass(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-order", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 5,
		Stages: []TableIncrementalExecutionStage{{Index: 0, Tasks: []TableIncrementalExecutionTask{
			{PlanNodeID: "ready-z"}, {PlanNodeID: "expired-b"}, {PlanNodeID: "ready-a"}, {PlanNodeID: "expired-a"}, {PlanNodeID: "ready-m"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run.mu.Lock()
	for _, id := range []string{"expired-a", "expired-b"} {
		status := &run.snapshot.Tasks[run.taskIndex[id]]
		run.setTaskStateLocked(run.taskIndex[id], TableIncrementalTaskRunning)
		status.Attempt = 1
		status.LeaseOwner = "old-worker"
		status.LeaseToken = 1
		expiredAt := now.Add(-time.Minute)
		status.LeaseExpiresAt = &expiredAt
		run.pushLeaseExpiryLocked(status)
	}
	run.mu.Unlock()

	leases, err := run.ClaimReadyTasksWithLease("batch-worker", time.Minute, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"expired-a", "expired-b", "ready-a", "ready-m"}
	if len(leases) != len(want) {
		t.Fatalf("claimed %d leases, want %d", len(leases), len(want))
	}
	for i, lease := range leases {
		if lease.PlanNodeID != want[i] {
			t.Fatalf("lease[%d]=%q, want %q", i, lease.PlanNodeID, want[i])
		}
		wantToken := uint64(1)
		if strings.HasPrefix(lease.PlanNodeID, "expired-") {
			// Only reclaimed leases advance their per-task attempt token.
			wantToken = 2
		}
		if lease.WorkerID != "batch-worker" || lease.Token != wantToken {
			t.Fatalf("lease[%d] has incorrect ownership/token: %#v, want worker batch-worker token %d", i, lease, wantToken)
		}
	}
	if got := run.Snapshot().Tasks[run.taskIndex["ready-z"]].State; got != TableIncrementalTaskReady {
		t.Fatalf("unselected task state=%q, want ready", got)
	}
}

func TestClaimReadyTasksWithLeaseIsAtomicOnAttemptOverflow(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-overflow", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 2,
		Stages:          []TableIncrementalExecutionStage{{Index: 0, Tasks: []TableIncrementalExecutionTask{{PlanNodeID: "a"}, {PlanNodeID: "b"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	run.mu.Lock()
	run.snapshot.Tasks[run.taskIndex["b"]].Attempt = int(^uint(0) >> 1)
	run.mu.Unlock()
	leases, err := run.ClaimReadyTasksWithLease("worker", time.Minute, 2)
	if err == nil || leases != nil {
		t.Fatalf("leases=%#v err=%v; want atomic rejection", leases, err)
	}
	maxAttempt := int(^uint(0) >> 1)
	for _, task := range run.Snapshot().Tasks {
		wantAttempt := 0
		if task.PlanNodeID == "b" {
			wantAttempt = maxAttempt
		}
		if task.State != TableIncrementalTaskReady || task.Attempt != wantAttempt {
			t.Fatalf("task mutated after rejected batch: %#v; want state ready and attempt %d", task, wantAttempt)
		}
	}
}

func TestClaimReadyTasksWithLeaseValidatesArguments(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("batch-claim-validation", TableIncrementalExecutionSchedule{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		worker   string
		duration time.Duration
		limit    int
	}{
		{"", time.Second, 1}, {"worker", 0, 1}, {"worker", time.Second, 0},
	} {
		if _, err := run.ClaimReadyTasksWithLease(tc.worker, tc.duration, tc.limit); err == nil {
			t.Fatalf("expected validation error for %#v", tc)
		}
	}
}

func TestClaimReadyTasksWithLeaseConcurrentBatchesDoNotDuplicate(t *testing.T) {
	const taskCount = 256
	const workerCount = 8
	tasks := make([]TableIncrementalExecutionTask, 0, taskCount)
	for i := 0; i < taskCount; i++ {
		tasks = append(tasks, TableIncrementalExecutionTask{PlanNodeID: fmt.Sprintf("task-%04d", i)})
	}
	run, err := NewTableIncrementalExecutionRun("batch-claim-concurrent", TableIncrementalExecutionSchedule{
		UniqueTaskCount: taskCount,
		Stages:          []TableIncrementalExecutionStage{{Index: 0, Tasks: tasks}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	claimed := make(map[string]struct{}, taskCount)
	errCh := make(chan error, taskCount+workerCount)
	for worker := 0; worker < workerCount; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			workerID := fmt.Sprintf("worker-%d", worker)
			for {
				leases, claimErr := run.ClaimReadyTasksWithLease(workerID, time.Minute, 7)
				if claimErr != nil {
					errCh <- claimErr
					return
				}
				if len(leases) == 0 {
					return
				}
				mu.Lock()
				for _, lease := range leases {
					if _, exists := claimed[lease.PlanNodeID]; exists {
						errCh <- fmt.Errorf("duplicate claim for %q", lease.PlanNodeID)
					} else {
						claimed[lease.PlanNodeID] = struct{}{}
					}
				}
				mu.Unlock()
			}
		}(worker)
	}
	wg.Wait()
	close(errCh)
	for claimErr := range errCh {
		t.Error(claimErr)
	}
	if len(claimed) != taskCount {
		t.Fatalf("claimed %d unique tasks, want %d", len(claimed), taskCount)
	}
}
