package runtime

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestCompareEvaluationPlanSnapshotsReportsStructuralChangesAndSCCs(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	e := semantic.MemberIdentity{Section: "Main", Member: "E"}
	previous := EvaluationPlanSnapshot{Revision: 10, Components: []EvaluationPlanComponent{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: d}}},
	}}
	current := EvaluationPlanSnapshot{Revision: 11, Components: []EvaluationPlanComponent{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a, e}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c}, {Identity: e}}},
	}}

	got := CompareEvaluationPlanSnapshots(previous, current)
	if got.PreviousRevision != 10 || got.CurrentRevision != 11 {
		t.Fatalf("revisions = %d -> %d", got.PreviousRevision, got.CurrentRevision)
	}
	if !reflect.DeepEqual(got.Added, []semantic.MemberIdentity{e}) {
		t.Fatalf("added = %v, want E", got.Added)
	}
	if !reflect.DeepEqual(got.Removed, []semantic.MemberIdentity{d}) {
		t.Fatalf("removed = %v, want D", got.Removed)
	}
	wantChanged := []EvaluationPlanMemberChange{{
		Identity: b,
		PreviousDependencies: []semantic.MemberIdentity{a},
		CurrentDependencies: []semantic.MemberIdentity{a, e},
	}}
	if !reflect.DeepEqual(got.Changed, wantChanged) {
		t.Fatalf("changed = %#v, want %#v", got.Changed, wantChanged)
	}
	wantComponents := []EvaluationPlanDiffComponent{
		{Index: 1, Members: []semantic.MemberIdentity{b}},
		{Index: 2, Members: []semantic.MemberIdentity{e}},
	}
	if !reflect.DeepEqual(got.Components, wantComponents) {
		t.Fatalf("components = %#v, want %#v", got.Components, wantComponents)
	}
}

func TestCompareEvaluationPlanSnapshotsIgnoresLifecycleStateAndDetachesDependencies(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	oldDeps := []semantic.MemberIdentity{a}
	currentDeps := []semantic.MemberIdentity{a}
	previous := EvaluationPlanSnapshot{Revision: 1, Components: []EvaluationPlanComponent{{
		Index: 0, Members: []EvaluationPlanMember{{Identity: a, State: ThunkPending, Dependencies: oldDeps}},
	}}}
	current := EvaluationPlanSnapshot{Revision: 2, Components: []EvaluationPlanComponent{{
		Index: 0, Members: []EvaluationPlanMember{{Identity: a, State: ThunkCompleted, Reused: true, Dependencies: currentDeps}},
	}}}
	got := CompareEvaluationPlanSnapshots(previous, current)
	if len(got.Added)+len(got.Removed)+len(got.Changed)+len(got.Components) != 0 {
		t.Fatalf("lifecycle-only change produced structural diff: %+v", got)
	}
	previous.Components[0].Members[0].Dependencies[0].Member = "mutated"
	current.Components[0].Members[0].Dependencies[0].Member = "mutated"
	if got := CompareEvaluationPlanSnapshots(previous, current); len(got.Changed) != 0 {
		t.Fatalf("mutated input snapshots unexpectedly changed comparison: %+v", got)
	}
}
