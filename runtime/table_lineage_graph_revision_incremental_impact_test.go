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
