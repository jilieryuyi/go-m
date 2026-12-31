package runtime

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluationSessionPlanSnapshotIsNonForcingAndDependencyFirst(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1; shared B = A + 1; shared C = B + 1; shared D = 99;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 42)
	if err != nil {
		t.Fatal(err)
	}

	before := session.Stats()
	snapshot := session.PlanSnapshot()
	after := session.Stats()
	if snapshot.Revision != 42 {
		t.Fatalf("snapshot revision = %d, want 42", snapshot.Revision)
	}
	if before.CompletedMembers != 0 || after.CompletedMembers != 0 {
		t.Fatalf("plan snapshot forced members: before=%+v after=%+v", before, after)
	}
	if session.EvaluationStatus() != ThunkPending {
		t.Fatalf("top-level evaluation state = %v, want pending", session.EvaluationStatus())
	}

	want := []EvaluationPlanComponent{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: semantic.MemberIdentity{Section: "Main", Member: "A"}, State: ThunkPending}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: semantic.MemberIdentity{Section: "Main", Member: "B"}, State: ThunkPending, Dependencies: []semantic.MemberIdentity{{Section: "Main", Member: "A"}}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: semantic.MemberIdentity{Section: "Main", Member: "C"}, State: ThunkPending, Dependencies: []semantic.MemberIdentity{{Section: "Main", Member: "B"}}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: semantic.MemberIdentity{Section: "Main", Member: "D"}, State: ThunkPending}}},
	}
	if !reflect.DeepEqual(snapshot.Components, want) {
		t.Fatalf("plan components = %#v, want %#v", snapshot.Components, want)
	}

	// The host may annotate or reorder its copy without changing the session.
	snapshot.Components[0].Members[0].Identity.Member = "mutated"
	snapshot.Components[1].Members[0].Dependencies[0].Member = "mutated"
	again := session.PlanSnapshot()
	if again.Components[0].Members[0].Identity.Member != "A" {
		t.Fatal("mutating plan snapshot changed the session identity")
	}
	if again.Components[1].Members[0].Dependencies[0].Member != "A" {
		t.Fatal("mutating plan snapshot changed session dependencies")
	}
}

func TestEvaluationSessionPlanSnapshotHandlesNilAndExpressionOnlySessions(t *testing.T) {
	var nilSession *EvaluationSession
	if got := nilSession.PlanSnapshot(); got.Revision != 0 || len(got.Components) != 0 {
		t.Fatalf("nil session snapshot = %+v, want empty", got)
	}

	program := parseSessionProgram(t, `1 + 2`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 7)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.PlanSnapshot(); got.Revision != 7 || len(got.Components) != 0 {
		t.Fatalf("expression-only snapshot = %+v, want revision 7 with no member components", got)
	}
}
