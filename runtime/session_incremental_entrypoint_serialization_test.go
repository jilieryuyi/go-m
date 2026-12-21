package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluateIncrementalStepSerializesWithPlanExecution(t *testing.T) {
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
	session, err := NewEvaluationSession(nil, program, environment, 602)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision:       session.revision,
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

	planDone := make(chan error, 1)
	go func() {
		_, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, 1)
		planDone <- runErr
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("plan execution did not enter the blocking host thunk")
	}

	stepDone := make(chan error, 1)
	go func() {
		_, stepErr := session.EvaluateIncrementalStep(plan, 0, NewEvaluationContext())
		stepDone <- stepErr
	}()

	select {
	case stepErr := <-stepDone:
		t.Fatalf("public step evaluation returned while plan execution owned the session: %v", stepErr)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	for name, done := range map[string]<-chan error{
		"plan": doneChannel(planDone),
		"step": doneChannel(stepDone),
	} {
		select {
		case runErr := <-done:
			if runErr != nil {
				t.Fatalf("%s execution failed: %v", name, runErr)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s execution did not finish after releasing the host thunk", name)
		}
	}
}

func doneChannel(ch <-chan error) <-chan error { return ch }
