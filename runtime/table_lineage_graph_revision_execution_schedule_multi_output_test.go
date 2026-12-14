package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphRevisionExecutionScheduleSharedCachedDependencyAcrossOutputs(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out-a", NodeID: "root-a"},
			{OutputName: "out-b", NodeID: "root-b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root-a", PlanNodeID: "pa", Operation: "Project", Column: "out-a"},
			{ID: "root-b", PlanNodeID: "pb", Operation: "Project", Column: "out-b"},
			{ID: "shared", PlanNodeID: "s", Operation: "Transform", Column: "x"},
			{ID: "cached", PlanNodeID: "c", Operation: "Source", Column: "x", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root-a", To: "shared"},
			{From: "root-b", To: "shared"},
			{From: "shared", To: "cached"},
		},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: []TableLineageNodeExecutionDecision{
			{NodeID: "root-a"},
			{NodeID: "root-b"},
			{NodeID: "shared"},
		},
		Reusable: []TableLineageCachedNodeLookup{
			{AfterNodeID: "cached", Hit: true, Value: "cached-value"},
		},
	}

	got, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan)
	if err != nil {
		t.Fatal(err)
	}
	want := TableLineageGraphRevisionExecutionSchedule{
		Stages: []TableLineageExecutionStage{
			{Index: 0, Nodes: []TableLineageScheduledNode{
				{NodeID: "shared", OutputNames: []string{"out-a", "out-b"}},
			}},
			{Index: 1, Nodes: []TableLineageScheduledNode{
				{NodeID: "root-a", OutputNames: []string{"out-a"}},
				{NodeID: "root-b", OutputNames: []string{"out-b"}},
			}},
		},
		Outputs: []TableLineageOutputExecutionSchedule{
			{OutputName: "out-a", NodeIDs: []string{"shared", "root-a"}},
			{OutputName: "out-b", NodeIDs: []string{"shared", "root-b"}},
		},
		ReusedNodeIDs: []string{"cached"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("schedule mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestBuildTableLineageGraphRevisionExecutionScheduleStableAcrossGraphStorageOrder(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out-a", NodeID: "root-a"},
			{OutputName: "out-b", NodeID: "root-b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root-a", PlanNodeID: "pa", Operation: "Project", Column: "out-a"},
			{ID: "root-b", PlanNodeID: "pb", Operation: "Project", Column: "out-b"},
			{ID: "shared", PlanNodeID: "s", Operation: "Transform", Column: "x"},
			{ID: "left", PlanNodeID: "l", Operation: "Source", Column: "l", Terminal: true},
			{ID: "right", PlanNodeID: "r", Operation: "Source", Column: "r", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root-a", To: "shared"},
			{From: "root-b", To: "shared"},
			{From: "shared", To: "left"},
			{From: "shared", To: "right"},
		},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: []TableLineageNodeExecutionDecision{
			{NodeID: "root-a"}, {NodeID: "root-b"}, {NodeID: "shared"},
			{NodeID: "left"}, {NodeID: "right"},
		},
	}
	first, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan)
	if err != nil {
		t.Fatal(err)
	}

	reversed := graph
	reversed.Nodes = append([]ColumnLineageGraphNode(nil), graph.Nodes...)
	for left, right := 0, len(reversed.Nodes)-1; left < right; left, right = left+1, right-1 {
		reversed.Nodes[left], reversed.Nodes[right] = reversed.Nodes[right], reversed.Nodes[left]
	}
	reversed.Edges = append([]ColumnLineageGraphEdge(nil), graph.Edges...)
	for left, right := 0, len(reversed.Edges)-1; left < right; left, right = left+1, right-1 {
		reversed.Edges[left], reversed.Edges[right] = reversed.Edges[right], reversed.Edges[left]
	}
	second, err := BuildTableLineageGraphRevisionExecutionSchedule(reversed, plan)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("schedule changed with graph storage order\nfirst:  %#v\nsecond: %#v", first, second)
	}
}
