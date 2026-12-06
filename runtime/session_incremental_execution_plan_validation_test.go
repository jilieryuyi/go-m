package runtime

import (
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
