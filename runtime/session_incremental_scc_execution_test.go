package runtime

import (
    "context"
    "testing"

    "github.com/jilieryuyi/go-m/semantic"
)

// A cycle introduced by an edit must fail as one SCC; after the cycle is
// repaired, the next incremental revision must recover and match full eval.
func TestIncrementalSCCFailureThenSplitRecoversAgainstFullEvaluation(t *testing.T) {
    environment := NewEnvironment(nil)
    initialProgram := parseSessionProgram(t, "section Main; shared A = 1; shared B = A + 1; shared C = B + 1; shared D = 100;")
    cyclicProgram := parseSessionProgram(t, "section Main; shared A = B; shared B = A; shared C = B + 1; shared D = 100;")
    repairedProgram := parseSessionProgram(t, "section Main; shared A = 10; shared B = A + 1; shared C = B + 1; shared D = 100;")

    initial, err := NewEvaluationSession(nil, initialProgram, environment, 1200)
    if err != nil { t.Fatal(err) }
    _ = readDifferentialMembers(t, initial, "A", "B", "C", "D")

    cyclic, _, err := NewIncrementalEvaluationSession(initial, cyclicProgram, environment, 1201)
    if err != nil { t.Fatal(err) }
    cyclicPlan := cyclic.IncrementalExecutionPlanFrom(initial)
    if err := ValidateIncrementalExecutionPlanForSession(cyclicPlan, cyclic); err != nil {
        t.Fatalf("validate cyclic plan: %v", err)
    }
    cyclicSteps := 0
    cyclicMembers := 0
    for _, step := range cyclicPlan.Steps {
        if step.Cyclic { cyclicSteps++; cyclicMembers += len(step.Members) }
    }
    if cyclicSteps != 1 || cyclicMembers != 2 {
        t.Fatalf("cycle plan has %d cyclic steps / %d members; want 1 / 2: %+v", cyclicSteps, cyclicMembers, cyclicPlan.Steps)
    }
    cyclicReport, cyclicErr := cyclic.ExecuteIncrementalPlan(context.Background(), cyclicPlan, 3)
    if cyclicErr == nil || cyclicReport.Failed == 0 {
        t.Fatalf("cyclic revision should fail as an SCC: err=%v report=%+v", cyclicErr, cyclicReport)
    }
    stable := semantic.MemberIdentity{Section: "Main", Member: "D"}
    for _, name := range []string{"A", "B", "C"} {
        identity := semantic.MemberIdentity{Section: "Main", Member: name}
        if _, ok := cyclicReport.Results[identity]; ok {
            t.Errorf("failed/blocked member %s was published: %+v", name, cyclicReport.Results)
        }
    }
    if _, ok := cyclic.ExportCompletedMemberValues().Lookup(stable); !ok {
        t.Errorf("independent D should remain available in inherited cache: %+v", cyclicReport)
    }

    repaired, _, err := NewIncrementalEvaluationSession(cyclic, repairedProgram, environment, 1202)
    if err != nil { t.Fatal(err) }
    repairedPlan := repaired.IncrementalExecutionPlanFrom(cyclic)
    if err := ValidateIncrementalExecutionPlanForSession(repairedPlan, repaired); err != nil {
        t.Fatalf("validate repaired plan: %v", err)
    }
    for _, step := range repairedPlan.Steps {
        if step.Cyclic { t.Fatalf("repaired graph retained cyclic SCC: %+v", repairedPlan.Steps) }
    }
    report, err := repaired.ExecuteIncrementalPlan(context.Background(), repairedPlan, 4)
    if err != nil { t.Fatalf("execute repaired plan: %v; report=%+v", err, report) }
    if report.Completed != len(repairedPlan.Steps) {
        t.Fatalf("completed=%d planned=%d: %+v", report.Completed, len(repairedPlan.Steps), report)
    }

    full, err := NewEvaluationSession(nil, repairedProgram, environment, 1302)
    if err != nil { t.Fatal(err) }
    want := readDifferentialMembers(t, full, "A", "B", "C", "D")
    got := readDifferentialMembers(t, repaired, "A", "B", "C", "D")
    for identity, expected := range want {
        if actual := got[identity]; actual != expected {
            t.Errorf("%s repaired incremental=%s full=%s", identity, actual, expected)
        }
    }
    expected := map[semantic.MemberIdentity]string{
        {Section: "Main", Member: "A"}: "10",
        {Section: "Main", Member: "B"}: "11",
        {Section: "Main", Member: "C"}: "12",
        stable: "100",
    }
    for identity, value := range expected {
        if got[identity] != value { t.Errorf("%s = %s, want %s", identity, got[identity], value) }
    }
}
