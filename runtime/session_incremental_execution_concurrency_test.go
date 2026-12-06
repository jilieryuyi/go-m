package runtime

import (
	"fmt"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// Concurrent workers claim and complete a wide dependency graph through the
// public tracker API. The test checks exactly-once claims and terminal states.
func TestIncrementalExecutionTrackerConcurrentWorkersCompleteDAG(t *testing.T) {
	const roots = 256
	const workers = 12
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, roots*3)}
	for rootIndex := 0; rootIndex < roots; rootIndex++ {
		root := semantic.MemberIdentity{Section: "Concurrent", Member: fmt.Sprintf("Root%d", rootIndex)}
		middle := semantic.MemberIdentity{Section: "Concurrent", Member: fmt.Sprintf("Middle%d", rootIndex)}
		leaf := semantic.MemberIdentity{Section: "Concurrent", Member: fmt.Sprintf("Leaf%d", rootIndex)}
		base := rootIndex * 3
		plan.Steps[base] = IncrementalExecutionStep{
			Index: base,
			Members: []EvaluationPlanMember{{Identity: root}},
		}
		plan.Steps[base+1] = IncrementalExecutionStep{
			Index: base + 1,
			Members: []EvaluationPlanMember{{Identity: middle, Dependencies: []semantic.MemberIdentity{root}}},
		}
		plan.Steps[base+2] = IncrementalExecutionStep{
			Index: base + 2,
			Members: []EvaluationPlanMember{{Identity: leaf, Dependencies: []semantic.MemberIdentity{middle}}},
		}
	}

	tracker := NewIncrementalExecutionTracker(plan)
	claimed := make([]int, len(plan.Steps))
	var claimedMu sync.Mutex
	var workersGroup sync.WaitGroup
	workersGroup.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer workersGroup.Done()
			for {
				index, ok := tracker.StartNext()
				if !ok {
					return
				}
				claimedMu.Lock()
				claimed[index]++
				claimedMu.Unlock()

				// Concurrent observers exercise the snapshot and ready-list
				// locking paths while workers mutate scheduler state.
				_ = tracker.Snapshot()
				_ = tracker.Ready()
				if err := tracker.Complete(index); err != nil {
					t.Errorf("complete step %d: %v", index, err)
					return
				}
			}
		}()
	}
	workersGroup.Wait()

	for index, count := range claimed {
		if count != 1 {
			t.Errorf("step %d claimed %d times, want exactly once", index, count)
		}
	}
	for index, step := range tracker.Snapshot() {
		if step.State != IncrementalStepCompleted {
			t.Errorf("step %d ended in %s, want completed", index, step.State)
		}
	}
}

// Concurrent independent failures and cancellations must not corrupt the
// tracker's shared dependent-closure scratch queue.
func TestIncrementalExecutionTrackerConcurrentFailureAndCancellation(t *testing.T) {
	const branches = 96
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, branches*3)}
	roots := make([]int, branches)
	for branch := 0; branch < branches; branch++ {
		root := semantic.MemberIdentity{Section: "ConcurrentTerminal", Member: fmt.Sprintf("Root%d", branch)}
		child := semantic.MemberIdentity{Section: "ConcurrentTerminal", Member: fmt.Sprintf("Child%d", branch)}
		leaf := semantic.MemberIdentity{Section: "ConcurrentTerminal", Member: fmt.Sprintf("Leaf%d", branch)}
		base := branch * 3
		roots[branch] = base
		plan.Steps[base] = IncrementalExecutionStep{
			Index: base,
			Members: []EvaluationPlanMember{{Identity: root}},
		}
		plan.Steps[base+1] = IncrementalExecutionStep{
			Index: base + 1,
			Members: []EvaluationPlanMember{{Identity: child, Dependencies: []semantic.MemberIdentity{root}}},
		}
		plan.Steps[base+2] = IncrementalExecutionStep{
			Index: base + 2,
			Members: []EvaluationPlanMember{{Identity: leaf, Dependencies: []semantic.MemberIdentity{child}}},
		}
	}

	tracker := NewIncrementalExecutionTracker(plan)
	for _, root := range roots {
		if err := tracker.Start(root); err != nil {
			t.Fatalf("start root %d: %v", root, err)
		}
	}
	var group sync.WaitGroup
	for branch, root := range roots {
		branch, root := branch, root
		group.Add(1)
		go func() {
			defer group.Done()
			if branch%2 == 0 {
				if err := tracker.Fail(root, fmt.Errorf("branch %d failed", branch)); err != nil {
					t.Errorf("fail root %d: %v", root, err)
				}
				return
			}
			if err := tracker.Cancel(root, fmt.Errorf("branch %d canceled", branch)); err != nil {
				t.Errorf("cancel root %d: %v", root, err)
			}
		}()
	}
	group.Wait()

	for branch, root := range roots {
		snapshot := tracker.Snapshot()
		wantRoot := IncrementalStepFailed
		wantReason := fmt.Sprintf("blocked by failed prerequisite step %d", root)
		if branch%2 != 0 {
			wantRoot = IncrementalStepCanceled
			wantReason = fmt.Sprintf("blocked by canceled prerequisite step %d", root)
		}
		if snapshot[root].State != wantRoot {
			t.Errorf("root %d state=%s, want %s", root, snapshot[root].State, wantRoot)
		}
		for _, index := range []int{root + 1, root + 2} {
			if snapshot[index].State != IncrementalStepBlocked {
				t.Errorf("step %d state=%s, want blocked", index, snapshot[index].State)
			}
			if snapshot[index].Error != wantReason {
				t.Errorf("step %d reason=%q, want %q", index, snapshot[index].Error, wantReason)
			}
		}
	}
}
