package runtime

import (
	"reflect"
	"testing"
)

func TestAnalyzeTablePhysicalPlanImpactPropagatesDirectAndIndirectOutputs(t *testing.T){
	diff:=TablePhysicalPlanDiff{BeforeVersionID:"v1",AfterVersionID:"v2",ChangedNodes:[]TablePhysicalPlanNodeChange{
		{NodeID:"p-filter",Before:&TablePhysicalNode{ID:"p-filter",LogicalNodeIDs:[]string{"filter"},MappingStatus:"exact"},After:&TablePhysicalNode{ID:"p-filter",LogicalNodeIDs:[]string{"filter"},MappingStatus:"exact"}},
		{NodeID:"p-project",Before:&TablePhysicalNode{ID:"p-project",LogicalNodeIDs:[]string{"project"},MappingStatus:"exact"},After:&TablePhysicalNode{ID:"p-project",LogicalNodeIDs:[]string{"project"},MappingStatus:"exact"}},
	}}
	graph:=ColumnLineageGraph{OutputName:"result",Nodes:[]ColumnLineageGraphNode{
		{ID:"project::result",PlanNodeID:"project",Operation:"Project",Column:"result"},
		{ID:"filter::value",PlanNodeID:"filter",Operation:"Filter",Column:"value"},
		{ID:"source::value",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
	},Edges:[]ColumnLineageGraphEdge{{From:"project::result",To:"filter::value"},{From:"filter::value",To:"source::value"}}}
	got,err:=AnalyzeTablePhysicalPlanImpact(diff,[]ColumnLineageGraph{graph},[]ColumnLineageGraph{graph})
	if err!=nil{t.Fatal(err)}
	want:=[]TablePhysicalPlanOutputImpact{{OutputName:"result",DirectLogicalNodeIDs:[]string{"project"},IndirectLogicalNodeIDs:[]string{"filter"},Confidence:"mixed"}}
	if !reflect.DeepEqual(got.BeforeAffectedOutputs,want)||!reflect.DeepEqual(got.AfterAffectedOutputs,want){t.Fatalf("impact mismatch: %#v",got)}
	if !reflect.DeepEqual(got.ChangedLogicalNodeIDs,[]string{"filter","project"}){t.Fatalf("logical IDs = %v",got.ChangedLogicalNodeIDs)}
}

func TestAnalyzeTablePhysicalPlanImpactPreservesAmbiguousAndUnmapped(t *testing.T){
	diff:=TablePhysicalPlanDiff{AddedNodes:[]TablePhysicalPlanNodeChange{
		{NodeID:"amb",After:&TablePhysicalNode{ID:"amb",LogicalNodeIDsByOperation:map[string][]string{"Filter":{"a","b"}},MappingStatus:"ambiguous"}},
		{NodeID:"none",After:&TablePhysicalNode{ID:"none",MappingStatus:"unmapped"}},
	}}
	graphs:=[]ColumnLineageGraph{{OutputName:"out",Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"a",Operation:"Filter",Column:"out"}}}}
	got,err:=AnalyzeTablePhysicalPlanImpact(diff,nil,graphs)
	if err!=nil{t.Fatal(err)}
	if !reflect.DeepEqual(got.ChangedLogicalNodeIDs,[]string{"a","b"}){t.Fatalf("logical IDs = %v",got.ChangedLogicalNodeIDs)}
	if !reflect.DeepEqual(got.UnresolvedPhysicalNodeIDs,[]string{"amb","none"}){t.Fatalf("unresolved IDs = %v",got.UnresolvedPhysicalNodeIDs)}
	if len(got.AfterAffectedOutputs)!=1||got.AfterAffectedOutputs[0].OutputName!="out"{t.Fatalf("outputs = %#v",got.AfterAffectedOutputs)}
}

func TestAnalyzeTablePhysicalPlanImpactRejectsDuplicateAndInvalidGraphs(t *testing.T){
	diff:=TablePhysicalPlanDiff{}
	graph:=ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"p",Column:"out"}}}
	if _,err:=AnalyzeTablePhysicalPlanImpact(diff,nil,[]ColumnLineageGraph{graph,graph});err==nil{t.Fatal("expected duplicate output error")}
	invalid:=ColumnLineageGraph{OutputName:"bad",Nodes:[]ColumnLineageGraphNode{{ID:"",PlanNodeID:"p",Column:"x"}}}
	if _,err:=AnalyzeTablePhysicalPlanImpact(diff,nil,[]ColumnLineageGraph{invalid});err==nil{t.Fatal("expected invalid graph error")}
}
