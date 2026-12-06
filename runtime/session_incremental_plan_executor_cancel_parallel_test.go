package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestExecuteIncrementalPlanCancelsAllInFlightWorkersAndQueuedSteps(t *testing.T) {
	started := make(chan struct{}, 2)
	environment := NewEnvironment(nil)
	for _, name := range []string{"GateValueA", "GateValueB"} {
		name := name
		if err := environment.DefineThunk(name, NewThunk(func(ctx *EvaluationContext) (Value, error) {
			started <- struct{}{}
			<-ctx.HostContext().Done()
			return Value{}, ctx.HostContext().Err()
		})); err != nil {
			t.Fatal(err)
		}
	}

	program := parseSessionProgram(t, `section Main;
		GateA = GateValueA;
		GateB = GateValueB;
		AChild = GateA + 1;
		BChild = GateB + 1;
		Independent = 3;
	`)
	session, err := NewEvaluationSession(nil, program, environment, 82)
	if err != nil {
		t.Fatal(err)
	}

	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision:        82,
		CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion(),
	}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: i}
		for _, member := range component.Members {
			step.Members = append(step.Members, EvaluationPlanMember{
				Identity:     member.Identity,
				Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...),
			})
		}
		plan.Steps = append(plan.Steps, step)
	}

	// Put both independent gate roots before the remaining ready work. Keep
	// every dependent after its prerequisites so the plan remains valid.
	priority := map[string]int{"GateA": 0, "GateB": 1}
	for i := 0; i < len(plan.Steps); i++ {
		for j := i + 1; j < len(plan.Steps); j++ {
			rank := func(step IncrementalExecutionStep) int {
				for _, member := range step.Members {
					if value, ok := priority[member.Identity.Member]; ok {
						return value
					}
				}
				return 2
			}
			if rank(plan.Steps[j]) < rank(plan.Steps[i]) {
				plan.Steps[i], plan.Steps[j] = plan.Steps[j], plan.Steps[i]
			}
		}
	}
	for i := range plan.Steps {
		plan.Steps[i].Index = i
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil {
		t.Fatalf("validate reordered plan: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan IncrementalExecutionReport, 1)
	errs := make(chan error, 1)
	go func() {
		report, runErr := session.ExecuteIncrementalPlan(ctx, plan, 2)
		finished <- report
		errs <- runErr
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatalf("only %d of two workers started", i)
		}
	}
	cancel()

	var report IncrementalExecutionReport
	select {
	case report = <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not return after both workers observed cancellation")
	}
	if runErr := <-errs; !errors.Is(runErr, context.Canceled) {
		t.Fatalf("execution error = %v, want context.Canceled", runErr)
	}
	if report.Canceled != 3 || report.Blocked != 2 || report.Completed != 0 || report.Failed != 0 {
		t.Fatalf("canceled/blocked/completed/failed = %d/%d/%d/%d, want 3/2/0/0: %+v",
			report.Canceled, report.Blocked, report.Completed, report.Failed, report.Steps)
	}
	if len(report.Results) != 0 {
		t.Fatalf("canceled execution published results: %+v", report.Results)
	}
	for _, step := range report.Steps {
		if step.State == IncrementalStepReady || step.State == IncrementalStepPending || step.State == IncrementalStepRunning {
			t.Fatalf("executor returned with non-terminal step: %+v", step)
		}
	}
}
