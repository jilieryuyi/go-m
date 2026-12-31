package runtime

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// randomIncrementalDAG builds a deterministic acyclic plan. Every edge points
// from a lower index to a higher index, so the generated graph is topological.
func randomIncrementalDAG(seed int64, count int) (IncrementalExecutionPlan, [][]int) {
	rng := rand.New(rand.NewSource(seed))
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, count)}
	dependents := make([][]int, count)
	identities := make([]semantic.MemberIdentity, count)
	for i := range identities {
		identities[i] = semantic.MemberIdentity{Section: "RandomDAG", Member: fmt.Sprintf("N%d", i)}
	}
	for index := 0; index < count; index++ {
		dependencies := make([]semantic.MemberIdentity, 0)
		for prerequisite := 0; prerequisite < index; prerequisite++ {
			// A fixed density plus occasional dense layers exercises both sparse
			// chains and high fan-in/fan-out converging dependency structures.
			if rng.Intn(100) < 14 || (index%17 == 0 && rng.Intn(100) < 45) {
				dependencies = append(dependencies, identities[prerequisite])
				dependents[prerequisite] = append(dependents[prerequisite], index)
			}
		}
		plan.Steps[index] = IncrementalExecutionStep{
			Index: index,
			Members: []EvaluationPlanMember{{Identity: identities[index], Dependencies: dependencies}},
		}
	}
	return plan, dependents
}

// referenceDependentClosure uses a simple visited-set traversal as an oracle,
// independent of the tracker's queue and state transitions.
func referenceDependentClosure(dependents [][]int, root int) []bool {
	blocked := make([]bool, len(dependents))
	queue := []int{root}
	blocked[root] = true
	for head := 0; head < len(queue); head++ {
		for _, next := range dependents[queue[head]] {
			if blocked[next] {
				continue
			}
			blocked[next] = true
			queue = append(queue, next)
		}
	}
	blocked[root] = false
	return blocked
}

func randomRootStep(plan IncrementalExecutionPlan, seed int64) int {
	roots := make([]int, 0)
	for index, step := range plan.Steps {
		if len(step.Members) == 0 || len(step.Members[0].Dependencies) == 0 {
			roots = append(roots, index)
		}
	}
	if len(roots) == 0 {
		return 0
	}
	rng := rand.New(rand.NewSource(seed))
	return roots[rng.Intn(len(roots))]
}

func TestIncrementalExecutionTrackerRandomDAGCompletion(t *testing.T) {
	for seed := int64(0); seed < 80; seed++ {
		count := 8 + int(seed%73)
		plan, _ := randomIncrementalDAG(seed+1000, count)
		tracker := NewIncrementalExecutionTracker(plan)
		completed := make([]bool, count)
		completedCount := 0
		for {
			index, ok := tracker.StartNext()
			if !ok {
				break
			}
			if completed[index] {
				t.Fatalf("seed %d: step %d claimed twice", seed, index)
			}
			for _, prerequisite := range tracker.Snapshot()[index].Prerequisites {
				if !completed[prerequisite] {
					t.Fatalf("seed %d: step %d started before prerequisite %d", seed, index, prerequisite)
				}
			}
			if err := tracker.Complete(index); err != nil {
				t.Fatalf("seed %d: complete step %d: %v", seed, index, err)
			}
			completed[index] = true
			completedCount++
		}
		if completedCount != count {
			t.Fatalf("seed %d: completed %d of %d steps", seed, completedCount, count)
		}
		for index, step := range tracker.Snapshot() {
			if step.State != IncrementalStepCompleted {
				t.Fatalf("seed %d: step %d ended in %s", seed, index, step.State)
			}
		}
	}
}

func TestIncrementalExecutionTrackerRandomDAGFailureClosureMatchesReference(t *testing.T) {
	for seed := int64(0); seed < 120; seed++ {
		count := 10 + int(seed%91)
		plan, dependents := randomIncrementalDAG(seed+9000, count)
		root := randomRootStep(plan, seed+30000)
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(root); err != nil {
			t.Fatalf("seed %d: start root %d: %v", seed, root, err)
		}
		if err := tracker.Fail(root, fmt.Errorf("seed %d failure", seed)); err != nil {
			t.Fatalf("seed %d: fail root %d: %v", seed, root, err)
		}
		wantBlocked := referenceDependentClosure(dependents, root)
		for index, step := range tracker.Snapshot() {
			if index == root {
				if step.State != IncrementalStepFailed {
					t.Fatalf("seed %d: root %d state=%s, want failed", seed, root, step.State)
				}
				continue
			}
			if wantBlocked[index] && step.State != IncrementalStepBlocked {
				t.Fatalf("seed %d: reachable step %d state=%s, want blocked", seed, index, step.State)
			}
			if !wantBlocked[index] && step.State == IncrementalStepBlocked {
				t.Fatalf("seed %d: unrelated step %d was blocked", seed, index)
			}
			if wantBlocked[index] && step.Error != fmt.Sprintf("blocked by failed prerequisite step %d", root) {
				t.Fatalf("seed %d: step %d error=%q", seed, index, step.Error)
			}
		}
		if index, ok := tracker.StartNext(); ok {
			if wantBlocked[index] || index == root {
				t.Fatalf("seed %d: blocked work %d was returned by StartNext", seed, index)
			}
		}
	}
}

