package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphRevisionPathMappingsMatchRegeneratedNodeIDs(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project-1",Operation:"Project",Column:"out"},
			{ID:"old-mid",PlanNodeID:"join-1",Operation:"Join",Column:"value"},
			{ID:"old-leaf",PlanNodeID:"source-1",Operation:"Source",Column:"amount",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"old-root",To:"old-mid",SourceInputIndex:0},{From:"old-mid",To:"old-leaf",SourceInputIndex:1,SourcePath:[]string{"record","amount"}}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project-1",Operation:"Project",Column:"out"},
			{ID:"new-mid",PlanNodeID:"join-1",Operation:"Join",Column:"value"},
			{ID:"new-leaf",PlanNodeID:"source-1",Operation:"Source",Column:"amount",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"new-root",To:"new-mid",SourceInputIndex:0},{From:"new-mid",To:"new-leaf",SourceInputIndex:1,SourcePath:[]string{"record","amount"}}},
	}
	got,err:=TableLineageGraphRevisionPathMappings(TableLineageGraphRevisionImpact{Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"}})
	if err!=nil { t.Fatal(err) }
	if len(got.Paths)!=1 || got.Paths[0].Kind!="matched" { t.Fatalf("path mapping = %#v",got) }
	if !reflect.DeepEqual(got.Paths[0].Before.NodeIDs,[]string{"old-root","old-mid","old-leaf"}) ||
		!reflect.DeepEqual(got.Paths[0].After.NodeIDs,[]string{"new-root","new-mid","new-leaf"}) {
		t.Fatalf("concrete path identities not preserved: %#v",got.Paths[0])
	}
}

func TestTableLineageGraphRevisionPathMappingsReportsAddedAndRemovedRoutes(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"a",PlanNodeID:"source-a",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"a",SourceInputIndex:0}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"b",PlanNodeID:"source-b",Operation:"Source",Column:"b",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"b",SourceInputIndex:1}},
	}
	got,err:=TableLineageGraphRevisionPathMappings(TableLineageGraphRevisionImpact{Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"}})
	if err!=nil { t.Fatal(err) }
	if len(got.Paths)!=2 || got.Paths[0].Kind!="removed" || got.Paths[1].Kind!="added" {
		t.Fatalf("expected removed then added path, got %#v",got.Paths)
	}
}

func TestTableLineageGraphRevisionPathMappingsIncludesAddedAndRemovedOutputs(t *testing.T) {
	before:=TableLineageGraph{Roots:[]TableLineageRoot{{OutputName:"retired",NodeID:"r"}},Nodes:[]ColumnLineageGraphNode{{ID:"r",PlanNodeID:"p",Operation:"Source",Column:"retired",Terminal:true}}}
	after:=TableLineageGraph{Roots:[]TableLineageRoot{{OutputName:"new",NodeID:"n"}},Nodes:[]ColumnLineageGraphNode{{ID:"n",PlanNodeID:"p",Operation:"Source",Column:"new",Terminal:true}}}
	got,err:=TableLineageGraphRevisionPathMappings(TableLineageGraphRevisionImpact{Before:before,After:after,FinalStateAffectedOutputs:[]string{"new","retired"}})
	if err!=nil { t.Fatal(err) }
	if len(got.Paths)!=2 { t.Fatalf("path mappings = %#v, want added and removed output paths",got.Paths) }
	if got.Paths[0].OutputName!="new" || got.Paths[0].Kind!="added" || got.Paths[0].After==nil || got.Paths[0].After.NodeIDs[0]!="n" {
		t.Fatalf("new output route not preserved as added: %#v",got.Paths[0])
	}
	if got.Paths[1].OutputName!="retired" || got.Paths[1].Kind!="removed" || got.Paths[1].Before==nil || got.Paths[1].Before.NodeIDs[0]!="r" {
		t.Fatalf("retired output route not preserved as removed: %#v",got.Paths[1])
	}
}


func TestTableLineageGraphRevisionPathMappingsDeduplicatesAffectedOutputNames(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source", SourceInputIndex: 0}},
	}
	got, err := TableLineageGraphRevisionPathMappings(TableLineageGraphRevisionImpact{
		Before: graph, After: graph,
		FinalStateAffectedOutputs: []string{"out", "out", "out"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Paths) != 1 || got.Paths[0].Kind != "matched" {
		t.Fatalf("duplicate affected output names must not duplicate routes: %#v", got.Paths)
	}
}
