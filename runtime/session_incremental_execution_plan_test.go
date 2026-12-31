package runtime

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalExecutionPlanFromExpandsAffectedSCCAndPreservesOrder(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main;
		A = B;
		B = A;
		C = B;
		D = 10;
		E = D + 1;`)
	newProgram := parseSessionProgram(t, `section Main;
		A = B + 1;
		B = A;
		C = B;
		D = 10;
		E = D + 1;`)
	previous, err := NewEvaluationSession(nil, oldProgram, NewEnvironment(nil), 1)
	if err != nil { t.Fatal(err) }
	current, _, err := NewIncrementalEvaluationSession(previous, newProgram, NewEnvironment(nil), 2)
	if err != nil { t.Fatal(err) }

	before := current.Stats()
	plan := current.IncrementalExecutionPlanFrom(previous)
	after := current.Stats()
	if before.CompletedMembers != after.CompletedMembers || after.CompletedMembers != 0 {
		t.Fatalf("plan forced member evaluation: before=%+v after=%+v", before, after)
	}
	if plan.PreviousRevision != 1 || plan.CurrentRevision != 2 {
		t.Fatalf("revisions = %d -> %d", plan.PreviousRevision, plan.CurrentRevision)
	}
	if len(plan.Steps) != 2 {
		t.Fatalf("steps = %#v; want SCC(A,B), then C", plan.Steps)
	}
	if !plan.Steps[0].Cyclic || len(plan.Steps[0].Members) != 2 {
		t.Fatalf("first step = %#v; want complete cyclic A/B SCC", plan.Steps[0])
	}
	if plan.Steps[1].Cyclic || len(plan.Steps[1].Members) != 1 ||
		plan.Steps[1].Members[0].Identity.Member != "C" {
		t.Fatalf("second step = %#v; want C", plan.Steps[1])
	}
	wantUnaffected := []semantic.MemberIdentity{
		{Section: "Main", Member: "D"},
		{Section: "Main", Member: "E"},
	}
	if !reflect.DeepEqual(plan.Unaffected, wantUnaffected) {
		t.Fatalf("unaffected = %#v; want %#v", plan.Unaffected, wantUnaffected)
	}
}

func TestIncrementalExecutionPlanFromTracksRemovedMembersAndDetachedDiff(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main; A = B; B = 1; C = A; D = 9;`)
	newProgram := parseSessionProgram(t, `section Main; A = Missing; C = A; D = 9;`)
	previous, err := NewEvaluationSession(nil, oldProgram, NewEnvironment(nil), 3)
	if err != nil { t.Fatal(err) }
	current, err := NewEvaluationSession(nil, newProgram, NewEnvironment(nil), 4)
	if err != nil { t.Fatal(err) }
	plan := current.IncrementalExecutionPlanFrom(previous)
	if len(plan.Removed) != 1 || plan.Removed[0] != (semantic.MemberIdentity{Section:"Main", Member:"B"}) {
		t.Fatalf("removed = %#v; want Main!B", plan.Removed)
	}
	if len(plan.Steps) == 0 {
		t.Fatal("expected A and its consumer C in the invalidation schedule")
	}
	plan.Diff.Removed = nil
	again := current.IncrementalExecutionPlanFrom(previous)
	if len(again.Diff.Removed) != 1 {
		t.Fatal("mutating returned diff corrupted subsequent plan")
	}
}

func TestIncrementalExecutionPlanFromNilSessions(t *testing.T) {
	var nilSession *EvaluationSession
	if got := nilSession.IncrementalExecutionPlanFrom(nil); got.CurrentRevision != 0 || len(got.Steps) != 0 {
		t.Fatalf("nil plan = %+v", got)
	}
}
