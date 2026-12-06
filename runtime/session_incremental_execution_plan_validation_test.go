package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestValidateIncrementalExecutionPlanRejectsStaleEmptyPlan(t *testing.T) {
	err := ValidateIncrementalExecutionPlan(IncrementalExecutionPlan{CurrentRevision: 3}, 4)
	if err == nil || !strings.Contains(err.Error(), "revision") {
		t.Fatalf("error = %v, want revision mismatch", err)
	}
}

func TestValidateIncrementalExecutionPlanRejectsBadIndexesAndDuplicates(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	tests := []struct{name string; plan IncrementalExecutionPlan}{
		{"index", IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{{Index: 1, Members: []EvaluationPlanMember{{Identity:a}}}}}},
		{"duplicate", IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},{Index:1, Members: []EvaluationPlanMember{{Identity:a}}}}}},
		{"empty-step", IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{{Index:0}}}},
	}
	for _, tt := range tests { t.Run(tt.name, func(t *testing.T) {
		tt.plan.CurrentRevision = 9
		if err := ValidateIncrementalExecutionPlan(tt.plan, 9); err == nil { t.Fatal("expected invalid plan error") }
	})}
}

func TestValidateIncrementalExecutionPlanRequiresDependencyFirstOrder(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	plan := IncrementalExecutionPlan{CurrentRevision: 5, Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:a}}},
	}}
	if err := ValidateIncrementalExecutionPlan(plan, 5); err == nil || !strings.Contains(err.Error(), "dependency-first") {
		t.Fatalf("error = %v, want dependency-first validation", err)
	}
}

func TestValidateIncrementalExecutionPlanAcceptsUnaffectedDependenciesAndSCCEdges(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	base := semantic.MemberIdentity{Section:"Main", Member:"Base"}
	plan := IncrementalExecutionPlan{CurrentRevision: 2,
		Unaffected: []semantic.MemberIdentity{base},
		Steps: []IncrementalExecutionStep{{Index:0, Members: []EvaluationPlanMember{
			{Identity:a, Dependencies: []semantic.MemberIdentity{b, base}},
			{Identity:b, Dependencies: []semantic.MemberIdentity{a}},
		}}},
	}
	if err := ValidateIncrementalExecutionPlan(plan, 2); err != nil { t.Fatal(err) }
}

func TestValidateIncrementalExecutionPlanForSessionRejectsWrongGraphSnapshot(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 22)
	if err != nil { t.Fatal(err) }
	plan := session.IncrementalExecutionPlanFrom(session)
	plan.CurrentSnapshotVersion++
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil || !strings.Contains(err.Error(), "graph snapshot") {
		t.Fatalf("error = %v, want graph snapshot mismatch", err)
	}
}

func TestValidateIncrementalExecutionPlanForSessionRejectsSplitSCC(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = B; B = A;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 23)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	if len(snapshot.Components) != 1 || len(snapshot.Components[0].Members) != 2 { t.Fatalf("unexpected graph: %+v", snapshot) }
	plan := IncrementalExecutionPlan{CurrentRevision:23, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion(),
		Steps: []IncrementalExecutionStep{
			{Index:0, Members: []EvaluationPlanMember{snapshot.Components[0].Members[0]}},
			{Index:1, Members: []EvaluationPlanMember{snapshot.Components[0].Members[1]}},
		},
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil {
		t.Fatalf("error = %v, want SCC validation error", err)
	}
}

func TestValidateIncrementalExecutionPlanForSessionRejectsForgedDependencies(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 24)
	if err != nil { t.Fatal(err) }
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{CurrentRevision:24, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion()}
	for i, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index:i}
		for _, member := range component.Members {
			member.Dependencies = nil
			step.Members = append(step.Members, member)
		}
		plan.Steps = append(plan.Steps, step)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil || !strings.Contains(err.Error(), "dependency list") {
		t.Fatalf("error = %v, want dependency mismatch", err)
	}
}

