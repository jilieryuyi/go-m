package runtime

import (
	"strings"
	"testing"
)

func validationFixture() (TableLineageGraph, TableLineageGraphRevisionExecutionPlan) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p", Operation: "Project", Column: "out"},
			{ID: "cached", PlanNodeID: "s", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "cached"}},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root"}},
		Reusable: []TableLineageCachedNodeLookup{{AfterNodeID: "cached", Hit: true}},
		RemovedNodeIDs: []string{"old"},
	}
	return graph, plan
}

func TestValidateTableLineageGraphRevisionExecutionPlanAcceptsCompletePartition(t *testing.T) {
	graph, plan := validationFixture()
	if err := ValidateTableLineageGraphRevisionExecutionPlan(graph, plan); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
}

func TestValidateTableLineageGraphRevisionExecutionPlanRejectsInvalidCoverage(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*TableLineageGraphRevisionExecutionPlan)
		want string
	}{
		{"missing node", func(p *TableLineageGraphRevisionExecutionPlan) { p.Reusable = nil }, "covers"},
		{"duplicate recompute", func(p *TableLineageGraphRevisionExecutionPlan) { p.Recompute = append(p.Recompute, p.Recompute[0]) }, "appears in both"},
		{"recompute and reusable overlap", func(p *TableLineageGraphRevisionExecutionPlan) { p.Reusable[0].AfterNodeID = "root" }, "appears in both"},
		{"cache miss marked reusable", func(p *TableLineageGraphRevisionExecutionPlan) { p.Reusable[0].Hit = false }, "no cache hit"},
		{"unknown node", func(p *TableLineageGraphRevisionExecutionPlan) { p.Recompute[0].NodeID = "unknown" }, "unknown recompute"},
		{"removed node still present", func(p *TableLineageGraphRevisionExecutionPlan) { p.RemovedNodeIDs = []string{"root"} }, "still present"},
		{"duplicate removed node", func(p *TableLineageGraphRevisionExecutionPlan) { p.RemovedNodeIDs = []string{"old", "old"} }, "duplicate removed"},
		{"empty removed node", func(p *TableLineageGraphRevisionExecutionPlan) { p.RemovedNodeIDs = []string{""} }, "empty removed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			graph, plan := validationFixture()
			tt.mutate(&plan)
			err := ValidateTableLineageGraphRevisionExecutionPlan(graph, plan)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}
