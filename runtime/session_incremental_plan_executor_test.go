package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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

func TestExecuteIncrementalPlanDoesNotPublishPartialSCCWithConcurrentIndependentWork(t *testing.T) {
	program := parseSessionProgram(t, `section Main;
		A = try B otherwise 1;
		B = A / 0;
		C = A + 1;
		D = 40 + 2;
	`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 70)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision:70, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion()}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: i, Cyclic: len(component.Members) > 1}
		for _, member := range component.Members {
			for _, dependency := range member.Dependencies {
				if dependency == member.Identity {
					step.Cyclic = true
				}
			}
			step.Members = append(step.Members, EvaluationPlanMember{
				Identity: member.Identity,
				Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...),
			})
		}
		plan.Steps = append(plan.Steps, step)
	}

	report, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, 4)
	if runErr == nil { t.Fatal("expected SCC member evaluation failure") }
	if report.Failed != 1 || report.Blocked != 1 || report.Completed != 1 {
		t.Fatalf("execution states failed=%d blocked=%d completed=%d; want 1,1,1: %+v",
			report.Failed, report.Blocked, report.Completed, report.Steps)
	}
	if len(report.Results) != 1 {
		t.Fatalf("published results = %#v; only independent D may publish", report.Results)
	}
	if result, ok := report.Results[semantic.MemberIdentity{Section:"Main",Member:"D"}]; !ok || result.Value.String() != "42" {
		t.Fatalf("independent D result = %#v, want 42", result)
	}
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main",Member:"A"},
		{Section:"Main",Member:"B"},
		{Section:"Main",Member:"C"},
	} {
		if _, ok := report.Results[identity]; ok {
			t.Fatalf("failed SCC or blocked dependent %v was published: %#v", identity, report.Results)
		}
		if _, ok := session.ExportCompletedMemberValues().Lookup(identity); ok {
			t.Fatalf("failed SCC or blocked dependent %v leaked into reusable cache", identity)
		}
	}
	if _, ok := session.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section:"Main",Member:"D"}); !ok {
		t.Fatal("successful independent D missing from reusable cache")
	}
}

func TestExecuteIncrementalPlanCancelsUnstartedStepsAfterInFlightCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("GateValue", NewThunk(func(ctx *EvaluationContext) (Value, error) {
		started <- struct{}{}
		<-ctx.HostContext().Done()
		return Value{}, ctx.HostContext().Err()
	})); err != nil { t.Fatal(err) }
	program := parseSessionProgram(t, `section Main; Gate = GateValue; B = 2; C = 3; D = Gate + 1;`)
	session, err := NewEvaluationSession(nil, program, environment, 81)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision: 81, CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion()}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: i}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{Identity: member.Identity, Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...)})
		}
		plan.Steps = append(plan.Steps, step)
	}
	gateIndex := -1
	for i, step := range plan.Steps { for _, member := range step.Members { if member.Identity.Member == "Gate" { gateIndex = i } } }
	if gateIndex < 0 { t.Fatal("Gate step missing from plan") }
	plan.Steps[0], plan.Steps[gateIndex] = plan.Steps[gateIndex], plan.Steps[0]
	for i := range plan.Steps { plan.Steps[i].Index = i }
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil { t.Fatal(err) }

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan IncrementalExecutionReport, 1)
	errChannel := make(chan error, 1)
	go func() { report, runErr := session.ExecuteIncrementalPlan(ctx, plan, 1); finished <- report; errChannel <- runErr }()
	select { case <-started: case <-time.After(5 * time.Second): t.Fatal("Gate did not start") }
	cancel()
	report := <-finished
	runErr := <-errChannel
	if !errors.Is(runErr, context.Canceled) { t.Fatalf("error = %v, want context.Canceled", runErr) }
	if report.Canceled != 3 || report.Blocked != 1 || report.Completed != 0 || report.Failed != 0 {
		t.Fatalf("states canceled/blocked/completed/failed=%d/%d/%d/%d; want 3/1/0/0: %+v", report.Canceled, report.Blocked, report.Completed, report.Failed, report.Steps)
	}
	for _, step := range report.Steps {
		if step.State == IncrementalStepReady || step.State == IncrementalStepPending || step.State == IncrementalStepRunning {
			t.Fatalf("execution returned with non-terminal step: %+v", step)
		}
	}
	if len(report.Results) != 0 { t.Fatalf("canceled plan published results: %+v", report.Results) }
}


