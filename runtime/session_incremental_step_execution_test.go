package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluateIncrementalStepUsesSessionMemberThunksAndPublishesScalars(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main; A = 1; B = A + 1; C = B + 1;`)
	newProgram := parseSessionProgram(t, `section Main; A = 2; B = A + 1; C = B + 1;`)
	previous, err := NewEvaluationSession(nil, oldProgram, NewEnvironment(nil), 10)
	if err != nil { t.Fatal(err) }
	current, _, err := NewIncrementalEvaluationSession(previous, newProgram, NewEnvironment(nil), 11)
	if err != nil { t.Fatal(err) }
	plan := current.IncrementalExecutionPlanFrom(previous)
	if len(plan.Steps) != 3 {
		t.Fatalf("steps = %#v; want one step per dependency closure member", plan.Steps)
	}
	results := make([]IncrementalMemberResult, 0, len(plan.Steps))
	for index := range plan.Steps {
		stepResults, err := current.EvaluateIncrementalStep(plan, index, NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, stepResults...)
	}
	if len(results) != 3 {
		t.Fatalf("results = %#v; want A, B, C", results)
	}
	want := []int64{2, 3, 4}
	for i, result := range results {
		number, ok := result.Value.Number()
		if !ok || !number.IsInt() || number.Num().Int64() != want[i] {
			t.Fatalf("result %s!%s = %v; want %d", result.Identity.Section, result.Identity.Member, result.Value, want[i])
		}
	}
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main",Member:"A"},{Section:"Main",Member:"B"},{Section:"Main",Member:"C"},
	} {
		if _, ok := current.ExportCompletedMemberValues().Lookup(identity); !ok {
			t.Fatalf("successful scalar %v missing from exported cache", identity)
		}
	}
}

func TestEvaluateIncrementalStepRejectsStalePlan(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 2)
	if err != nil { t.Fatal(err) }
	_, err = session.EvaluateIncrementalStep(IncrementalExecutionPlan{CurrentRevision:1},0,nil)
	if err == nil { t.Fatal("expected stale plan error") }
}


func TestEvaluateIncrementalStepKeepsPartialSCCValuesOutOfExportedCache(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main; A = try B otherwise 0; B = A / 0;`)
	program := parseSessionProgram(t, `section Main; A = try B otherwise 1; B = A / 0;`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 30)
	if err != nil { t.Fatal(err) }
	session, _, err := NewIncrementalEvaluationSession(previous, program, NewEnvironment(nil), 31)
	if err != nil { t.Fatal(err) }
	plan := session.IncrementalExecutionPlanFrom(previous)
	if len(plan.Steps) != 1 || len(plan.Steps[0].Members) != 2 {
		t.Fatalf("plan = %#v; want one two-member SCC", plan.Steps)
	}
	_, err = session.EvaluateIncrementalStep(plan, 0, NewEvaluationContext())
	if err == nil { t.Fatal("expected the second SCC member to fail") }
	cache := session.ExportCompletedMemberValues()
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main",Member:"A"},{Section:"Main",Member:"B"},
	} {
		if _, ok := cache.Lookup(identity); ok {
			t.Fatalf("failed SCC member %v leaked into exported cache", identity)
		}
	}
	statuses := make(map[semantic.MemberIdentity]ThunkStatus)
	for _, status := range session.MemberStatuses() { statuses[status.Identity] = status.State }
	if len(statuses) != 2 ||
		statuses[semantic.MemberIdentity{Section:"Main",Member:"A"}] != ThunkCompleted ||
		statuses[semantic.MemberIdentity{Section:"Main",Member:"B"}] != ThunkFailed {
		t.Fatalf("member statuses = %#v; want completed A and failed B", statuses)
	}
	if got := session.Stats().CompletedMembers; got != 0 {
		t.Fatalf("completed member count = %d; uncommitted SCC must contribute zero", got)
	}
	child, _, err := NewIncrementalEvaluationSession(session, program, NewEnvironment(nil), 32)
	if err != nil { t.Fatal(err) }
	if got := child.Stats().ReusedMembers; got != 0 {
		t.Fatalf("child reused %d values from failed SCC; want zero", got)
	}
}

func TestEvaluateIncrementalStepStagesCacheUntilExplicitCommit(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main; A = 0; B = A + 1;`)
	program := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 31)
	if err != nil { t.Fatal(err) }
	session, _, err := NewIncrementalEvaluationSession(previous, program, NewEnvironment(nil), 32)
	if err != nil { t.Fatal(err) }
	plan := session.IncrementalExecutionPlanFrom(previous)
	if len(plan.Steps) != 2 { t.Fatalf("steps = %d, want two", len(plan.Steps)) }
	results, err := session.evaluateIncrementalStep(plan, 0, NewEvaluationContext(), false)
	if err != nil { t.Fatal(err) }
	if _, ok := session.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section:"Main",Member:"A"}); ok {
		t.Fatal("uncommitted SCC value was exported")
	}
	session.commitIncrementalStepResults(results)
	if _, ok := session.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section:"Main",Member:"A"}); !ok {
		t.Fatal("committed SCC value missing from exported cache")
	}
}


func TestEvaluateIncrementalStepCancellationCanRetryWithoutCacheLeak(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main; A = 0; B = A + 1;`)
	program := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 40)
	if err != nil { t.Fatal(err) }
	session, _, err := NewIncrementalEvaluationSession(previous, program, NewEnvironment(nil), 41)
	if err != nil { t.Fatal(err) }
	plan := session.IncrementalExecutionPlanFrom(previous)
	if len(plan.Steps) != 2 { t.Fatalf("steps = %d, want two", len(plan.Steps)) }

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = session.EvaluateIncrementalStep(plan, 0, NewEvaluationContextWithContext(ctx))
	if !errors.Is(err, context.Canceled) { t.Fatalf("first evaluation error = %v, want context.Canceled", err) }
	if _, ok := session.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section:"Main",Member:"A"}); ok {
		t.Fatal("canceled SCC leaked a reusable cache value")
	}

	results, err := session.EvaluateIncrementalStep(plan, 0, NewEvaluationContext())
	if err != nil { t.Fatalf("retry after cancellation: %v", err) }
	if len(results) != 1 { t.Fatalf("retry results = %#v, want only A", results) }
	if got := session.Stats().CompletedMembers; got != 1 {
		t.Fatalf("completed members after retry = %d, want 1", got)
	}
	if _, ok := session.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section:"Main",Member:"A"}); !ok {
		t.Fatal("successful retry did not publish A")
	}
}
