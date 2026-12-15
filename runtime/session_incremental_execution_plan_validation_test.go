package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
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


func TestValidateIncrementalExecutionPlanRejectsEmptyDependencyIdentity(t *testing.T) {
	owner := semantic.MemberIdentity{Section: "Main", Member: "A"}
	tests := []struct {
		name string
		dependency semantic.MemberIdentity
	}{
		{name: "empty section", dependency: semantic.MemberIdentity{Member: "B"}},
		{name: "empty member", dependency: semantic.MemberIdentity{Section: "Main"}},
		{name: "empty identity", dependency: semantic.MemberIdentity{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := IncrementalExecutionPlan{
				CurrentRevision: 5,
				Steps: []IncrementalExecutionStep{{
					Index: 0,
					Members: []EvaluationPlanMember{{
						Identity: owner,
						Dependencies: []semantic.MemberIdentity{tt.dependency},
					}},
				}},
			}
			if err := ValidateIncrementalExecutionPlan(plan, 5); err == nil || !strings.Contains(err.Error(), "empty member identity") {
				t.Fatalf("error = %v, want empty dependency identity rejection", err)
			}
		})
	}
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

func TestValidateIncrementalExecutionPlanForSessionRejectsMetadataWithoutGraph(t *testing.T) {
	program := parseSessionProgram(t, `42`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 43)
	if err != nil {
		t.Fatal(err)
	}
	if session.dependencyGraph != nil {
		t.Skip("empty program currently initializes an empty dependency graph")
	}
	base := IncrementalExecutionPlan{CurrentRevision: 43}
	tests := []struct {
		name string
		mutate func(*IncrementalExecutionPlan)
	}{
		{name: "removed member", mutate: func(p *IncrementalExecutionPlan) {
			p.Removed = []semantic.MemberIdentity{{Section: "Main", Member: "Gone"}}
		}},
		{name: "added diff", mutate: func(p *IncrementalExecutionPlan) {
			p.Diff.Added = []semantic.MemberChange{{Identity: semantic.MemberIdentity{Section: "Main", Member: "New"}, Kind: semantic.MemberAdded, Current: &ast.SectionMember{}}}
		}},
		{name: "ambiguous diff", mutate: func(p *IncrementalExecutionPlan) {
			p.Diff.Ambiguous = []semantic.MemberIdentity{{Section: "Main", Member: "Maybe"}}
		}},
		{name: "current snapshot version", mutate: func(p *IncrementalExecutionPlan) {
			p.CurrentSnapshotVersion = 1
		}},
		{name: "previous snapshot version", mutate: func(p *IncrementalExecutionPlan) {
			p.PreviousSnapshotVersion = 1
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := base
			tt.mutate(&plan)
			if err := ValidateIncrementalExecutionPlanForSession(plan, session); err == nil {
				t.Fatal("expected graph-less plan metadata to be rejected")
			}
		})
	}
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


func fullPlanFromSnapshot(t *testing.T, session *EvaluationSession) IncrementalExecutionPlan {
	t.Helper()
	snapshot := session.PlanSnapshot()
	plan := IncrementalExecutionPlan{
		CurrentRevision:        session.revision,
		CurrentSnapshotVersion: session.dependencyGraph.SnapshotVersion(),
		Steps:                  make([]IncrementalExecutionStep, 0, len(snapshot.Components)),
	}
	for _, component := range snapshot.Components {
		step := IncrementalExecutionStep{Index: len(plan.Steps), Cyclic: len(component.Members) > 1}
		for _, member := range component.Members {
			for _, dependency := range member.Dependencies {
				if dependency == member.Identity {
					step.Cyclic = true
				}
			}
			step.Members = append(step.Members, EvaluationPlanMember{
				Identity:     member.Identity,
				Dependencies: append([]semantic.MemberIdentity(nil), member.Dependencies...),
			})
		}
		plan.Steps = append(plan.Steps, step)
	}
	return plan
}

func TestValidateIncrementalExecutionPlanForSessionRejectsForgedCycleFlag(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1; B = A + 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 27)
	if err != nil {
		t.Fatal(err)
	}
	plan := fullPlanFromSnapshot(t, session)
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
	plan := fullPlanFromSnapshot(t, session)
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
	plan := fullPlanFromSnapshot(t, session)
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


func TestValidateIncrementalExecutionPlanChecksRemovedMetadata(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main;
		A = 1;
		B = A + 1;
		C = B + 1;
	`)
	currentProgram := parseSessionProgram(t, `section Main;
		A = 1;
		C = 100;
	`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 30)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, NewEnvironment(nil), 31)
	if err != nil {
		t.Fatal(err)
	}
	plan := current.IncrementalExecutionPlanFrom(previous)
	if len(plan.Removed) != 1 || plan.Removed[0] != (semantic.MemberIdentity{Section: "Main", Member: "B"}) {
		t.Fatalf("removed identities = %+v, want Main!B", plan.Removed)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, current); err != nil {
		t.Fatalf("valid removal metadata rejected: %v", err)
	}

	t.Run("omitted from plan list", func(t *testing.T) {
		mutated := plan
		mutated.Removed = nil
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "does not match dependency diff") {
			t.Fatalf("error = %v, want removed/diff mismatch", err)
		}
	})
	t.Run("duplicate plan identity", func(t *testing.T) {
		mutated := plan
		mutated.Removed = append(append([]semantic.MemberIdentity(nil), plan.Removed...), plan.Removed[0])
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "more than once") {
			t.Fatalf("error = %v, want duplicate removal rejection", err)
		}
	})
	t.Run("inconsistent diff kind", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Removed[0].Kind = semantic.MemberModified
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "inconsistent removal metadata") {
			t.Fatalf("error = %v, want inconsistent removal metadata", err)
		}
	})
	t.Run("removed identity still current", func(t *testing.T) {
		mutated := plan
		mutated.Removed = append([]semantic.MemberIdentity(nil), plan.Removed...)
		mutated.Diff = plan.Diff.Clone()
		mutated.Removed[0] = semantic.MemberIdentity{Section: "Main", Member: "A"}
		mutated.Diff.Removed[0].Identity = mutated.Removed[0]
		if err := ValidateIncrementalExecutionPlanForSession(mutated, current); err == nil || !strings.Contains(err.Error(), "still present") {
			t.Fatalf("error = %v, want current-graph removal rejection", err)
		}
	})
}


func TestValidateIncrementalExecutionPlanChecksChangeDiffMetadata(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main;
		A = B;
		B = 1;
		Stable = 9;
	`)
	currentProgram := parseSessionProgram(t, `section Main;
		A = C + 1;
		B = 1;
		C = 2;
		Stable = 9;
	`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 32)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, NewEnvironment(nil), 33)
	if err != nil {
		t.Fatal(err)
	}
	plan := current.IncrementalExecutionPlanFrom(previous)
	if len(plan.Diff.Added) != 1 || len(plan.Diff.Modified) != 1 || len(plan.Diff.DependenciesChanged) != 1 {
		t.Fatalf("unexpected change diff: %+v", plan.Diff)
	}
	if len(plan.Diff.AddedEdges) != 1 || len(plan.Diff.RemovedEdges) != 1 {
		t.Fatalf("unexpected edge diff: added=%+v removed=%+v", plan.Diff.AddedEdges, plan.Diff.RemovedEdges)
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, current); err != nil {
		t.Fatalf("valid mixed change diff rejected: %v", err)
	}

	t.Run("added metadata has previous declaration", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Added[0].Previous = mutated.Diff.Added[0].Current
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "inconsistent change metadata") {
			t.Fatalf("error = %v, want added metadata rejection", err)
		}
	})
	t.Run("changed member identity omitted from schedule", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Modified[0].Identity = semantic.MemberIdentity{Section: "Main", Member: "Ghost"}
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "absent from scheduled steps") {
			t.Fatalf("error = %v, want missing changed member rejection", err)
		}
	})
	t.Run("duplicate added edge", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.AddedEdges = append(mutated.Diff.AddedEdges, mutated.Diff.AddedEdges[0])
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "occurs more than once") {
			t.Fatalf("error = %v, want duplicate edge rejection", err)
		}
	})
	t.Run("edge consumer missing dependency change", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.DependenciesChanged = nil
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "absent from dependencies-changed") {
			t.Fatalf("error = %v, want edge consumer mismatch", err)
		}
	})
	t.Run("ambiguous member also modified", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Ambiguous = append(mutated.Diff.Ambiguous, mutated.Diff.Modified[0].Identity)
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "also modified") {
			t.Fatalf("error = %v, want ambiguous/modified overlap rejection", err)
		}
	})
}


