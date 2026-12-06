package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

// In-flight cancellation must cancel active roots, block their dependents,
// leave no partial cache publication, and allow the same session to retry.
func TestExecuteIncrementalPlanInFlightCancellationCanRetry(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	environment := NewEnvironment(nil)
	gate := func(context *EvaluationContext) (Value, error) {
		started <- struct{}{}
		select {
		case <-context.HostContext().Done():
			return Value{}, context.HostContext().Err()
		case <-release:
			return NumberFromString("1")
		}
	}
	if err := environment.DefineThunk("GateA", NewThunk(gate)); err != nil { t.Fatal(err) }
	if err := environment.DefineThunk("GateB", NewThunk(gate)); err != nil { t.Fatal(err) }
	program := parseSessionProgram(t, `section Main;
		shared A = GateA;
		shared B = GateB;
		shared C = A + 1;
		shared D = B + 1;
	`)
	session, err := NewEvaluationSession(nil, program, environment, 1600)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision: 1600, CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion()}
	for index, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: index}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{
				Identity: member.Identity,
				Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...),
			})
		}
		plan.Steps = append(plan.Steps, step)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil { t.Fatal(err) }

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan IncrementalExecutionReport, 1)
	errChannel := make(chan error, 1)
	go func() {
		report, runErr := session.ExecuteIncrementalPlan(ctx, plan, 2)
		finished <- report
		errChannel <- runErr
	}()
	for index := 0; index < 2; index++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for both root evaluators to start")
		}
	}
	cancel()
	report := <-finished
	runErr := <-errChannel
	if runErr != context.Canceled { t.Fatalf("canceled execution error = %v; want context.Canceled", runErr) }
	if report.Canceled != 2 || report.Blocked != 2 || report.Completed != 0 || report.Failed != 0 {
		t.Fatalf("canceled report states canceled/blocked/completed/failed=%d/%d/%d/%d: %+v",
			report.Canceled, report.Blocked, report.Completed, report.Failed, report.Steps)
	}
	if len(report.Results) != 0 || session.ExportCompletedMemberValues().Len() != 0 {
		t.Fatalf("canceled execution published results or cache: report=%+v cache=%+v", report.Results, session.ExportCompletedMemberValues())
	}

	close(release)
	retry, err := session.ExecuteIncrementalPlan(context.Background(), plan, 2)
	if err != nil { t.Fatalf("retry after in-flight cancellation: %v; report=%+v", err, retry) }
	if retry.Completed != len(plan.Steps) || retry.Failed != 0 || retry.Blocked != 0 || retry.Canceled != 0 {
		t.Fatalf("retry did not complete all steps: %+v", retry)
	}
	values := readDifferentialMembers(t, session, "A", "B", "C", "D")
	want := map[semantic.MemberIdentity]string{
		{Section: "Main", Member: "A"}: "1",
		{Section: "Main", Member: "B"}: "1",
		{Section: "Main", Member: "C"}: "2",
		{Section: "Main", Member: "D"}: "2",
	}
	for identity, expected := range want {
		if values[identity] != expected { t.Errorf("%s = %q; want %q", identity, values[identity], expected) }
	}
}
