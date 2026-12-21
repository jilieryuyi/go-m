package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphRevisionDependencyChangesClassifiesDirectAndIndirect(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"direct",NodeID:"direct-root"},{OutputName:"indirect",NodeID:"indirect-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"direct-root",PlanNodeID:"p0",Operation:"Project",Column:"direct"},
			{ID:"direct-source-a",PlanNodeID:"s0",Operation:"Source",Column:"a",Terminal:true},
			{ID:"indirect-root",PlanNodeID:"p1",Operation:"Project",Column:"indirect"},
			{ID:"middle",PlanNodeID:"p2",Operation:"Transform",Column:"middle"},
			{ID:"leaf-a",PlanNodeID:"s1",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From:"direct-root",To:"direct-source-a",SourceInputIndex:0},
			{From:"indirect-root",To:"middle",SourceInputIndex:0},
			{From:"middle",To:"leaf-a",SourceInputIndex:0},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"direct",NodeID:"direct-root"},{OutputName:"indirect",NodeID:"indirect-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"direct-root",PlanNodeID:"p0",Operation:"Project",Column:"direct"},
			{ID:"direct-source-b",PlanNodeID:"s2",Operation:"Source",Column:"b",Terminal:true},
			{ID:"indirect-root",PlanNodeID:"p1",Operation:"Project",Column:"indirect"},
			{ID:"middle",PlanNodeID:"p2",Operation:"Transform",Column:"middle"},
			{ID:"leaf-b",PlanNodeID:"s3",Operation:"Source",Column:"b",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From:"direct-root",To:"direct-source-b",SourceInputIndex:1},
			{From:"indirect-root",To:"middle",SourceInputIndex:0},
			{From:"middle",To:"leaf-b",SourceInputIndex:1},
		},
	}
	impact := TableLineageGraphRevisionImpact{
		Before:before, After:after,
		FinalStateAffectedOutputs:[]string{"direct","indirect"},
	}
	got := TableLineageGraphRevisionDependencyChanges(impact)
	if len(got)!=2 { t.Fatalf("got %d changes: %#v",len(got),got) }
	if got[0].Kind!=TableLineageDependencyDirect { t.Fatalf("direct kind = %q",got[0].Kind) }
	if got[1].Kind!=TableLineageDependencyIndirect { t.Fatalf("indirect kind = %q",got[1].Kind) }
	if !reflect.DeepEqual(got[1].IndirectNodeIDsBefore,[]string{"middle","leaf-a"}) ||
		!reflect.DeepEqual(got[1].IndirectNodeIDsAfter,[]string{"middle","leaf-b"}) {
		t.Fatalf("indirect closure mismatch: %#v",got[1])
	}
}

func TestTableLineageGraphRevisionDependencyChangesClassifiesAddedAndRemoved(t *testing.T) {
	before := TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"retired",NodeID:"retired"}},
		Nodes:[]ColumnLineageGraphNode{{ID:"retired",PlanNodeID:"p",Operation:"Source",Column:"retired",Terminal:true}},
	}
	after := TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"new",NodeID:"new"}},
		Nodes:[]ColumnLineageGraphNode{{ID:"new",PlanNodeID:"p",Operation:"Source",Column:"new",Terminal:true}},
	}
	got:=TableLineageGraphRevisionDependencyChanges(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"new","retired"},
	})
	if len(got)!=2 || got[0].Kind!=TableLineageDependencyAdded || got[1].Kind!=TableLineageDependencyRemoved {
		t.Fatalf("unexpected lifecycle classifications: %#v",got)
	}
}

func TestTableLineageGraphRevisionDependencyChangesDoesNotMutateInput(t *testing.T) {
	impact:=TableLineageGraphRevisionImpact{
		Before:TableLineageGraph{Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"p",Operation:"Source",Column:"out",Terminal:true}}},
		After:TableLineageGraph{Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"p",Operation:"Source",Column:"out",Terminal:true}}},
		FinalStateAffectedOutputs:[]string{"out"},
	}
	got:=TableLineageGraphRevisionDependencyChanges(impact)
	if len(got)!=1 || got[0].Kind!=TableLineageDependencyUnchanged { t.Fatalf("unexpected result: %#v",got) }
	got[0].OutputName="mutated"
	if impact.FinalStateAffectedOutputs[0]!="out" { t.Fatal("result aliases input output names") }
}


func TestTableLineageGraphRevisionDependencyChangesDetectsDeeperEdgeMutationWithStableNodeIDs(t *testing.T) {
	before := TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p0",Operation:"Project",Column:"out"},
			{ID:"middle",PlanNodeID:"p1",Operation:"Transform",Column:"middle"},
			{ID:"leaf",PlanNodeID:"p2",Operation:"Source",Column:"leaf",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"middle",SourceInputIndex:0},{From:"middle",To:"leaf",SourceInputIndex:0}},
	}
	after:=cloneTableLineageGraph(before)
	after.Edges[1].SourceInputIndex=1
	got:=TableLineageGraphRevisionDependencyChanges(TableLineageGraphRevisionImpact{
		Before:before,After:after,FinalStateAffectedOutputs:[]string{"out"},
	})
	if len(got)!=1 || got[0].Kind!=TableLineageDependencyIndirect {
		t.Fatalf("deeper edge mutation was not classified as indirect: %#v",got)
	}
}
