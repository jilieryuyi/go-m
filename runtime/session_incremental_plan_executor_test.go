package runtime

import (
	"context"
	"errors"
	"testing"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestExecuteIncrementalPlanRunsIndependentStepsAndBlocksDependents(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = MissingName; B = A + 1; C = 40 + 2;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 7)
	if err != nil { t.Fatal(err) }
	// Construct a plan from the session's actual SCC snapshot.
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision:7, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion()}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index:i}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{Identity:member.Identity, Dependencies:append([]semantic.MemberIdentity(nil), member.Dependencies...)})
		}
		plan.Steps = append(plan.Steps, step)
	}
	report, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, 3)
	if runErr == nil { t.Fatal("expected unresolved-name evaluation error") }
	if report.Failed == 0 || report.Blocked == 0 { t.Fatalf("expected failed and blocked steps, got %+v", report) }
	if _, ok := report.Results[semantic.MemberIdentity{Section:"Main",Member:"C"}]; !ok {
		t.Fatalf("independent member C should complete despite A failure: %+v", report)
	}
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main", Member:"A"},
		{Section:"Main", Member:"B"},
	} {
		if _, ok := report.Results[identity]; ok {
			t.Fatalf("failed or blocked member %v must not publish a result: %+v", identity, report.Results)
		}
	}
	completedMembers := make(map[semantic.MemberIdentity]bool)
	for _, step := range report.Steps {
		if step.State != IncrementalStepCompleted { continue }
		for _, member := range plan.Steps[step.Index].Members {
			completedMembers[member.Identity] = true
		}
	}
	for identity := range report.Results {
		if !completedMembers[identity] {
			t.Fatalf("published result %v belongs to a non-completed SCC", identity)
		}
	}
}

func TestExecuteIncrementalPlanCancellationIsReturned(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = 2;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 8)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision:8, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion()}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index:i}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{Identity:member.Identity, Dependencies:append([]semantic.MemberIdentity(nil), member.Dependencies...)})
		}
		plan.Steps = append(plan.Steps, step)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report, err := session.ExecuteIncrementalPlan(ctx, plan, 1)
	if !errors.Is(err, context.Canceled) { t.Fatalf("error = %v, want context.Canceled",err) }
	if report.Completed != 0 || report.Failed != 0 || report.Blocked != 0 || len(report.Results) != 0 {
		t.Fatalf("pre-canceled execution must not publish work: %+v", report)
	}
	if len(report.Steps) != 2 {
		t.Fatalf("steps = %d, want two independent steps: %+v", len(report.Steps), report.Steps)
	}
	for _, step := range report.Steps {
		if step.State != IncrementalStepReady {
			t.Fatalf("pre-canceled execution must leave every unstarted step ready: %+v", report.Steps)
		}
	}
}


func TestExecuteIncrementalPlanReturnsCancellationForEmptyPlan(t *testing.T) {
	program := parseSessionProgram(t, `42`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 9)
	if err != nil { t.Fatal(err) }
	plan := IncrementalExecutionPlan{CurrentRevision:9}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report, err := session.ExecuteIncrementalPlan(ctx, plan, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("empty-plan error = %v, want context.Canceled", err)
	}
	if len(report.Steps) != 0 || len(report.Results) != 0 || report.Completed != 0 {
		t.Fatalf("empty canceled plan published work: %+v", report)
	}

	report, err = session.ExecuteIncrementalPlan(context.Background(), plan, 1)
	if err != nil { t.Fatalf("uncanceled empty plan error = %v", err) }
	if len(report.Steps) != 0 || len(report.Results) != 0 {
		t.Fatalf("empty plan report = %+v, want empty report", report)
	}
}
