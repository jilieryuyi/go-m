package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphRevisionExecutionScheduleTopologicalStages(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out-a",NodeID:"root-a"},{OutputName:"out-b",NodeID:"root-b"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root-a",PlanNodeID:"pa",Operation:"Project",Column:"out-a"},
			{ID:"root-b",PlanNodeID:"pb",Operation:"Project",Column:"out-b"},
			{ID:"shared",PlanNodeID:"s",Operation:"Transform",Column:"x"},
			{ID:"left",PlanNodeID:"l",Operation:"Source",Column:"l",Terminal:true},
			{ID:"right",PlanNodeID:"r",Operation:"Source",Column:"r",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{
			{From:"root-a",To:"shared"},
			{From:"root-b",To:"shared"},
			{From:"shared",To:"left"},
			{From:"shared",To:"right"},
		},
	}
	plan:=TableLineageGraphRevisionExecutionPlan{Recompute:[]TableLineageNodeExecutionDecision{
		{NodeID:"root-a"},{NodeID:"root-b"},{NodeID:"shared"},{NodeID:"left"},{NodeID:"right"},
	}}
	got,err:=BuildTableLineageGraphRevisionExecutionSchedule(graph,plan)
	if err!=nil { t.Fatal(err) }
	if len(got.Stages)!=3 { t.Fatalf("expected 3 dependency stages, got %#v",got.Stages) }
	if !reflect.DeepEqual(got.Stages[0].Nodes,[]TableLineageScheduledNode{
		{NodeID:"left",OutputNames:[]string{"out-a","out-b"}},
		{NodeID:"right",OutputNames:[]string{"out-a","out-b"}},
	}) { t.Fatalf("stage 0 = %#v",got.Stages[0]) }
	if len(got.Stages[1].Nodes)!=1 || got.Stages[1].Nodes[0].NodeID!="shared" { t.Fatalf("stage 1 = %#v",got.Stages[1]) }
	if !reflect.DeepEqual(got.Stages[2].Nodes,[]TableLineageScheduledNode{
		{NodeID:"root-a",OutputNames:[]string{"out-a"}},
		{NodeID:"root-b",OutputNames:[]string{"out-b"}},
	}) { t.Fatalf("stage 2 = %#v",got.Stages[2]) }
	if !reflect.DeepEqual(got.Outputs,[]TableLineageOutputExecutionSchedule{
		{OutputName:"out-a",NodeIDs:[]string{"left","right","shared","root-a"}},
		{OutputName:"out-b",NodeIDs:[]string{"left","right","shared","root-b"}},
	}) { t.Fatalf("output schedules = %#v",got.Outputs) }
}

func TestBuildTableLineageGraphRevisionExecutionScheduleTreatsReusableAsSatisfied(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"cached",PlanNodeID:"c",Operation:"Source",Column:"x",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"cached"}},
	}
	plan:=TableLineageGraphRevisionExecutionPlan{
		Recompute:[]TableLineageNodeExecutionDecision{{NodeID:"root"}},
		Reusable:[]TableLineageCachedNodeLookup{{AfterNodeID:"cached",Hit:true}},
	}
	got,err:=BuildTableLineageGraphRevisionExecutionSchedule(graph,plan)
	if err!=nil { t.Fatal(err) }
	if len(got.Stages)!=1 || len(got.Stages[0].Nodes)!=1 || got.Stages[0].Nodes[0].NodeID!="root" {
		t.Fatalf("unexpected stages: %#v",got.Stages)
	}
	if !reflect.DeepEqual(got.ReusedNodeIDs,[]string{"cached"}) { t.Fatalf("reused nodes = %v",got.ReusedNodeIDs) }
}

func TestBuildTableLineageGraphRevisionExecutionScheduleRejectsIncompleteAndCyclicPlans(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"a"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"a",PlanNodeID:"a",Operation:"Map",Column:"a"},
			{ID:"b",PlanNodeID:"b",Operation:"Map",Column:"b"},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"a",To:"b"},{From:"b",To:"a"}},
	}
	if _,err:=BuildTableLineageGraphRevisionExecutionSchedule(graph,TableLineageGraphRevisionExecutionPlan{});err==nil { t.Fatal("expected incomplete plan error") }
	plan:=TableLineageGraphRevisionExecutionPlan{Recompute:[]TableLineageNodeExecutionDecision{{NodeID:"a"},{NodeID:"b"}}}
	if _,err:=BuildTableLineageGraphRevisionExecutionSchedule(graph,plan);err==nil { t.Fatal("expected cycle error") }
}

func TestBuildTableLineageGraphRevisionExecutionScheduleRejectsReusableCacheMiss(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p", Operation: "Project", Column: "out"},
		},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Reusable: []TableLineageCachedNodeLookup{{AfterNodeID: "root", Hit: false}},
	}
	if _, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan); err == nil {
		t.Fatal("expected reusable cache miss to be rejected")
	}
}
