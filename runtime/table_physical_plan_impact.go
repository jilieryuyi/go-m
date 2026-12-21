package runtime

import (
	"fmt"
	"sort"
)

// TablePhysicalPlanOutputImpact describes how one physical-plan change reaches
// a named output in one lineage snapshot.
type TablePhysicalPlanOutputImpact struct {
	OutputName             string   `json:"outputName"`
	DirectLogicalNodeIDs   []string `json:"directLogicalNodeIds,omitempty"`
	IndirectLogicalNodeIDs []string `json:"indirectLogicalNodeIds,omitempty"`
	Confidence             string   `json:"confidence"`
}

// TablePhysicalPlanImpactReport links physical-plan changes to output impact.
// Before and After are evaluated against their corresponding lineage snapshots.
type TablePhysicalPlanImpactReport struct {
	BeforeVersionID          string                           `json:"beforeVersionId"`
	AfterVersionID           string                           `json:"afterVersionId"`
	BeforeAffectedOutputs    []TablePhysicalPlanOutputImpact  `json:"beforeAffectedOutputs,omitempty"`
	AfterAffectedOutputs     []TablePhysicalPlanOutputImpact  `json:"afterAffectedOutputs,omitempty"`
	ChangedLogicalNodeIDs    []string                         `json:"changedLogicalNodeIds,omitempty"`
	UnresolvedPhysicalNodeIDs []string                        `json:"unresolvedPhysicalNodeIds,omitempty"`
}

// AnalyzeTablePhysicalPlanImpact propagates changed physical nodes through
// column-lineage graphs. A graph is one output's lineage, as returned by
// TraceColumnLineageGraph. Direct impacts occur at the output's root operator;
// indirect impacts flow through one or more dependent operators.
func AnalyzeTablePhysicalPlanImpact(
	diff TablePhysicalPlanDiff,
	beforeGraphs, afterGraphs []ColumnLineageGraph,
) (TablePhysicalPlanImpactReport, error) {
	report := TablePhysicalPlanImpactReport{BeforeVersionID:diff.BeforeVersionID,AfterVersionID:diff.AfterVersionID}
	beforeIDs, afterIDs, unresolved := physicalPlanDiffLogicalIDs(diff)
	report.ChangedLogicalNodeIDs = sortedStringSetUnion(beforeIDs,afterIDs)
	report.UnresolvedPhysicalNodeIDs = unresolved
	var err error
	report.BeforeAffectedOutputs,err=analyzePhysicalPlanOutputSide(beforeGraphs,beforeIDs)
	if err!=nil{return TablePhysicalPlanImpactReport{},fmt.Errorf("analyze before outputs: %w",err)}
	report.AfterAffectedOutputs,err=analyzePhysicalPlanOutputSide(afterGraphs,afterIDs)
	if err!=nil{return TablePhysicalPlanImpactReport{},fmt.Errorf("analyze after outputs: %w",err)}
	return report,nil
}

func physicalPlanDiffLogicalIDs(diff TablePhysicalPlanDiff)([]string,[]string,[]string){
	beforeSet,afterSet,unresolvedSet:=map[string]struct{}{},map[string]struct{}{},map[string]struct{}{}
	consume:=func(node *TablePhysicalNode,target map[string]struct{}){
		if node==nil{return}
		ids:=append([]string(nil),node.LogicalNodeIDs...)
		if len(node.LogicalNodeIDsByOperation)>0{
			for _,operationIDs:=range node.LogicalNodeIDsByOperation{ids=append(ids,operationIDs...)}
		}
		ids=dedupeSortedStrings(ids)
		if len(ids)==0||node.MappingStatus=="ambiguous"||node.MappingStatus=="unmapped"{
			if node.ID!=""{unresolvedSet[node.ID]=struct{}{}}
		}
		for _,id:=range ids{if id!=""{target[id]=struct{}{}}}
	}
	for _,change:=range diff.RemovedNodes{consume(change.Before,beforeSet)}
	for _,change:=range diff.AddedNodes{consume(change.After,afterSet)}
	for _,change:=range diff.ChangedNodes{consume(change.Before,beforeSet);consume(change.After,afterSet)}
	before:=mapKeysSorted(beforeSet);after:=mapKeysSorted(afterSet)
	return before,after,mapKeysSorted(unresolvedSet)
}

