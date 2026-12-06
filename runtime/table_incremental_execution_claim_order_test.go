package runtime

import (
	"testing"
	"time"
)

func TestIncrementalExecutionClaimsChooseLexicalMinimumWithoutChangingPriority(t *testing.T) {
	schedule := TableIncrementalExecutionSchedule{
		UniqueTaskCount: 4,
		Stages: []TableIncrementalExecutionStage{{
			Index: 0,
			Tasks: []TableIncrementalExecutionTask{
				{PlanNodeID: "zeta"},
				{PlanNodeID: "beta"},
				{PlanNodeID: "delta"},
				{PlanNodeID: "alpha"},
			},
		}},
	}

	t.Run("legacy claim", func(t *testing.T) {
		run, err := NewTableIncrementalExecutionRun("lexical-legacy", schedule)
		if err != nil { t.Fatal(err) }
		got, ok, err := run.ClaimReadyTask()
		if err != nil || !ok { t.Fatalf("claim = %#v, %v, %v", got, ok, err) }
		if got.PlanNodeID != "alpha" { t.Fatalf("claimed %q, want alpha", got.PlanNodeID) }
	})

	t.Run("expired leases precede ready tasks", func(t *testing.T) {
		run, err := NewTableIncrementalExecutionRun("lexical-lease", schedule)
		if err != nil { t.Fatal(err) }
		first, ok, err := run.ClaimReadyTaskWithLease("worker-a", time.Hour)
		if err != nil || !ok { t.Fatalf("first claim = %#v, %v, %v", first, ok, err) }
		if first.PlanNodeID != "alpha" { t.Fatalf("first claimed %q, want alpha", first.PlanNodeID) }

		// Model a second expired lease as well. The expired class must be
		// considered before ready tasks, and lexical order applies within it.
		run.mu.Lock()
		beta := &run.snapshot.Tasks[run.taskIndex["beta"]]
		run.setTaskStateLocked(run.taskIndex["beta"], TableIncrementalTaskRunning)
		beta.Attempt = 1
		beta.LeaseOwner = "worker-b"
		beta.LeaseToken = 1
		expiredAt := time.Now().UTC().Add(-time.Second)
		beta.LeaseExpiresAt = &expiredAt
		alpha := &run.snapshot.Tasks[run.taskIndex["alpha"]]
		alpha.LeaseExpiresAt = &expiredAt
		run.pushLeaseExpiryLocked(alpha)
		run.pushLeaseExpiryLocked(beta)
		run.mu.Unlock()

		reclaimed, ok, err := run.ClaimReadyTaskWithLease("worker-c", time.Hour)
		if err != nil || !ok { t.Fatalf("reclaim = %#v, %v, %v", reclaimed, ok, err) }
		if reclaimed.PlanNodeID != "alpha" {
			t.Fatalf("reclaimed %q, want lexical minimum expired task alpha", reclaimed.PlanNodeID)
		}
		if reclaimed.Token <= first.Token { t.Fatalf("fencing token did not advance: first=%d next=%d", first.Token, reclaimed.Token) }
	})
}