func TestValidateIncrementalExecutionPlanForSessionRejectsOmittedMember(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = 2;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 25)
	if err != nil { t.Fatal(err) }
	plan := IncrementalExecutionPlan{CurrentRevision:25, CurrentSnapshotVersion:session.dependencyGraph.SnapshotVersion()}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil || !strings.Contains(err.Error(), "omitted") {
		t.Fatalf("error = %v, want omitted member error", err)
	}
}


func TestValidateIncrementalExecutionPlanForSessionHandlesWideIndependentGraph(t *testing.T) {
	const memberCount = 256
	var source strings.Builder
	source.WriteString("section Main;\n")
	for i := 0; i < memberCount; i++ {
		fmt.Fprintf(&source, "M%03d = %d;\n", i, i)
	}
	program := parseSessionProgram(t, source.String())
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 26)
	if err != nil { t.Fatal(err) }

	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision: 26,
		CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion(),
		Steps: make([]IncrementalExecutionStep, 0, len(snapshot.Components)),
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
	if len(plan.Steps) != memberCount {
		t.Fatalf("steps = %d, want %d independent SCCs", len(plan.Steps), memberCount)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil {
		t.Fatalf("validate wide independent graph: %v", err)
	}
}


func TestValidateIncrementalExecutionPlanForSessionRejectsForgedCycleFlag(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 27)
	if err != nil {
		t.Fatal(err)
	}
	plan := session.IncrementalExecutionPlanFrom(session)
	if len(plan.Steps) != 2 || plan.Steps[0].Cyclic || plan.Steps[1].Cyclic {
		t.Fatalf("unexpected acyclic plan: %+v", plan.Steps)
	}
	plan.Steps[0].Cyclic = true
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil || !strings.Contains(err.Error(), "cyclic flag") {
		t.Fatalf("error = %v, want forged cyclic flag rejection", err)
	}
}

func TestValidateIncrementalExecutionPlanForSessionRecognizesSelfCycle(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = A;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 28)
	if err != nil {
		t.Fatal(err)
	}
	plan := session.IncrementalExecutionPlanFrom(session)
	if len(plan.Steps) != 1 || !plan.Steps[0].Cyclic {
		t.Fatalf("self-reference should produce one cyclic SCC: %+v", plan.Steps)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil {
		t.Fatalf("valid self-cycle plan rejected: %v", err)
	}
	plan.Steps[0].Cyclic = false
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil || !strings.Contains(err.Error(), "cyclic flag") {
		t.Fatalf("error = %v, want missing self-cycle flag rejection", err)
	}
}


func TestValidateIncrementalExecutionPlanForSessionChecksMixedSCCCycleFlags(t *testing.T) {
	program := parseSessionProgram(t, `section Main;
		A = B;
		B = A;
		C = C;
		D = 10;
		E = D + 1;
	`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 29)
	if err != nil {
		t.Fatal(err)
	}
	plan := session.IncrementalExecutionPlanFrom(session)
	if len(plan.Steps) != 4 {
		t.Fatalf("steps = %d, want two cyclic SCCs and two acyclic SCCs: %+v", len(plan.Steps), plan.Steps)
	}
	cyclicCount := 0
	for _, step := range plan.Steps {
		if step.Cyclic {
			cyclicCount++
		}
	}
	if cyclicCount != 2 {
		t.Fatalf("cyclic SCC count = %d, want 2: %+v", cyclicCount, plan.Steps)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, session); err != nil {
		t.Fatalf("valid mixed-SCC plan rejected: %v", err)
	}

	for index := range plan.Steps {
		mutated := plan
		mutated.Steps = append([]IncrementalExecutionStep(nil), plan.Steps...)
		mutated.Steps[index].Cyclic = !mutated.Steps[index].Cyclic
		if err := ValidateIncrementalExecutionPlanForSession(mutated, session); err == nil || !strings.Contains(err.Error(), "cyclic flag") {
			t.Errorf("step %d forged cyclic flag error = %v, want cyclic flag rejection", index, err)
		}
	}
}
