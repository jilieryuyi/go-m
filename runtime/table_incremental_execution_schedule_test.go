package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableIncrementalExecutionScheduleDeduplicatesSharedDependencies(t *testing.T) {
	plan := TableColumnIncrementalRecomputePlan{BeforeVersionID:"v1", AfterVersionID:"v2", RecomputeOutputs:[]string{"outB","outA"}, ReuseCandidates:[]string{"stable"}, ReviewRequiredOutputs:[]string{"uncertain"}, RemovedOutputs:[]string{"old"}}
	graphs := []ColumnLineageGraph{
		{OutputName:"outA", Nodes:[]ColumnLineageGraphNode{
			{ID:"a-root",PlanNodeID:"project-a",Operation:"Project",Column:"outA"},
			{ID:"a-filter",PlanNodeID:"shared-filter",Operation:"Filter",Column:"filteredA"},
			{ID:"a-source",PlanNodeID:"source",Operation:"Source",Column:"sourceA",Terminal:true},
		}, Edges:[]ColumnLineageGraphEdge{{From:"a-root",To:"a-filter"},{From:"a-filter",To:"a-source"}}},
		{OutputName:"outB", Nodes:[]ColumnLineageGraphNode{
			{ID:"b-root",PlanNodeID:"project-b",Operation:"Project",Column:"outB"},
			{ID:"b-filter",PlanNodeID:"shared-filter",Operation:"Filter",Column:"filteredB"},
			{ID:"b-source",PlanNodeID:"source",Operation:"Source",Column:"sourceB",Terminal:true},
		}, Edges:[]ColumnLineageGraphEdge{{From:"b-root",To:"b-filter"},{From:"b-filter",To:"b-source"}}},
	}
	got, err := BuildTableIncrementalExecutionSchedule(plan, graphs)
	if err != nil { t.Fatal(err) }
	if got.UniqueTaskCount != 4 { t.Fatalf("unique tasks = %d, want 4", got.UniqueTaskCount) }
	if len(got.Stages) != 3 { t.Fatalf("stages = %d, want 3", len(got.Stages)) }
	if !reflect.DeepEqual(got.Stages[0].Tasks[0].PlanNodeID, "source") { t.Fatalf("first stage = %#v", got.Stages[0]) }
	if len(got.Stages[1].Tasks) != 1 || got.Stages[1].Tasks[0].PlanNodeID != "shared-filter" || !reflect.DeepEqual(got.Stages[1].Tasks[0].Outputs, []string{"outA","outB"}) { t.Fatalf("shared stage = %#v", got.Stages[1]) }
	if len(got.Stages[2].Tasks) != 2 { t.Fatalf("last stage = %#v", got.Stages[2]) }
	if !reflect.DeepEqual(got.ReuseCandidates, []string{"stable"}) || !reflect.DeepEqual(got.ReviewRequiredOutputs, []string{"uncertain"}) { t.Fatalf("decision partitions lost: %#v", got) }
}

func TestBuildTableIncrementalExecutionScheduleDetectsCycle(t *testing.T) {
	plan := TableColumnIncrementalRecomputePlan{RecomputeOutputs:[]string{"out"}}
	graph := ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{
		{ID:"a",PlanNodeID:"A",Operation:"A",Column:"a"},
		{ID:"b",PlanNodeID:"B",Operation:"B",Column:"b"},
	},Edges:[]ColumnLineageGraphEdge{{From:"a",To:"b"},{From:"b",To:"a"}}}
	if _, err := BuildTableIncrementalExecutionSchedule(plan, []ColumnLineageGraph{graph}); err == nil { t.Fatal("expected dependency cycle error") }
}

func TestBuildTableIncrementalExecutionScheduleRejectsConflictingPlanNodeIdentity(t *testing.T) {
	plan := TableColumnIncrementalRecomputePlan{RecomputeOutputs:[]string{"one","two"}}
	graphs := []ColumnLineageGraph{
		{OutputName:"one",Nodes:[]ColumnLineageGraphNode{{ID:"one-root",PlanNodeID:"shared",Operation:"Project",Column:"one",Terminal:true}}},
		{OutputName:"two",Nodes:[]ColumnLineageGraphNode{{ID:"two-root",PlanNodeID:"shared",Operation:"Filter",Column:"two",Terminal:true}}},
	}
	if _, err := BuildTableIncrementalExecutionSchedule(plan, graphs); err == nil { t.Fatal("expected conflicting operation error") }
}

func TestBuildTableIncrementalExecutionScheduleRequiresGraphsForRecomputeOutputs(t *testing.T) {
	plan := TableColumnIncrementalRecomputePlan{RecomputeOutputs:[]string{"missing"}}
	if _, err := BuildTableIncrementalExecutionSchedule(plan, nil); err == nil { t.Fatal("expected missing graph error") }
}
