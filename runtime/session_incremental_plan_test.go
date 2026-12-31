package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluationSessionIncrementalPlanIsNonForcingAndDependencyFirst(t *testing.T) {
	parentProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = A + 1; shared C = B + 1; shared D = 99;`)
	childProgram := parseSessionProgram(t, `section Main; shared A = 2; shared B = A + 1; shared C = B + 1; shared D = 99;`)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	child, err := NewEvaluationSession(nil, childProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	assertPending := func(label string, session *EvaluationSession) {
		t.Helper()
		for _, status := range session.MemberStatuses() {
			if status.State != ThunkPending || status.Reused {
				t.Fatalf("%s planning forced/reused member: %+v", label, status)
			}
		}
	}
	assertPending("parent before", parent)
	assertPending("child before", child)

	plan := child.IncrementalPlanFrom(parent, semantic.IncrementalAnalysisOptions{IncludeInvalidationPaths: true})
	if len(plan.Diff.Modified) != 1 || plan.Diff.Modified[0].Identity != (semantic.MemberIdentity{Section: "Main", Member: "A"}) {
		t.Fatalf("plan diff modifications = %+v; want only Main!A", plan.Diff.Modified)
	}
	if len(plan.AffectedMembers) != 3 {
		t.Fatalf("affected members = %d; want A, B, C", len(plan.AffectedMembers))
	}
	if len(plan.Components) != 3 {
		t.Fatalf("affected SCC components = %d; want three dependency-first components", len(plan.Components))
	}
	if len(plan.InvalidationPaths) == 0 {
		t.Fatal("requested invalidation paths are missing")
	}
	assertPending("parent after", parent)
	assertPending("child after", child)

	withoutPaths := child.IncrementalPlanFrom(parent, semantic.IncrementalAnalysisOptions{})
	if withoutPaths.InvalidationPaths != nil {
		t.Fatalf("default plan includes invalidation paths: %+v", withoutPaths.InvalidationPaths)
	}
	if len(withoutPaths.AffectedMembers) != len(plan.AffectedMembers) {
		t.Fatalf("path-free plan affected %d members; full plan affected %d", len(withoutPaths.AffectedMembers), len(plan.AffectedMembers))
	}

	clone := plan.Clone()
	if len(clone.Components) != len(plan.Components) {
		t.Fatalf("cloned plan components = %d; want %d", len(clone.Components), len(plan.Components))
	}
	clone.Components[0][0] = semantic.MemberIdentity{Section: "Mutated", Member: "OnlyClone"}
	if plan.Components[0][0] == (semantic.MemberIdentity{Section: "Mutated", Member: "OnlyClone"}) {
		t.Fatal("mutating cloned plan changed original plan containers")
	}
}

func TestEvaluationSessionIncrementalPlanHandlesNilInputs(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.IncrementalPlanFrom(nil, semantic.IncrementalAnalysisOptions{}); len(got.AffectedMembers) != 0 {
		t.Fatalf("nil previous plan affected %d members; want none", len(got.AffectedMembers))
	}
	var nilSession *EvaluationSession
	if got := nilSession.IncrementalPlanFrom(session, semantic.IncrementalAnalysisOptions{}); len(got.AffectedMembers) != 0 {
		t.Fatalf("nil receiver plan affected %d members; want none", len(got.AffectedMembers))
	}
}
