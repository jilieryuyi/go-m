package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluateIncrementalStepPreCanceledContextLeavesSessionUntouched(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = 2;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 176)
	if err != nil {
		t.Fatal(err)
	}

	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision:        session.revision,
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

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = session.EvaluateIncrementalStep(plan, 0, NewEvaluationContextWithContext(ctx))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := session.EvaluationStatus(); got != ThunkPending {
		t.Fatalf("session initializer status = %v, want pending", got)
	}
	if len(session.memberValues) != 0 {
		t.Fatalf("canceled step published member values: %#v", session.memberValues)
	}
	if len(session.memberCacheExcluded) != 0 {
		t.Fatalf("canceled step changed cache exclusions: %#v", session.memberCacheExcluded)
	}
	for _, status := range session.MemberStatuses() {
		if status.State != ThunkPending || status.Reused {
			t.Fatalf("canceled step changed member status: %+v", status)
		}
	}

	results, err := session.EvaluateIncrementalStep(plan, 0, NewEvaluationContext())
	if err != nil {
		t.Fatalf("session should remain usable after pre-canceled step: %v", err)
	}
	if len(results) != len(plan.Steps[0].Members) {
		t.Fatalf("results = %d, want %d", len(results), len(plan.Steps[0].Members))
	}
}
