package runtime

import (
	"fmt"
	"sort"
	"strings"
)

// TablePhysicalLogicalVersionCorrelation describes one logical operation's
// physical realization across two plan versions. Physical IDs are sorted;
// confidence is never upgraded by correlation.
type TablePhysicalLogicalVersionCorrelation struct {
	LogicalNodeID       string   `json:"logicalNodeId"`
	Operation           string   `json:"operation"`
	BeforePhysicalIDs   []string `json:"beforePhysicalIds,omitempty"`
	AfterPhysicalIDs    []string `json:"afterPhysicalIds,omitempty"`
	BeforeMappingStatus string   `json:"beforeMappingStatus,omitempty"`
	AfterMappingStatus  string   `json:"afterMappingStatus,omitempty"`
	Change               string   `json:"change"`
	Confidence           string   `json:"confidence"`
}

// TablePhysicalLogicalVersionCorrelationReport is a deterministic cross-version
// projection keyed by logical node and operation.
type TablePhysicalLogicalVersionCorrelationReport struct {
	BeforeVersionID string `json:"beforeVersionId"`
	AfterVersionID  string `json:"afterVersionId"`
	Correlations    []TablePhysicalLogicalVersionCorrelation `json:"correlations"`
}

// CorrelateTablePhysicalLogicalVersions correlates physical realizations using
// stable logical node IDs plus operation names. It deliberately does not use
// physical IDs as the primary identity because those may be regenerated.
func CorrelateTablePhysicalLogicalVersions(before, after TablePhysicalPlanSnapshot) (TablePhysicalLogicalVersionCorrelationReport, error) {
	if err := validateTablePhysicalPlanSnapshot(before); err != nil { return TablePhysicalLogicalVersionCorrelationReport{}, fmt.Errorf("before snapshot: %w", err) }
	if err := validateTablePhysicalPlanSnapshot(after); err != nil { return TablePhysicalLogicalVersionCorrelationReport{}, fmt.Errorf("after snapshot: %w", err) }
	left, err := buildPhysicalLogicalVersionFacts(before)
	if err != nil { return TablePhysicalLogicalVersionCorrelationReport{}, fmt.Errorf("before mapping: %w", err) }
	right, err := buildPhysicalLogicalVersionFacts(after)
	if err != nil { return TablePhysicalLogicalVersionCorrelationReport{}, fmt.Errorf("after mapping: %w", err) }
	keys:=make(map[string]struct{},len(left)+len(right))
	for key:=range left {keys[key]=struct{}{}}
	for key:=range right {keys[key]=struct{}{}}
	ordered:=make([]string,0,len(keys))
	for key:=range keys {ordered=append(ordered,key)}
	sort.Strings(ordered)
	report:=TablePhysicalLogicalVersionCorrelationReport{BeforeVersionID:before.VersionID,AfterVersionID:after.VersionID,Correlations:make([]TablePhysicalLogicalVersionCorrelation,0,len(ordered))}
	for _,key:=range ordered {
		l, lok:=left[key]; r, rok:=right[key]
		item:=TablePhysicalLogicalVersionCorrelation{}
		if lok { item.LogicalNodeID=l.logicalID;item.Operation=l.operation;item.BeforePhysicalIDs=append([]string(nil),l.physicalIDs...);item.BeforeMappingStatus=l.status }
		if rok { item.LogicalNodeID=r.logicalID;item.Operation=r.operation;item.AfterPhysicalIDs=append([]string(nil),r.physicalIDs...);item.AfterMappingStatus=r.status }
		switch {
		case !lok: item.Change="added"
		case !rok: item.Change="removed"
		case equalSortedStrings(l.physicalIDs,r.physicalIDs): item.Change="stable"
		default: item.Change="relocated"
		}
		item.Confidence=correlationConfidence(item.BeforeMappingStatus,item.AfterMappingStatus,len(item.BeforePhysicalIDs),len(item.AfterPhysicalIDs))
		report.Correlations=append(report.Correlations,item)
	}
	return report,nil
}

type physicalLogicalVersionFact struct {
	logicalID string
	operation string
	physicalIDs []string
	status string
}

func buildPhysicalLogicalVersionFacts(snapshot TablePhysicalPlanSnapshot) (map[string]physicalLogicalVersionFact,error) {
	index,err:=BuildTablePhysicalLogicalMappingIndex(TableExecutionStatsSnapshot{PhysicalNodes:snapshot.PhysicalNodes})
	if err!=nil{return nil,err}
	facts:=make(map[string]physicalLogicalVersionFact)
	for logicalID,relationships:=range index.LogicalToPhysical {
		for _,relationship:=range relationships {
			key:=logicalID+"\x00"+relationship.Operation
			fact:=facts[key]
			fact.logicalID=logicalID;fact.operation=relationship.Operation
			fact.physicalIDs=append(fact.physicalIDs,relationship.PhysicalNodeID)
			fact.status=mergeMappingConfidence(fact.status,relationship.MappingStatus)
			facts[key]=fact
		}
	}
	for key,fact:=range facts {
		sort.Strings(fact.physicalIDs)
		fact.physicalIDs=dedupeStrings(fact.physicalIDs)
		facts[key]=fact
	}
	return facts,nil
}

func mergeMappingConfidence(current,next string) string {
	rank:=func(value string)int{switch value{case "exact":return 1;case "candidate":return 2;case "ambiguous":return 3;default:return 4}}
	if current==""||rank(next)>rank(current){return next}
	return current
}

func correlationConfidence(before,after string,beforeCount,afterCount int)string{
	if before=="ambiguous"||after=="ambiguous"||beforeCount>1||afterCount>1{return "ambiguous"}
	if before==""||after=="" {return "partial"}
	if before=="unmapped"||after=="unmapped" {return "unmapped"}
	if before=="candidate"||after=="candidate" {return "candidate"}
	if before=="exact"&&after=="exact" {return "exact"}
	return "unknown"
}

func dedupeStrings(values []string)[]string{
	if len(values)<2{return values}
	out:=values[:1]
	for _,value:=range values[1:] {if value!=out[len(out)-1]{out=append(out,value)}}
	return out
}

// logicalVersionFactKey is retained as a helper for callers that need a stable
// printable key in diagnostics without exposing the internal separator.
func logicalVersionFactKey(logicalID,operation string)string{return strings.Join([]string{logicalID,operation},"::")}
