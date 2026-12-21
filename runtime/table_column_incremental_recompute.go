package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// TableColumnIncrementalDecision is an output-column level decision. Reuse is
// explicitly a candidate: this analysis does not prove cache presence, operator
// purity, or external-input stability.
type TableColumnIncrementalDecision struct {
	OutputName       string `json:"outputName"`
	Decision         string `json:"decision"`
	Reason           string `json:"reason"`
	BeforeFingerprint string `json:"beforeFingerprint,omitempty"`
	AfterFingerprint  string `json:"afterFingerprint,omitempty"`
	DirectLogicalNodeIDs []string `json:"directLogicalNodeIds,omitempty"`
	IndirectLogicalNodeIDs []string `json:"indirectLogicalNodeIds,omitempty"`
}

// TableColumnIncrementalRecomputePlan is a deterministic output-column plan
// derived from lineage snapshots and physical-plan impact. It is a scheduling
// hint, not permission to reuse cached values.
type TableColumnIncrementalRecomputePlan struct {
	BeforeVersionID string `json:"beforeVersionId"`
	AfterVersionID string `json:"afterVersionId"`
	Decisions []TableColumnIncrementalDecision `json:"decisions"`
	RecomputeOutputs []string `json:"recomputeOutputs,omitempty"`
	ReuseCandidates []string `json:"reuseCandidates,omitempty"`
	ReviewRequiredOutputs []string `json:"reviewRequiredOutputs,omitempty"`
	RemovedOutputs []string `json:"removedOutputs,omitempty"`
}

// BuildTableColumnIncrementalRecomputePlan compares per-output lineage graphs
// and overlays physical-plan impact. An output is a reuse candidate only when
// its full lineage fingerprint is unchanged and no physical impact reaches it.
// Unresolved physical mappings conservatively require review of every surviving
// output because the affected output cannot be established safely.
func BuildTableColumnIncrementalRecomputePlan(
	impact TablePhysicalPlanImpactReport,
	beforeGraphs, afterGraphs []ColumnLineageGraph,
) (TableColumnIncrementalRecomputePlan, error) {
	before, err := indexColumnLineageOutputGraphs(beforeGraphs)
	if err != nil { return TableColumnIncrementalRecomputePlan{}, fmt.Errorf("index before outputs: %w", err) }
	after, err := indexColumnLineageOutputGraphs(afterGraphs)
	if err != nil { return TableColumnIncrementalRecomputePlan{}, fmt.Errorf("index after outputs: %w", err) }
	beforeImpacts := indexPhysicalOutputImpacts(impact.BeforeAffectedOutputs)
	afterImpacts := indexPhysicalOutputImpacts(impact.AfterAffectedOutputs)
	namesSet := make(map[string]struct{}, len(before)+len(after))
	for name := range before { namesSet[name]=struct{}{} }
	for name := range after { namesSet[name]=struct{}{} }
	names := make([]string,0,len(namesSet))
	for name := range namesSet { names=append(names,name) }
	sort.Strings(names)
	result := TableColumnIncrementalRecomputePlan{
		BeforeVersionID: impact.BeforeVersionID,
		AfterVersionID: impact.AfterVersionID,
		Decisions: make([]TableColumnIncrementalDecision,0,len(names)),
	}
	unresolved := len(impact.UnresolvedPhysicalNodeIDs)>0
	for _,name := range names {
		left,leftOK := before[name]
		right,rightOK := after[name]
		decision := TableColumnIncrementalDecision{OutputName:name}
		if leftOK { decision.BeforeFingerprint=left }
		if rightOK { decision.AfterFingerprint=right }
		switch {
		case !rightOK:
			decision.Decision="removed"
			decision.Reason="output_removed"
			result.RemovedOutputs=append(result.RemovedOutputs,name)
		case !leftOK:
			decision.Decision="recompute"
			decision.Reason="new_output"
			result.RecomputeOutputs=append(result.RecomputeOutputs,name)
		case unresolved:
			decision.Decision="review_required"
			decision.Reason="unresolved_physical_mapping"
			result.ReviewRequiredOutputs=append(result.ReviewRequiredOutputs,name)
		case len(beforeImpacts[name].DirectLogicalNodeIDs)>0 || len(beforeImpacts[name].IndirectLogicalNodeIDs)>0 ||
			len(afterImpacts[name].DirectLogicalNodeIDs)>0 || len(afterImpacts[name].IndirectLogicalNodeIDs)>0:
			decision.Decision="recompute"
			decision.Reason="physical_plan_impact"
			decision.DirectLogicalNodeIDs=sortedStringSetUnion(beforeImpacts[name].DirectLogicalNodeIDs,afterImpacts[name].DirectLogicalNodeIDs)
			decision.IndirectLogicalNodeIDs=sortedStringSetUnion(beforeImpacts[name].IndirectLogicalNodeIDs,afterImpacts[name].IndirectLogicalNodeIDs)
			result.RecomputeOutputs=append(result.RecomputeOutputs,name)
		case left!=right:
			decision.Decision="recompute"
			decision.Reason="lineage_fingerprint_changed"
			result.RecomputeOutputs=append(result.RecomputeOutputs,name)
		default:
			decision.Decision="reuse_candidate"
			decision.Reason="lineage_unchanged_and_no_physical_impact"
			result.ReuseCandidates=append(result.ReuseCandidates,name)
		}
		result.Decisions=append(result.Decisions,decision)
	}
	return result,nil
}

func indexColumnLineageOutputGraphs(graphs []ColumnLineageGraph)(map[string]string,error){
	result:=make(map[string]string,len(graphs))
	for i,graph:=range graphs {
		if graph.OutputName=="" { return nil,fmt.Errorf("graph at position %d has empty output name",i) }
		if _,exists:=result[graph.OutputName];exists { return nil,fmt.Errorf("duplicate output %q",graph.OutputName) }
		if err:=graph.Validate();err!=nil { return nil,fmt.Errorf("output %q: %w",graph.OutputName,err) }
		fingerprint,err:=fingerprintColumnLineageGraph(graph)
		if err!=nil { return nil,fmt.Errorf("fingerprint output %q: %w",graph.OutputName,err) }
		result[graph.OutputName]=fingerprint
	}
	return result,nil
}

func fingerprintColumnLineageGraph(graph ColumnLineageGraph)(string,error){
	nodes:=append([]ColumnLineageGraphNode(nil),graph.Nodes...)
	edges:=append([]ColumnLineageGraphEdge(nil),graph.Edges...)
	sort.Slice(nodes,func(i,j int)bool{return nodes[i].ID<nodes[j].ID})
	sort.Slice(edges,func(i,j int)bool{
		left,_:=json.Marshal(edges[i]);right,_:=json.Marshal(edges[j])
		return string(left)<string(right)
	})
	payload:=struct{
		OutputName string
		Nodes []ColumnLineageGraphNode
		Edges []ColumnLineageGraphEdge
	}{graph.OutputName,nodes,edges}
	data,err:=json.Marshal(payload)
	if err!=nil{return "",err}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}

func indexPhysicalOutputImpacts(values []TablePhysicalPlanOutputImpact)map[string]TablePhysicalPlanOutputImpact{
	result:=make(map[string]TablePhysicalPlanOutputImpact,len(values))
	for _,value:=range values{
		copy:=value
		copy.DirectLogicalNodeIDs=append([]string(nil),value.DirectLogicalNodeIDs...)
		copy.IndirectLogicalNodeIDs=append([]string(nil),value.IndirectLogicalNodeIDs...)
		result[value.OutputName]=copy
	}
	return result
}