func analyzePhysicalPlanOutputSide(graphs []ColumnLineageGraph,changedPlanNodeIDs []string)([]TablePhysicalPlanOutputImpact,error){
	if len(changedPlanNodeIDs)==0{return []TablePhysicalPlanOutputImpact{},nil}
	changed:=make(map[string]struct{},len(changedPlanNodeIDs))
	for _,id:=range changedPlanNodeIDs{changed[id]=struct{}{}}
	seenOutputs:=make(map[string]struct{},len(graphs))
	result:=make([]TablePhysicalPlanOutputImpact,0)
	for position,graph:=range graphs{
		if graph.OutputName==""{return nil,fmt.Errorf("lineage graph at position %d has empty output name",position)}
		if _,exists:=seenOutputs[graph.OutputName];exists{return nil,fmt.Errorf("duplicate lineage output %q",graph.OutputName)}
		seenOutputs[graph.OutputName]=struct{}{}
		if err:=graph.Validate();err!=nil{return nil,fmt.Errorf("lineage output %q: %w",graph.OutputName,err)}
		if len(graph.Nodes)==0{continue}
		incoming:=make(map[string]bool,len(graph.Nodes))
		for _,edge:=range graph.Edges{incoming[edge.To]=true}
		var root *ColumnLineageGraphNode
		for i:=range graph.Nodes{if !incoming[graph.Nodes[i].ID]{if root!=nil{return nil,fmt.Errorf("lineage output %q has multiple roots",graph.OutputName)};root=&graph.Nodes[i]}}
		if root==nil{return nil,fmt.Errorf("lineage output %q has no root",graph.OutputName)}
		impact:=TablePhysicalPlanOutputImpact{OutputName:graph.OutputName}
		for _,node:=range graph.Nodes{
			if _,ok:=changed[node.PlanNodeID];!ok{continue}
			if node.ID==root.ID{
				impact.DirectLogicalNodeIDs=appendUniqueLineageName(impact.DirectLogicalNodeIDs,node.PlanNodeID)
				continue
			}
			for _,dependent:=range graph.Downstream(node.ID){
				if dependent.ID==root.ID{
					impact.IndirectLogicalNodeIDs=appendUniqueLineageName(impact.IndirectLogicalNodeIDs,node.PlanNodeID)
					break
				}
			}
		}
		if len(impact.DirectLogicalNodeIDs)==0&&len(impact.IndirectLogicalNodeIDs)==0{continue}
		if len(impact.DirectLogicalNodeIDs)>0&&len(impact.IndirectLogicalNodeIDs)>0{impact.Confidence="mixed"}else if len(impact.DirectLogicalNodeIDs)>0{impact.Confidence="direct"}else{impact.Confidence="indirect"}
		sort.Strings(impact.DirectLogicalNodeIDs);sort.Strings(impact.IndirectLogicalNodeIDs)
		result=append(result,impact)
	}
	return result,nil
}

func dedupeSortedStrings(values []string)[]string{
	sort.Strings(values)
	return dedupeStrings(values)
}

func sortedStringSetUnion(left,right []string)[]string{
	set:=make(map[string]struct{},len(left)+len(right))
	for _,value:=range left{set[value]=struct{}{}}
	for _,value:=range right{set[value]=struct{}{}}
	return mapKeysSorted(set)
}

func mapKeysSorted(values map[string]struct{})[]string{
	result:=make([]string,0,len(values))
	for value:=range values{result=append(result,value)}
	sort.Strings(result)
	return result
}
