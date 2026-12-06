package runtime

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalExecutionTrackerReleasesDependentsInOrder(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if got, want := tracker.Ready(), []int{0,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
	if err := tracker.Start(1); err == nil { t.Fatal("dependent started before prerequisite") }
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	if err := tracker.Complete(0); err != nil { t.Fatal(err) }
	if got, want := tracker.Ready(), []int{1,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
	if err := tracker.Start(1); err != nil { t.Fatal(err) }
	if err := tracker.Complete(1); err != nil { t.Fatal(err) }
	if got, want := tracker.Ready(), []int{2,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
}

func TestIncrementalExecutionTrackerFailureBlocksTransitiveDependents(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if got, want := tracker.Ready(), []int{0,3}; !reflect.DeepEqual(got,want) { t.Fatalf("initial ready = %v, want %v",got,want) }
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	cause := errors.New("evaluation failed")
	if err := tracker.Fail(0,cause); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[0].Error != cause.Error() { t.Fatalf("failed step = %+v",got[0]) }
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked { t.Fatalf("dependent states = %+v",got) }
	if got[3].State != IncrementalStepReady { t.Fatalf("independent step was affected: %+v",got[3]) }
	if ready, want := tracker.Ready(), []int{3}; !reflect.DeepEqual(ready,want) { t.Fatalf("ready after failure = %v, want %v",ready,want) }
	// Snapshot slices are detached: callers cannot corrupt tracker dependencies.
	got[3].Prerequisites = append(got[3].Prerequisites, 99)
	got[3].Dependents = append(got[3].Dependents, 99)
	again := tracker.Snapshot()
	if len(again[3].Prerequisites) != 0 || len(again[3].Dependents) != 0 { t.Fatalf("snapshot mutation leaked into tracker: %+v",again[3]) }
}

func TestIncrementalExecutionTrackerTreatsUnaffectedDependenciesAsSatisfied(t *testing.T) {
	base := semantic.MemberIdentity{Section:"Main", Member:"Base"}
	changed := semantic.MemberIdentity{Section:"Main", Member:"Changed"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:changed, Dependencies: []semantic.MemberIdentity{base}}}},
	}, Unaffected: []semantic.MemberIdentity{base}})
	if got := tracker.Ready(); !reflect.DeepEqual(got, []int{0}) { t.Fatalf("ready = %v, want [0]",got) }
}


func TestIncrementalExecutionTrackerRejectsInvalidTransitions(t *testing.T) {
	identity := semantic.MemberIdentity{Section:"Main", Member:"A"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:identity}}},
	}})

	if err := tracker.Start(-1); err == nil { t.Fatal("Start(-1) should fail") }
	if err := tracker.Start(1); err == nil { t.Fatal("Start(out of range) should fail") }
	if err := tracker.Complete(0); err == nil { t.Fatal("Complete(ready) should fail") }
	if err := tracker.Fail(0, errors.New("not running")); err == nil { t.Fatal("Fail(ready) should fail") }

	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	if err := tracker.Start(0); err == nil { t.Fatal("starting a running step twice should fail") }
	if err := tracker.Fail(0, errors.New("failure")); err != nil { t.Fatal(err) }
	if err := tracker.Complete(0); err == nil { t.Fatal("completing a failed step should fail") }
	if err := tracker.Fail(0, errors.New("second failure")); err == nil { t.Fatal("failing a failed step twice should fail") }

	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[0].Error != "failure" {
		t.Fatalf("invalid transitions changed terminal state: %+v", got[0])
	}
}

func TestIncrementalExecutionTrackerDeduplicatesAndSortsEdges(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b,a,b,a}}}},
	}})
	got := tracker.Snapshot()
	if want := []int{0,1}; !reflect.DeepEqual(got[2].Prerequisites,want) {
		t.Fatalf("prerequisites = %v, want %v",got[2].Prerequisites,want)
	}
	if want := []int{2}; !reflect.DeepEqual(got[0].Dependents,want) {
		t.Fatalf("A dependents = %v, want %v",got[0].Dependents,want)
	}
	if want := []int{2}; !reflect.DeepEqual(got[1].Dependents,want) {
		t.Fatalf("B dependents = %v, want %v",got[1].Dependents,want)
	}
}

func TestIncrementalExecutionTrackerCancellationBlocksDependents(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: d}}},
	}})
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	cause := errors.New("caller canceled execution")
	if err := tracker.Cancel(0, cause); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepCanceled || got[0].Error != cause.Error() {
		t.Fatalf("canceled step = %+v", got[0])
	}
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked {
		t.Fatalf("transitive dependents not blocked: %+v", got)
	}
	if got[1].Error != "blocked by canceled prerequisite step 0" {
		t.Fatalf("dependent reason = %q", got[1].Error)
	}
	if got[3].State != IncrementalStepReady {
		t.Fatalf("independent step changed after cancellation: %+v", got[3])
	}
	if err := tracker.Complete(0); err == nil { t.Fatal("canceled step must not complete") }
	if err := tracker.Fail(0, errors.New("late failure")); err == nil { t.Fatal("canceled step must not become failed") }
}


func TestIncrementalExecutionTrackerStartNextFollowsDependencyQueue(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: d}}},
	}})
	first, ok := tracker.StartNext()
	if !ok || first != 0 {
		t.Fatalf("first StartNext = (%d,%v), want (0,true)", first, ok)
	}
	second, ok := tracker.StartNext()
	if !ok || second != 3 {
		t.Fatalf("second StartNext = (%d,%v), want (3,true)", second, ok)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("no additional step should be ready")
	}
	if err := tracker.Complete(0); err != nil {
		t.Fatal(err)
	}
	third, ok := tracker.StartNext()
	if !ok || third != 1 {
		t.Fatalf("third StartNext = (%d,%v), want (1,true)", third, ok)
	}
	if err := tracker.Complete(1); err != nil {
		t.Fatal(err)
	}
	fourth, ok := tracker.StartNext()
	if !ok || fourth != 2 {
		t.Fatalf("fourth StartNext = (%d,%v), want (2,true)", fourth, ok)
	}
	if err := tracker.Complete(2); err != nil {
		t.Fatal(err)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("completed tracker unexpectedly returned another step")
	}
}
