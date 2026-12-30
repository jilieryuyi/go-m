package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphRevisionIncrementalImpactPlansRouteReplacement(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-source",PlanNodeID:"source-a",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"old-root",To:"old-source",SourceInputIndex:0}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-source",PlanNodeID:"source-b",Operation:"Source",Column:"b",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"new-root",To:"new-source",SourceInputIndex:1}},
	}
	got,err:=TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"},
	})
	if err!=nil { t.Fatal(err) }
	if len(got.Outputs)!=1 { t.Fatalf("outputs = %#v",got.Outputs) }
	out:=got.Outputs[0]
	if out.AddedPathCount!=1 || out.RemovedPathCount!=1 || out.MatchedPathCount!=0 {
		t.Fatalf("unexpected path counts: %#v",out)
	}
	if !reflect.DeepEqual(out.RecomputeNodeIDs,[]string{"new-root","new-source"}) {
		t.Fatalf("recompute nodes = %v",out.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(out.RemovedNodeIDs,[]string{"old-root","old-source"}) {
		t.Fatalf("removed nodes = %v",out.RemovedNodeIDs)
	}
	if len(got.ReusableNodeIDs)!=0 { t.Fatalf("unexpected reusable nodes: %v",got.ReusableNodeIDs) }
}

func TestTableLineageGraphRevisionIncrementalImpactReusesMatchedPath(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-source",PlanNodeID:"source",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"old-root",To:"old-source",SourceInputIndex:0}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-source",PlanNodeID:"source",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"new-root",To:"new-source",SourceInputIndex:0}},
	}
	got,err:=TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"},
	})
	if err!=nil { t.Fatal(err) }
	if len(got.Outputs)!=1 || got.Outputs[0].MatchedPathCount!=1 { t.Fatalf("unexpected mapping: %#v",got) }
	if len(got.RecomputeNodeIDs)!=0 || len(got.RemovedNodeIDs)!=0 {
		t.Fatalf("matched path should not require recompute: %#v",got)
	}
	if !reflect.DeepEqual(got.ReusableNodeIDs,[]string{"new-root","new-source"}) {
		t.Fatalf("reusable nodes = %v",got.ReusableNodeIDs)
	}
}

