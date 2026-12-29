package runtime

import (
    "context"
    "testing"

    "github.com/jilieryuyi/go-m/semantic"
)

// Only successfully committed independent SCC values may cross a revision
// boundary after another branch failed and its dependents were blocked.
func TestIncrementalFailedBranchDoesNotLeakIntoDescendantCache(t *testing.T) {
    environment := NewEnvironment(nil)
    baseProgram := parseSessionProgram(t, "section Main; shared A = 1; shared B = A + 1; shared C = B + 1; shared D = 100;")
    brokenProgram := parseSessionProgram(t, "section Main; shared A = MissingName; shared B = A + 1; shared C = B + 1; shared D = 100;")
    repairedProgram := parseSessionProgram(t, "section Main; shared A = 10; shared B = A + 1; shared C = B + 1; shared D = 100;")

    base, err := NewEvaluationSession(nil, baseProgram, environment, 1400)
    if err != nil { t.Fatal(err) }
    _ = readDifferentialMembers(t, base, "A", "B", "C", "D")

    broken, _, err := NewIncrementalEvaluationSession(base, brokenProgram, environment, 1401)
    if err != nil { t.Fatal(err) }
    brokenPlan := broken.IncrementalExecutionPlanFrom(base)
    if err := ValidateIncrementalExecutionPlanForSession(brokenPlan, broken); err != nil { t.Fatal(err) }
    report, runErr := broken.ExecuteIncrementalPlan(context.Background(), brokenPlan, 4)
    if runErr == nil { t.Fatal("broken branch unexpectedly succeeded") }
    if report.Failed != 1 || report.Blocked != 2 || report.Completed != 0 {
        t.Fatalf("failed/blocked/completed = %d/%d/%d; want 1/2/0: %+v", report.Failed, report.Blocked, report.Completed, report.Steps)
    }
    independent := semantic.MemberIdentity{Section: "Main", Member: "D"}
    for _, name := range []string{"A", "B", "C"} {
        identity := semantic.MemberIdentity{Section: "Main", Member: name}
        if _, ok := broken.ExportCompletedMemberValues().Lookup(identity); ok {
            t.Errorf("failed branch member %s entered completed cache", name)
        }
    }
    if _, ok := broken.ExportCompletedMemberValues().Lookup(independent); !ok {
        t.Fatal("successful independent D missing from completed cache")
    }

    repaired, _, retention, err := NewIncrementalEvaluationSessionWithReport(broken, repairedProgram, environment, 1402)
    if err != nil { t.Fatal(err) }
    if retention.Retained != 1 {
        t.Fatalf("descendant retained %d values; want only independent D: %+v", retention.Retained, retention)
    }
    stats := repaired.Stats()
    if stats.ReusedMembers != 1 || stats.CompletedMembers != 1 {
        t.Fatalf("descendant cache stats reused/completed=%d/%d; want 1/1: %+v", stats.ReusedMembers, stats.CompletedMembers, stats)
    }
    statuses := repaired.MemberStatuses()
    reused := make(map[semantic.MemberIdentity]bool)
    for _, status := range statuses {
        if status.Reused { reused[status.Identity] = true }
    }
    if len(reused) != 1 || !reused[independent] {
        t.Fatalf("descendant reused members = %+v; want only D", reused)
    }
    plan := repaired.IncrementalExecutionPlanFrom(broken)
    if err := ValidateIncrementalExecutionPlanForSession(plan, repaired); err != nil { t.Fatal(err) }
    for _, step := range plan.Steps {
        for _, member := range step.Members {
            if member.Identity == independent { t.Fatal("unaffected D was scheduled again") }
        }
    }
    result, err := repaired.ExecuteIncrementalPlan(context.Background(), plan, 3)
    if err != nil { t.Fatalf("execute repaired branch: %v; report=%+v", err, result) }
    if result.Completed != len(plan.Steps) {
        t.Fatalf("completed=%d planned=%d: %+v", result.Completed, len(plan.Steps), result)
    }
    got := readDifferentialMembers(t, repaired, "A", "B", "C", "D")
    if got[semantic.MemberIdentity{Section: "Main", Member: "A"}] != "10" ||
        got[semantic.MemberIdentity{Section: "Main", Member: "B"}] != "11" ||
        got[semantic.MemberIdentity{Section: "Main", Member: "C"}] != "12" ||
        got[independent] != "100" {
        t.Fatalf("repaired values = %+v", got)
    }
}