func TestValidateIncrementalExecutionPlanChecksModificationAndEdgeMetadata(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main;
		A = B;
		B = 1;
		Stable = 9;
	`)
	currentProgram := parseSessionProgram(t, `section Main;
		A = C + 1;
		B = 1;
		C = 2;
		Stable = 9;
	`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 34)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, NewEnvironment(nil), 35)
	if err != nil {
		t.Fatal(err)
	}
	plan := current.IncrementalExecutionPlanFrom(previous)
	if err := ValidateIncrementalExecutionPlanForSession(plan, current); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}

	t.Run("modified entry without reason", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Modified[0].ModificationKinds = 0
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "invalid modification kinds") {
			t.Fatalf("error = %v, want missing modification reason rejection", err)
		}
	})
	t.Run("modified entry with unknown reason", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Modified[0].ModificationKinds = ^semantic.MemberModificationKind(0)
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "invalid modification kinds") {
			t.Fatalf("error = %v, want unknown modification reason rejection", err)
		}
	})
	t.Run("added entry carries modification reason", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Added[0].ModificationKinds = semantic.MemberValueChanged
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "has modification kinds") {
			t.Fatalf("error = %v, want added modification reason rejection", err)
		}
	})
	t.Run("edge both added and removed", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.RemovedEdges = append(mutated.Diff.RemovedEdges, mutated.Diff.AddedEdges[0])
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "both added and removed") {
			t.Fatalf("error = %v, want contradictory edge rejection", err)
		}
	})
	t.Run("dependency change without edge", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.AddedEdges = nil
		mutated.Diff.RemovedEdges = nil
		if err := ValidateIncrementalExecutionPlan(mutated, current.revision); err == nil || !strings.Contains(err.Error(), "has no added or removed dependency edge") {
			t.Fatalf("error = %v, want missing edge evidence rejection", err)
		}
	})
}


func TestValidateIncrementalExecutionPlanRejectsDuplicateMemberDependencies(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	plan := IncrementalExecutionPlan{
		CurrentRevision: 1,
		Steps: []IncrementalExecutionStep{{
			Index: 0,
			Members: []EvaluationPlanMember{{
				Identity: a,
				Dependencies: []semantic.MemberIdentity{b, b},
			}},
		}},
		Unaffected: []semantic.MemberIdentity{b},
	}
	if err := ValidateIncrementalExecutionPlan(plan, 1); err == nil || !strings.Contains(err.Error(), "occurs more than once") {
		t.Fatalf("error = %v, want duplicate dependency rejection", err)
	}
}


func TestValidateIncrementalExecutionPlanForSessionBindsEdgeDiffToCurrentGraph(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main;
		A = B;
		B = 1;
		Stable = 9;
	`)
	currentProgram := parseSessionProgram(t, `section Main;
		A = C + 1;
		B = 1;
		C = 2;
		Stable = 9;
	`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 41)
	if err != nil { t.Fatal(err) }
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, NewEnvironment(nil), 42)
	if err != nil { t.Fatal(err) }
	plan := current.IncrementalExecutionPlanFrom(previous)
	if err := ValidateIncrementalExecutionPlanForSession(plan, current); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}

	t.Run("added edge absent from graph", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.AddedEdges[0].Dependency = semantic.MemberIdentity{Section: "Main", Member: "B"}
		if err := ValidateIncrementalExecutionPlanForSession(mutated, current); err == nil || !strings.Contains(err.Error(), "absent from current session graph") {
			t.Fatalf("error = %v, want added edge graph mismatch", err)
		}
	})
	t.Run("removed edge still present", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.RemovedEdges[0].Dependency = semantic.MemberIdentity{Section: "Main", Member: "C"}
		if err := ValidateIncrementalExecutionPlanForSession(mutated, current); err == nil || !strings.Contains(err.Error(), "still present in current session graph") {
			t.Fatalf("error = %v, want removed edge graph mismatch", err)
		}
	})
	t.Run("added member absent from graph", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Added[0].Identity = semantic.MemberIdentity{Section: "Main", Member: "Ghost"}
		if err := ValidateIncrementalExecutionPlanForSession(mutated, current); err == nil || !strings.Contains(err.Error(), "added diff member") {
			t.Fatalf("error = %v, want added member graph mismatch", err)
		}
	})
}


