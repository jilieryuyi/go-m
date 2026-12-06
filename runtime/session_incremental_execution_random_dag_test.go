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
		// Step zero has no incoming edges by construction and is always claimable.
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(0); err != nil {
			t.Fatalf("seed %d: start root: %v", seed, err)
		}
		if err := tracker.Fail(0, fmt.Errorf("seed %d failure", seed)); err != nil {
			t.Fatalf("seed %d: fail root: %v", seed, err)
		}
		wantBlocked := referenceDependentClosure(dependents, 0)
		for index, step := range tracker.Snapshot() {
			if index == 0 {
				if step.State != IncrementalStepFailed {
					t.Fatalf("seed %d: root state=%s, want failed", seed, step.State)
				}
				continue
			}
			if wantBlocked[index] && step.State != IncrementalStepBlocked {
				t.Fatalf("seed %d: reachable step %d state=%s, want blocked", seed, index, step.State)
			}
			if !wantBlocked[index] && step.State == IncrementalStepBlocked {
				t.Fatalf("seed %d: unrelated step %d was blocked", seed, index)
			}
			if wantBlocked[index] && step.Error != "blocked by failed prerequisite step 0" {
				t.Fatalf("seed %d: step %d error=%q", seed, index, step.Error)
			}
		}
		if _, ok := tracker.StartNext(); ok {
			t.Fatalf("seed %d: blocked work was returned by StartNext", seed)
		}
	}
}

func TestIncrementalExecutionTrackerRandomDAGIndependentRootsRemainRunnable(t *testing.T) {
	for seed := int64(0); seed < 40; seed++ {
		plan, dependents := randomIncrementalDAG(seed+17000, 64)
		tracker := NewIncrementalExecutionTracker(plan)
		if err := tracker.Start(0); err != nil {
			t.Fatalf("seed %d: start root: %v", seed, err)
		}
		if err := tracker.Fail(0, fmt.Errorf("root failed")); err != nil {
			t.Fatalf("seed %d: fail root: %v", seed, err)
		}
		blocked := referenceDependentClosure(dependents, 0)
		for index, step := range tracker.Snapshot() {
			if index == 0 || blocked[index] {
				continue
			}
			if len(step.Prerequisites) == 0 && step.State != IncrementalStepReady {
				t.Fatalf("seed %d: independent root %d state=%s, want ready", seed, index, step.State)
			}
		}
	}
}
