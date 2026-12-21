package runtime

import (
	"context"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// A fixed failure topology must produce the same terminal scheduler states
// and reusable cache regardless of the executor's worker count.
func TestIncrementalExecutionFailureTopologyIsWorkerCountInvariant(t *testing.T) {
	program := parseSessionProgram(t, `section Main;
		shared A = MissingA;
		shared B = A + 1;
		shared C = B + 1;
		shared X = MissingX;
		shared Y = X + 1;
		shared D = 40 + 2;
		shared E = D + 1;
	`)
	workerCounts := []int{1, 2, 4, 8}
	type outcome struct {
		states map[semantic.MemberIdentity]IncrementalStepState
		results map[semantic.MemberIdentity]string
		cache map[semantic.MemberIdentity]string
		failed, blocked, completed int
	}
	var baseline outcome
	for runIndex, workers := range workerCounts {
		session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), uint64(1500+runIndex))
		if err != nil { t.Fatal(err) }
		snapshot := session.PlanSnapshot()
		plan := IncrementalExecutionPlan{
			CurrentRevision: uint64(1500 + runIndex),
			CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion(),
		}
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
		report, runErr := session.ExecuteIncrementalPlan(context.Background(), plan, workers)
		if runErr == nil { t.Fatalf("workers=%d: expected independent branch failures", workers) }
		if report.Failed != 2 || report.Blocked != 3 || report.Completed != 2 {
			t.Fatalf("workers=%d states failed/blocked/completed=%d/%d/%d; want 2/3/2: %+v",
				workers, report.Failed, report.Blocked, report.Completed, report.Steps)
		}
		current := outcome{
			states: make(map[semantic.MemberIdentity]IncrementalStepState),
			results: make(map[semantic.MemberIdentity]string),
			cache: make(map[semantic.MemberIdentity]string),
			failed: report.Failed, blocked: report.Blocked, completed: report.Completed,
		}
		for _, step := range report.Steps {
			for _, member := range plan.Steps[step.Index].Members { current.states[member.Identity] = step.State }
		}
		for identity, result := range report.Results { current.results[identity] = result.Value.String() }
		cache := session.ExportCompletedMemberValues()
		for _, name := range []string{"A", "B", "C", "X", "Y", "D", "E"} {
			identity := semantic.MemberIdentity{Section: "Main", Member: name}
			value, ok := cache.Lookup(identity)
			if ok { current.cache[identity] = value.String() }
		}
		for _, name := range []string{"A", "B", "C", "X", "Y"} {
			identity := semantic.MemberIdentity{Section: "Main", Member: name}
			if _, ok := current.results[identity]; ok { t.Errorf("workers=%d published failed/blocked %s", workers, name) }
			if _, ok := current.cache[identity]; ok { t.Errorf("workers=%d cached failed/blocked %s", workers, name) }
		}
		for name, want := range map[string]string{"D": "42", "E": "43"} {
			identity := semantic.MemberIdentity{Section: "Main", Member: name}
			if current.results[identity] != want { t.Errorf("workers=%d result %s=%q; want %q", workers, name, current.results[identity], want) }
			if current.cache[identity] != want { t.Errorf("workers=%d cache %s=%q; want %q", workers, name, current.cache[identity], want) }
		}
		if runIndex == 0 {
			baseline = current
			continue
		}
		if current.failed != baseline.failed || current.blocked != baseline.blocked || current.completed != baseline.completed {
			t.Fatalf("workers=%d aggregate differs from workers=1: %+v vs %+v", workers, current, baseline)
		}
		for identity, want := range baseline.states {
			if current.states[identity] != want { t.Errorf("workers=%d state %v=%s; baseline=%s", workers, identity, current.states[identity], want) }
		}
		for identity, want := range baseline.results {
			if current.results[identity] != want { t.Errorf("workers=%d result %v=%q; baseline=%q", workers, identity, current.results[identity], want) }
		}
		for identity, want := range baseline.cache {
			if current.cache[identity] != want { t.Errorf("workers=%d cache %v=%q; baseline=%q", workers, identity, current.cache[identity], want) }
		}
	}
}