func TestIncrementalExecutionTrackerRandomDAGIndependentRootsRemainRunnable(t *testing.T) {
	for seed := int64(0); seed < 40; seed++ {
		plan, dependents := randomIncrementalDAG(seed+17000, 64)
		root := randomRootStep(plan, seed+40000)
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(root); err != nil {
			t.Fatalf("seed %d: start root %d: %v", seed, root, err)
		}
		if err := tracker.Fail(root, fmt.Errorf("root failed")); err != nil {
			t.Fatalf("seed %d: fail root %d: %v", seed, root, err)
		}
		blocked := referenceDependentClosure(dependents, root)
		for index, step := range tracker.Snapshot() {
			if index == root || blocked[index] {
				continue
			}
			if len(step.Prerequisites) == 0 && step.State != IncrementalStepReady {
				t.Fatalf("seed %d: independent root %d state=%s, want ready", seed, index, step.State)
			}
		}
	}
}


func randomDistinctRootSteps(plan IncrementalExecutionPlan, seed int64) (int, int, bool) {
	roots := make([]int, 0)
	for index, step := range plan.Steps {
		if len(step.Members) == 0 || len(step.Members[0].Dependencies) == 0 {
			roots = append(roots, index)
		}
	}
	if len(roots) < 2 {
		return 0, 0, false
	}
	rng := rand.New(rand.NewSource(seed))
	first := rng.Intn(len(roots))
	second := rng.Intn(len(roots) - 1)
	if second >= first {
		second++
	}
	return roots[first], roots[second], true
}

func TestIncrementalExecutionTrackerRandomDAGMixedFailureCancellationUnion(t *testing.T) {
	for seed := int64(0); seed < 100; seed++ {
		plan, dependents := randomIncrementalDAG(seed+51000, 24+int(seed%72))
		failedRoot, canceledRoot, ok := randomDistinctRootSteps(plan, seed+71000)
		if !ok {
			t.Fatalf("seed %d: expected at least two independent roots", seed)
		}
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(failedRoot); err != nil {
			t.Fatalf("seed %d: start failed root %d: %v", seed, failedRoot, err)
		}
		if err := tracker.Start(canceledRoot); err != nil {
			t.Fatalf("seed %d: start canceled root %d: %v", seed, canceledRoot, err)
		}
		if err := tracker.Fail(failedRoot, fmt.Errorf("failure seed %d", seed)); err != nil {
			t.Fatalf("seed %d: fail root %d: %v", seed, failedRoot, err)
		}
		if err := tracker.Cancel(canceledRoot, fmt.Errorf("cancel seed %d", seed)); err != nil {
			t.Fatalf("seed %d: cancel root %d: %v", seed, canceledRoot, err)
		}

		failedClosure := referenceDependentClosure(dependents, failedRoot)
		canceledClosure := referenceDependentClosure(dependents, canceledRoot)
		got := tracker.Snapshot()
		for index, step := range got {
			switch {
			case index == failedRoot:
				if step.State != IncrementalStepFailed {
					t.Errorf("seed %d: failed root %d state=%s", seed, index, step.State)
				}
			case index == canceledRoot:
				if step.State != IncrementalStepCanceled {
					t.Errorf("seed %d: canceled root %d state=%s", seed, index, step.State)
				}
			case failedClosure[index] || canceledClosure[index]:
				if step.State != IncrementalStepBlocked {
					t.Errorf("seed %d: closure node %d state=%s, want blocked", seed, index, step.State)
					continue
				}
				wantReason := fmt.Sprintf("blocked by canceled prerequisite step %d", canceledRoot)
				if failedClosure[index] {
					// The failure propagation is intentionally performed first;
					// a later overlapping cancellation must not rewrite provenance.
					wantReason = fmt.Sprintf("blocked by failed prerequisite step %d", failedRoot)
				}
				if step.Error != wantReason {
					t.Errorf("seed %d: node %d reason=%q, want %q", seed, index, step.Error, wantReason)
				}
			default:
				if step.State == IncrementalStepBlocked {
					t.Errorf("seed %d: unrelated node %d was blocked", seed, index)
				}
			}
		}
	}
}

// FuzzIncrementalExecutionTrackerFailureClosure explores generated dependency
// graphs and compares scheduler propagation with an independent graph oracle.
func FuzzIncrementalExecutionTrackerFailureClosure(f *testing.F) {
	f.Add(uint64(1), uint8(32), uint8(0))
	f.Add(uint64(0xdeadbeef), uint8(96), uint8(7))
	f.Add(uint64(20261206), uint8(64), uint8(13))
	f.Fuzz(func(t *testing.T, seed uint64, rawCount uint8, selector uint8) {
		count := 8 + int(rawCount%120)
		plan, dependents := randomIncrementalDAG(int64(seed), count)
		roots := make([]int, 0)
		for index, step := range plan.Steps {
			if len(step.Members) == 0 || len(step.Members[0].Dependencies) == 0 {
				roots = append(roots, index)
			}
		}
		if len(roots) == 0 {
			t.Fatal("generated DAG has no independent root")
		}
		root := roots[int(selector)%len(roots)]
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(root); err != nil {
			t.Fatalf("start root %d: %v", root, err)
		}
		if err := tracker.Fail(root, fmt.Errorf("fuzz failure")); err != nil {
			t.Fatalf("fail root %d: %v", root, err)
		}
		want := referenceDependentClosure(dependents, root)
		for index, step := range tracker.Snapshot() {
			if index == root {
				if step.State != IncrementalStepFailed {
					t.Fatalf("root state=%s, want failed", step.State)
				}
				continue
			}
			if want[index] && step.State != IncrementalStepBlocked {
				t.Fatalf("seed=%d node=%d state=%s, want blocked", seed, index, step.State)
			}
			if !want[index] && step.State == IncrementalStepBlocked {
				t.Fatalf("seed=%d unrelated node=%d became blocked", seed, index)
			}
		}
	})
}