func TestValidateIncrementalExecutionPlanBetweenSessionsBindsPreviousRevisionAndSnapshot(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main; A = 1; B = A; Gone = 9; Stable = 9;`)
	currentProgram := parseSessionProgram(t, `section Main; A = 2; B = C; C = 3; Stable = 9;`)
	previous, err := NewEvaluationSession(nil, previousProgram, NewEnvironment(nil), 901)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := NewIncrementalEvaluationSession(previous, currentProgram, NewEnvironment(nil), 902)
	if err != nil {
		t.Fatal(err)
	}
	plan := current.IncrementalExecutionPlanFrom(previous)
	if err := ValidateIncrementalExecutionPlanBetweenSessions(plan, previous, current); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}

	t.Run("wrong previous revision", func(t *testing.T) {
		mutated := plan
		mutated.PreviousRevision++
		if err := ValidateIncrementalExecutionPlanBetweenSessions(mutated, previous, current); err == nil || !strings.Contains(err.Error(), "previous revision") {
			t.Fatalf("error = %v, want previous revision mismatch", err)
		}
	})
	t.Run("forged removed member", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.Removed[0].Identity = semantic.MemberIdentity{Section: "Main", Member: "NotGone"}
		if err := ValidateIncrementalExecutionPlanBetweenSessions(mutated, previous, current); err == nil || !strings.Contains(err.Error(), "diff does not match") {
			t.Fatalf("error = %v, want old-graph diff mismatch", err)
		}
	})
	t.Run("missing added edge evidence", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.AddedEdges = nil
		if err := ValidateIncrementalExecutionPlanBetweenSessions(mutated, previous, current); err == nil || !strings.Contains(err.Error(), "diff does not match") {
			t.Fatalf("error = %v, want added-edge diff mismatch", err)
		}
	})
	t.Run("missing removed edge evidence", func(t *testing.T) {
		mutated := plan
		mutated.Diff = plan.Diff.Clone()
		mutated.Diff.RemovedEdges = nil
		if err := ValidateIncrementalExecutionPlanBetweenSessions(mutated, previous, current); err == nil || !strings.Contains(err.Error(), "diff does not match") {
			t.Fatalf("error = %v, want removed-edge diff mismatch", err)
		}
	})
	t.Run("wrong previous snapshot", func(t *testing.T) {
		mutated := plan
		mutated.PreviousSnapshotVersion++
		if err := ValidateIncrementalExecutionPlanBetweenSessions(mutated, previous, current); err == nil || !strings.Contains(err.Error(), "previous graph snapshot") {
			t.Fatalf("error = %v, want previous snapshot mismatch", err)
		}
	})
}