func TestTableLineageGraphRevisionIncrementalImpactDeduplicatesSharedNodes(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"a",NodeID:"root-a"},{OutputName:"b",NodeID:"root-b"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root-a",PlanNodeID:"pa",Operation:"Project",Column:"a"},
			{ID:"root-b",PlanNodeID:"pb",Operation:"Project",Column:"b"},
			{ID:"shared",PlanNodeID:"s",Operation:"Source",Column:"x",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root-a",To:"shared",SourceInputIndex:0},{From:"root-b",To:"shared",SourceInputIndex:0}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"a",NodeID:"root-a2"},{OutputName:"b",NodeID:"root-b2"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root-a2",PlanNodeID:"pa",Operation:"Project",Column:"a"},
			{ID:"root-b2",PlanNodeID:"pb",Operation:"Project",Column:"b"},
			{ID:"shared2",PlanNodeID:"s2",Operation:"Source",Column:"x",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root-a2",To:"shared2",SourceInputIndex:0},{From:"root-b2",To:"shared2",SourceInputIndex:0}},
	}
	got,err:=TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"a","b"},
	})
	if err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.RecomputeNodeIDs,[]string{"root-a2","root-b2","shared2"}) {
		t.Fatalf("shared recompute nodes not deduplicated: %v",got.RecomputeNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactInvalidatesNodeSharedByMatchedAndAddedRoutes(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"stable",PlanNodeID:"stable",Operation:"Source",Column:"a",Terminal:true},
			{ID:"old",PlanNodeID:"old",Operation:"Source",Column:"b",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"stable",SourceInputIndex:0},{From:"root",To:"old",SourceInputIndex:1}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"stable2",PlanNodeID:"stable",Operation:"Source",Column:"a",Terminal:true},
			{ID:"new",PlanNodeID:"new",Operation:"Source",Column:"c",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"stable2",SourceInputIndex:0},{From:"root",To:"new",SourceInputIndex:1}},
	}
	got,err:=TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"},
	})
	if err!=nil { t.Fatal(err) }
	out:=got.Outputs[0]
	if out.MatchedPathCount!=1 || out.AddedPathCount!=1 || out.RemovedPathCount!=1 {
		t.Fatalf("unexpected route counts: %#v",out)
	}
	if !reflect.DeepEqual(out.RecomputeNodeIDs,[]string{"root","new"}) {
		t.Fatalf("recompute nodes = %v",out.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(out.ReusableNodeIDs,[]string{"stable2"}) {
		t.Fatalf("shared root must not be reusable: %v",out.ReusableNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactInvalidatesSharedNodeAcrossOutputs(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "stable", NodeID: "stable-root"}, {OutputName: "changed", NodeID: "changed-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "stable-root", PlanNodeID: "stable-project", Operation: "Project", Column: "stable"},
			{ID: "changed-root", PlanNodeID: "changed-project", Operation: "Project", Column: "changed"},
			{ID: "shared-old", PlanNodeID: "shared-source", Operation: "Source", Column: "value", Terminal: true},
			{ID: "changed-old", PlanNodeID: "changed-old", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "stable-root", To: "shared-old", SourceInputIndex: 0}, {From: "changed-root", To: "changed-old", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "stable", NodeID: "stable-root"},
			{OutputName: "changed", NodeID: "changed-root"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "stable-root", PlanNodeID: "stable-project", Operation: "Project", Column: "stable"},
			{ID: "changed-root", PlanNodeID: "changed-project", Operation: "Project", Column: "changed"},
			{ID: "shared-new", PlanNodeID: "shared-source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "stable-root", To: "shared-new", SourceInputIndex: 0},
			{From: "changed-root", To: "shared-new", SourceInputIndex: 0},
		},
	}
	got, err := TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before: before, After: after, FinalStateAffectedOutputs: []string{"stable", "changed"},
	})
	if err != nil { t.Fatal(err) }
	if len(got.Outputs) != 2 { t.Fatalf("outputs = %#v", got.Outputs) }
	stable := got.Outputs[0]
	if stable.OutputName != "stable" { t.Fatalf("first output = %#v", stable) }
	if !reflect.DeepEqual(stable.RecomputeNodeIDs, []string(nil)) {
		t.Fatalf("stable output unexpectedly recomputes nodes: %v", stable.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(stable.ReusableNodeIDs, []string{"stable-root"}) {
		t.Fatalf("only the shared invalidated node should be filtered, got reusable %v", stable.ReusableNodeIDs)
	}
	changed := got.Outputs[1]
	if !reflect.DeepEqual(changed.RecomputeNodeIDs, []string{"changed-root", "shared-new"}) {
		t.Fatalf("changed recompute nodes = %v", changed.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(got.RecomputeNodeIDs, []string{"changed-root", "shared-new"}) {
		t.Fatalf("global recompute nodes = %v", got.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(got.ReusableNodeIDs, []string{"stable-root"}) {
		t.Fatalf("global reusable nodes = %v", got.ReusableNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactDoesNotRemoveNodesStillInFinalGraph(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "shared", PlanNodeID: "shared", Operation: "Source", Column: "value", Terminal: true},
			{ID: "old", PlanNodeID: "old", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "shared", SourceInputIndex: 0},
			{From: "root", To: "old", SourceInputIndex: 1},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "shared", PlanNodeID: "shared", Operation: "Source", Column: "value", Terminal: true},
			{ID: "new", PlanNodeID: "new", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "shared", SourceInputIndex: 0},
			{From: "root", To: "new", SourceInputIndex: 1},
		},
	}
	got, err := TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before: before, After: after, FinalStateAffectedOutputs: []string{"out"},
	})
	if err != nil { t.Fatal(err) }
	out := got.Outputs[0]
	if !reflect.DeepEqual(out.RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("only the absent old branch should be removed: %v", out.RemovedNodeIDs)
	}
	if !reflect.DeepEqual(got.RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("global removed nodes = %v", got.RemovedNodeIDs)
	}
	if !reflect.DeepEqual(out.RecomputeNodeIDs, []string{"root", "new"}) {
		t.Fatalf("recompute nodes = %v", out.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(out.ReusableNodeIDs, []string{"shared"}) {
		t.Fatalf("reusable nodes = %v", out.ReusableNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactPreservesNodeUsedByAnotherOutput(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "stable", NodeID: "stable-root"}, {OutputName: "changed", NodeID: "changed-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "stable-root", PlanNodeID: "stable-project", Operation: "Project", Column: "stable"},
			{ID: "changed-root", PlanNodeID: "changed-project", Operation: "Project", Column: "changed"},
			{ID: "shared", PlanNodeID: "shared-source", Operation: "Source", Column: "value", Terminal: true},
			{ID: "old", PlanNodeID: "old-source", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "stable-root", To: "shared", SourceInputIndex: 0},
			{From: "changed-root", To: "shared", SourceInputIndex: 0},
			{From: "changed-root", To: "old", SourceInputIndex: 1},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "stable", NodeID: "stable-root"}, {OutputName: "changed", NodeID: "changed-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "stable-root", PlanNodeID: "stable-project", Operation: "Project", Column: "stable"},
			{ID: "changed-root", PlanNodeID: "changed-project", Operation: "Project", Column: "changed"},
			{ID: "shared", PlanNodeID: "shared-source", Operation: "Source", Column: "value", Terminal: true},
			{ID: "new", PlanNodeID: "new-source", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "stable-root", To: "shared", SourceInputIndex: 0},
			{From: "changed-root", To: "new", SourceInputIndex: 1},
		},
	}
	got, err := TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before: before, After: after, FinalStateAffectedOutputs: []string{"stable", "changed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Outputs) != 2 || got.Outputs[1].OutputName != "changed" {
		t.Fatalf("unexpected output impacts: %#v", got.Outputs)
	}
	if !reflect.DeepEqual(got.Outputs[1].RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("changed output must not remove shared node retained by stable output: %v", got.Outputs[1].RemovedNodeIDs)
	}
	if !reflect.DeepEqual(got.RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("global removed nodes = %v", got.RemovedNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactHandlesAddedAndRemovedOutputs(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "retired", NodeID: "old-root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "old-root", PlanNodeID: "old-plan", Operation: "Source", Column: "retired", Terminal: true}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "new", NodeID: "new-root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "new-root", PlanNodeID: "new-plan", Operation: "Source", Column: "new", Terminal: true}},
	}
	got, err := TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before: before, After: after, FinalStateAffectedOutputs: []string{"new", "retired"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Outputs) != 2 {
		t.Fatalf("output impacts = %#v", got.Outputs)
	}
	if got.Outputs[0].OutputName != "new" || got.Outputs[0].AddedPathCount != 1 ||
		!reflect.DeepEqual(got.Outputs[0].RecomputeNodeIDs, []string{"new-root"}) {
		t.Fatalf("new output impact = %#v", got.Outputs[0])
	}
	if got.Outputs[1].OutputName != "retired" || got.Outputs[1].RemovedPathCount != 1 ||
		!reflect.DeepEqual(got.Outputs[1].RemovedNodeIDs, []string{"old-root"}) {
		t.Fatalf("retired output impact = %#v", got.Outputs[1])
	}
	if !reflect.DeepEqual(got.RecomputeNodeIDs, []string{"new-root"}) {
		t.Fatalf("global recompute nodes = %v", got.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(got.RemovedNodeIDs, []string{"old-root"}) {
		t.Fatalf("global removed nodes = %v", got.RemovedNodeIDs)
	}
}


func TestTableLineageGraphRevisionIncrementalImpactRetainsUnchangedSiblingRoute(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "stable-source", Operation: "Source", Column: "stable", Terminal: true},
			{ID: "old", PlanNodeID: "old-source", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "stable", SourceInputIndex: 0},
			{From: "root", To: "old", SourceInputIndex: 1},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "stable-source", Operation: "Source", Column: "stable", Terminal: true},
			{ID: "new", PlanNodeID: "new-source", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "stable", SourceInputIndex: 0},
			{From: "root", To: "new", SourceInputIndex: 1},
		},
	}
	got, err := TableLineageGraphRevisionIncrementalImpact(TableLineageGraphRevisionImpact{
		Before: before, After: after, FinalStateAffectedOutputs: []string{"out"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Outputs) != 1 {
		t.Fatalf("outputs = %#v", got.Outputs)
	}
	out := got.Outputs[0]
	if out.MatchedPathCount != 1 || out.AddedPathCount != 1 || out.RemovedPathCount != 1 {
		t.Fatalf("route counts = %#v", out)
	}
	if !reflect.DeepEqual(out.RecomputeNodeIDs, []string{"root", "new"}) {
		t.Fatalf("recompute nodes = %v", out.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(out.ReusableNodeIDs, []string{"stable"}) {
		t.Fatalf("unchanged sibling route should remain reusable: %v", out.ReusableNodeIDs)
	}
	if !reflect.DeepEqual(out.RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("removed nodes = %v", out.RemovedNodeIDs)
	}
	if !reflect.DeepEqual(got.RecomputeNodeIDs, []string{"new", "root"}) {
		t.Fatalf("global recompute nodes = %v", got.RecomputeNodeIDs)
	}
	if !reflect.DeepEqual(got.ReusableNodeIDs, []string{"stable"}) {
		t.Fatalf("global reusable nodes = %v", got.ReusableNodeIDs)
	}
	if !reflect.DeepEqual(got.RemovedNodeIDs, []string{"old"}) {
		t.Fatalf("global removed nodes = %v", got.RemovedNodeIDs)
	}
}
