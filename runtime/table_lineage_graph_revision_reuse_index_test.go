package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphReuseIndexIgnoresConcreteNodeIDs(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"old-root",To:"old-leaf",SourceInputIndex:0,SourcePath:[]string{"row","value"}}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"new-root",To:"new-leaf",SourceInputIndex:0,SourcePath:[]string{"row","value"}}},
	}
	left,err:=BuildTableLineageGraphReuseIndex(before); if err!=nil { t.Fatal(err) }
	right,err:=BuildTableLineageGraphReuseIndex(after); if err!=nil { t.Fatal(err) }
	if left.NodeFingerprints["old-root"]!=right.NodeFingerprints["new-root"] { t.Fatal("root fingerprint changed with concrete IDs") }
	if left.NodeFingerprints["old-leaf"]!=right.NodeFingerprints["new-leaf"] { t.Fatal("leaf fingerprint changed with concrete IDs") }
	got,err:=TableLineageGraphRevisionReuseCandidates(before,after); if err!=nil { t.Fatal(err) }
	if len(got)!=2 { t.Fatalf("reuse candidates = %#v",got) }
}

func TestBuildTableLineageGraphReuseIndexPropagatesDependencyChanges(t *testing.T) {
	makeGraph:=func(leafColumn string) TableLineageGraph {
		return TableLineageGraph{
			Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
			Nodes:[]ColumnLineageGraphNode{
				{ID:"root",PlanNodeID:"project",Operation:"Project",Column:"out"},
				{ID:"leaf",PlanNodeID:"source",Operation:"Source",Column:leafColumn,Terminal:true},
			},
			Edges:[]ColumnLineageGraphEdge{{From:"root",To:"leaf",SourceInputIndex:0}},
		}
	}
	before,err:=BuildTableLineageGraphReuseIndex(makeGraph("a")); if err!=nil { t.Fatal(err) }
	after,err:=BuildTableLineageGraphReuseIndex(makeGraph("b")); if err!=nil { t.Fatal(err) }
	if before.NodeFingerprints["root"]==after.NodeFingerprints["root"] { t.Fatal("upstream fingerprint did not reflect downstream change") }
	if before.NodeFingerprints["leaf"]==after.NodeFingerprints["leaf"] { t.Fatal("leaf fingerprint did not reflect metadata change") }
}

func TestTableLineageGraphRevisionReuseCandidatesAreDeterministic(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"leaf",PlanNodeID:"source",Operation:"Source",Column:"a",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"leaf"}},
	}
	first,err:=TableLineageGraphRevisionReuseCandidates(graph,graph); if err!=nil { t.Fatal(err) }
	second,err:=TableLineageGraphRevisionReuseCandidates(graph,graph); if err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(first,second) { t.Fatalf("candidate ordering changed: %#v vs %#v",first,second) }
	if len(first)!=2 { t.Fatalf("candidate count = %d",len(first)) }
}

func TestBuildTableLineageGraphReuseIndexRejectsInvalidGraph(t *testing.T) {
	_,err:=BuildTableLineageGraphReuseIndex(TableLineageGraph{Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"missing"}}})
	if err==nil { t.Fatal("expected invalid graph error") }
}
