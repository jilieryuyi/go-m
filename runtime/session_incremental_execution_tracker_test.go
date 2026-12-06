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
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b}}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	cause := errors.New("evaluation failed")
	if err := tracker.Fail(0,cause); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[0].Error != cause.Error() { t.Fatalf("failed step = %+v",got[0]) }
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked { t.Fatalf("dependent states = %+v",got) }
	if len(tracker.Ready()) != 0 { t.Fatal("blocked steps remained ready") }
}

func TestIncrementalExecutionTrackerTreatsUnaffectedDependenciesAsSatisfied(t *testing.T) {
	base := semantic.MemberIdentity{Section:"Main", Member:"Base"}
	changed := semantic.MemberIdentity{Section:"Main", Member:"Changed"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:changed, Dependencies: []semantic.MemberIdentity{base}}}},
	}, Unaffected: []semantic.MemberIdentity{base}})
	if got := tracker.Ready(); !reflect.DeepEqual(got, []int{0}) { t.Fatalf("ready = %v, want [0]",got) }
}