func TestExecuteIncrementalPlanBetweenSessionsValidatesBeforeStartingWorkers(t *testing.T) {
	environment := NewEnvironment(nil)
	previousProgram := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	currentProgram := parseSessionProgram(t, `section Main; A = 2; B = A + 1;`)
	previous, err := NewEvaluationSession(nil, previousProgram, environment, 501)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, environment, 502)
	if err != nil {
		t.Fatal(err)
	}
	plan := current.IncrementalExecutionPlanFrom(previous)

	t.Run("valid plan executes", func(t *testing.T) {
		report, runErr := current.ExecuteIncrementalPlanBetweenSessions(
			context.Background(), plan, previous, 2,
		)
		if runErr != nil {
			t.Fatalf("execute validated plan: %v; report=%+v", runErr, report)
		}
		if report.Completed != len(plan.Steps) {
			t.Fatalf("completed=%d planned=%d", report.Completed, len(plan.Steps))
		}
		if got := current.memberValues[semantic.MemberIdentity{Section: "Main", Member: "B"}].String(); got != "3" {
			t.Fatalf("B = %s, want 3", got)
		}
	})

	t.Run("forged previous diff is rejected before execution", func(t *testing.T) {
		fresh, _, err := NewIncrementalEvaluationSession(previous, currentProgram, environment, 503)
		if err != nil {
			t.Fatal(err)
		}
		forged := fresh.IncrementalExecutionPlanFrom(previous)
		if len(forged.Diff.Modified) == 0 {
			t.Fatal("fixture must contain a modified member")
		}
		forged.Diff = forged.Diff.Clone()
		forged.Diff.Modified = nil

		report, runErr := fresh.ExecuteIncrementalPlanBetweenSessions(
			context.Background(), forged, previous, 2,
		)
		if runErr == nil || !strings.Contains(runErr.Error(), "diff does not match") {
			t.Fatalf("error = %v, want previous/current diff mismatch", runErr)
		}
		if report.Completed != 0 || report.Failed != 0 || len(report.Results) != 0 || len(report.Steps) != 0 {
			t.Fatalf("invalid plan started execution: %+v", report)
		}
		if len(fresh.memberValues) != 0 {
			t.Fatalf("invalid plan mutated reusable member cache: %#v", fresh.memberValues)
		}
	})
}


func TestExecuteIncrementalPlanSerializesConcurrentRunsOnOneSession(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("GateValue", NewThunk(func(ctx *EvaluationContext) (Value, error) {
		started <- struct{}{}
		select {
		case <-release:
			return NumberFromInt64(10), nil
		case <-ctx.HostContext().Done():
			return Value{}, ctx.HostContext().Err()
		}
	})); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; A = GateValue; B = 2;`)
	session, err := NewEvaluationSession(nil, program, environment, 601)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision: session.revision,
		CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion(),
	}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: i}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{
				Identity: member.Identity,
				Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...),
			})
		}
		plan.Steps = append(plan.Steps, step)
	}
	gateIndex := -1
	for i, step := range plan.Steps {
		for _, member := range step.Members {
			if member.Identity.Member == "A" {
				gateIndex = i
			}
		}
	}
	if gateIndex < 0 {
		t.Fatal("A step missing from plan")
	}
	plan.Steps[0], plan.Steps[gateIndex] = plan.Steps[gateIndex], plan.Steps[0]
	for i := range plan.Steps {
		plan.Steps[i].Index = i
	}

	type execution struct {
		report IncrementalExecutionReport
		err error
	}
	firstDone := make(chan execution, 1)
	secondDone := make(chan execution, 1)
	secondStarted := make(chan struct{})
	go func() {
		report, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, 1)
		firstDone <- execution{report: report, err: runErr}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first execution did not enter the blocking host thunk")
	}
	go func() {
		close(secondStarted)
		report, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, 1)
		secondDone <- execution{report: report, err: runErr}
	}()
	select {
	case <-secondStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("second execution goroutine did not start")
	}
	select {
	case result := <-secondDone:
		t.Fatalf("second execution returned while first still owned the session: %+v", result)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	for name, done := range map[string]<-chan execution{
		"first": firstDone,
		"second": secondDone,
	} {
		select {
		case result := <-done:
			if result.err != nil {
				t.Fatalf("%s execution failed: %v; report=%+v", name, result.err, result.report)
			}
			if result.report.Completed != len(plan.Steps) {
				t.Fatalf("%s completed=%d, want %d", name, result.report.Completed, len(plan.Steps))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s execution did not finish after release", name)
		}
	}
}
