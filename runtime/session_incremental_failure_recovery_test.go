package runtime

import (
	"context"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// A failed scheduled revision must not poison the next revision's inherited
// cache. The repaired revision is executed incrementally and compared with a
// fresh full-evaluation session.
func TestIncrementalPlanFailureThenRepairMatchesFullEvaluation(t *testing.T) {
	environment := NewEnvironment(nil)
	initialProgram := parseSessionProgram(t, `section Main;
shared A = 1;
shared B = A + 2;
shared C = B + 3;
shared D = 100;
`)
	brokenProgram := parseSessionProgram(t, `section Main;
shared A = MissingName;
shared B = A + 2;
shared C = B + 3;
shared D = 100;
`)
	repairedProgram := parseSessionProgram(t, `section Main;
shared A = 10;
shared B = A + 2;
shared C = B + 3;
shared D = 100;
`)

	initial, err := NewEvaluationSession(nil, initialProgram, environment, 910)
	if err != nil {
		t.Fatal(err)
	}
	readDifferentialMembers(t, initial, "A", "B", "C", "D")

	broken, _, err := NewIncrementalEvaluationSession(initial, brokenProgram, environment, 911)
	if err != nil {
		t.Fatal(err)
	}
	brokenPlan := broken.IncrementalExecutionPlanFrom(initial)
	if err := ValidateIncrementalExecutionPlanForSession(brokenPlan, broken); err != nil {
		t.Fatalf("validate broken plan: %v", err)
	}
	brokenReport, brokenErr := broken.ExecuteIncrementalPlan(context.Background(), brokenPlan, 3)
	if brokenErr == nil {
		t.Fatal("broken revision unexpectedly executed successfully")
	}
	if brokenReport.Failed == 0 || brokenReport.Blocked == 0 {
		t.Fatalf("expected failed and blocked dependent SCCs: %+v", brokenReport)
	}
	for _, name := range []string{"A", "B", "C"} {
		identity := semantic.MemberIdentity{Section: "Main", Member: name}
		if _, published := brokenReport.Results[identity]; published {
			t.Errorf("failed revision published %s: %+v", identity, brokenReport.Results)
		}
	}

	repaired, _, err := NewIncrementalEvaluationSession(broken, repairedProgram, environment, 912)
	if err != nil {
		t.Fatal(err)
	}
	repairedPlan := repaired.IncrementalExecutionPlanFrom(broken)
	if len(repairedPlan.Steps) == 0 {
		t.Fatal("repair revision must schedule the previously failed dependency chain")
	}
	if err := ValidateIncrementalExecutionPlanForSession(repairedPlan, repaired); err != nil {
		t.Fatalf("validate repaired plan: %v", err)
	}
	repairedReport, err := repaired.ExecuteIncrementalPlan(context.Background(), repairedPlan, 3)
	if err != nil {
		t.Fatalf("execute repaired plan: %v; report=%+v", err, repairedReport)
	}
	if repairedReport.Completed != len(repairedPlan.Steps) {
		t.Fatalf("completed=%d planned=%d; report=%+v", repairedReport.Completed, len(repairedPlan.Steps), repairedReport)
	}

	full, err := NewEvaluationSession(nil, repairedProgram, environment, 1012)
	if err != nil {
		t.Fatal(err)
	}
	want := readDifferentialMembers(t, full, "A", "B", "C", "D")
	got := readDifferentialMembers(t, repaired, "A", "B", "C", "D")
	for identity, expected := range want {
		if actual := got[identity]; actual != expected {
			t.Errorf("%s repaired incremental=%s full=%s", identity, actual, expected)
		}
	}
	if got[semantic.MemberIdentity{Section: "Main", Member: "A"}] != "10" ||
		got[semantic.MemberIdentity{Section: "Main", Member: "B"}] != "12" ||
		got[semantic.MemberIdentity{Section: "Main", Member: "C"}] != "15" {
		t.Errorf("repaired values = %+v", got)
	}
}
