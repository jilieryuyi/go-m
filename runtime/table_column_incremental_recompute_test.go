package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableColumnIncrementalRecomputePlan(t *testing.T){
	before:=[]ColumnLineageGraph{
		{OutputName:"stable",Nodes:[]ColumnLineageGraphNode{{ID:"s-root",PlanNodeID:"project",Operation:"Project",Column:"stable",Terminal:true}}},
		{OutputName:"changed",Nodes:[]ColumnLineageGraphNode{{ID:"c-root",PlanNodeID:"filter",Operation:"Filter",Column:"changed",Terminal:true}}},
		{OutputName:"removed",Nodes:[]ColumnLineageGraphNode{{ID:"r-root",PlanNodeID:"source",Operation:"Source",Column:"removed",Terminal:true}}},
	}
	after:=[]ColumnLineageGraph{
		{OutputName:"stable",Nodes:[]ColumnLineageGraphNode{{ID:"s-root",PlanNodeID:"project",Operation:"Project",Column:"stable",Terminal:true}}},
		{OutputName:"changed",Nodes:[]ColumnLineageGraphNode{{ID:"c-root",PlanNodeID:"filter-v2",Operation:"Filter",Column:"changed",Terminal:true}}},
		{OutputName:"added",Nodes:[]ColumnLineageGraphNode{{ID:"a-root",PlanNodeID:"source",Operation:"Source",Column:"added",Terminal:true}}},
	}
	impact:=TablePhysicalPlanImpactReport{BeforeVersionID:"v1",AfterVersionID:"v2",BeforeAffectedOutputs:[]TablePhysicalPlanOutputImpact{{OutputName:"changed",DirectLogicalNodeIDs:[]string{"filter"},Confidence:"direct"}},AfterAffectedOutputs:[]TablePhysicalPlanOutputImpact{{OutputName:"changed",IndirectLogicalNodeIDs:[]string{"filter-v2"},Confidence:"indirect"}}}
	got,err:=BuildTableColumnIncrementalRecomputePlan(impact,before,after)
	if err!=nil{t.Fatal(err)}
	if !reflect.DeepEqual(got.RecomputeOutputs,[]string{"added","changed"}){t.Fatalf("recompute = %v",got.RecomputeOutputs)}
	if !reflect.DeepEqual(got.ReuseCandidates,[]string{"stable"}){t.Fatalf("reuse = %v",got.ReuseCandidates)}
	if !reflect.DeepEqual(got.RemovedOutputs,[]string{"removed"}){t.Fatalf("removed = %v",got.RemovedOutputs)}
}

func TestBuildTableColumnIncrementalRecomputePlanUnresolvedRequiresReview(t *testing.T){
	graph:=ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"n1",Operation:"Project",Column:"out",Terminal:true}}}
	got,err:=BuildTableColumnIncrementalRecomputePlan(TablePhysicalPlanImpactReport{UnresolvedPhysicalNodeIDs:[]string{"p?"}},[]ColumnLineageGraph{graph},[]ColumnLineageGraph{graph})
	if err!=nil{t.Fatal(err)}
	if !reflect.DeepEqual(got.ReviewRequiredOutputs,[]string{"out"}){t.Fatalf("review = %v",got.ReviewRequiredOutputs)}
	if len(got.ReuseCandidates)!=0{t.Fatalf("unsafe reuse: %v",got.ReuseCandidates)}
}

func TestBuildTableColumnIncrementalRecomputePlanFingerprintIgnoresGraphStorageOrder(t *testing.T){
	a:=ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{
		{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
		{ID:"leaf",PlanNodeID:"s",Operation:"Source",Column:"x",Terminal:true},
	},Edges:[]ColumnLineageGraphEdge{{From:"root",To:"leaf"}}}
	b:=ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{
		{ID:"leaf",PlanNodeID:"s",Operation:"Source",Column:"x",Terminal:true},
		{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
	},Edges:[]ColumnLineageGraphEdge{{From:"root",To:"leaf"}}}
	left,err:=fingerprintColumnLineageGraph(a);if err!=nil{t.Fatal(err)}
	right,err:=fingerprintColumnLineageGraph(b);if err!=nil{t.Fatal(err)}
	if left!=right{t.Fatalf("fingerprints differ: %s != %s",left,right)}
}

func TestBuildTableColumnIncrementalRecomputePlanRejectsInvalidGraphs(t *testing.T){
	graph:=ColumnLineageGraph{OutputName:"out",Nodes:[]ColumnLineageGraphNode{{ID:"",PlanNodeID:"p",Column:"x"}}}
	if _,err:=BuildTableColumnIncrementalRecomputePlan(TablePhysicalPlanImpactReport{},nil,[]ColumnLineageGraph{graph});err==nil{t.Fatal("expected invalid graph error")}
}
