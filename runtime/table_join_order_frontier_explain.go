package runtime

import (
	"fmt"
	"sort"
)


const joinOrderFrontierExplainCandidateDecisionLimit = 256
const joinOrderFrontierExplainAncestryDepthLimit = 8

// JoinOrderFrontierCandidateAncestryStep is one bounded node in a rejected
// candidate's construction path. The path is ordered from the oldest retained
// ancestor to the immediate parent (or to the dominator itself).
type JoinOrderFrontierCandidateAncestryStep struct {
	Signature string `json:"signature"`
	RelationIndex int `json:"relationIndex"`
	RelationName string `json:"relationName"`
	PredicateIndexes []int `json:"predicateIndexes"`
	EstimatedRows uint64 `json:"estimatedRows"`
	EstimatedWork uint64 `json:"estimatedWork"`
}

// JoinOrderFrontierCandidateDecision describes one actual candidate removal.
// Signatures are opaque stable DP identities, not user-facing SQL fragments.
type JoinOrderFrontierCandidateDecision struct {
	Signature string `json:"signature"`
	RelationOrder []int `json:"relationOrder"`
	EstimatedRows uint64 `json:"estimatedRows"`
	EstimatedWork uint64 `json:"estimatedWork"`
	Reason string `json:"reason"`
	DominatedBySignature string `json:"dominatedBySignature,omitempty"`
	ParentSignature string `json:"parentSignature,omitempty"`
	ParentRelationOrder []int `json:"parentRelationOrder,omitempty"`
	ParentEstimatedRows uint64 `json:"parentEstimatedRows,omitempty"`
	ParentEstimatedWork uint64 `json:"parentEstimatedWork,omitempty"`
	AddedRelationIndex int `json:"addedRelationIndex"`
	PredicateIndexes []int `json:"predicateIndexes,omitempty"`
	Rank int `json:"rank,omitempty"`
	RetentionBudget int `json:"retentionBudget,omitempty"`
	ParentAncestry []JoinOrderFrontierCandidateAncestryStep `json:"parentAncestry,omitempty"`
	OmittedParentAncestrySteps int `json:"omittedParentAncestrySteps,omitempty"`
	DominatorAncestry []JoinOrderFrontierCandidateAncestryStep `json:"dominatorAncestry,omitempty"`
	OmittedDominatorAncestrySteps int `json:"omittedDominatorAncestrySteps,omitempty"`
	// DominatorRelationOrder is the dominator state's own path. A dominator is a
	// sibling state in the same subset bucket, so its path generally differs from
	// RelationOrder and its bounded ancestry cannot be ordered without it.
	DominatorRelationOrder []int `json:"dominatorRelationOrder,omitempty"`
}

func joinOrderCandidateLineageDecisionFields(lineage *joinOrderDPLineage) JoinOrderFrontierCandidateDecision {
	decision := JoinOrderFrontierCandidateDecision{AddedRelationIndex: -1}
	if lineage == nil { return decision }
	decision.AddedRelationIndex = lineage.relationIndex
	decision.PredicateIndexes = append([]int(nil), lineage.predicateIndexes...)
	if lineage.parent == nil { return decision }
	decision.ParentSignature = lineage.parent.signature
	decision.ParentEstimatedRows = lineage.parent.rows
	decision.ParentEstimatedWork = lineage.parent.work
	nodes := make([]int, 0, 12)
	for node := lineage.parent; node != nil; node = node.parent {
		nodes = append(nodes, node.relationIndex)
	}
	decision.ParentRelationOrder = make([]int, len(nodes))
	for i := range nodes { decision.ParentRelationOrder[i] = nodes[len(nodes)-1-i] }
	return decision
}

func buildJoinOrderCandidateAncestry(lineage *joinOrderDPLineage, relations []JoinOrderRelation) ([]JoinOrderFrontierCandidateAncestryStep, int) {
	if lineage == nil { return nil, 0 }
	depth := 0
	for node := lineage; node != nil; node = node.parent { depth++ }
	start := depth - joinOrderFrontierExplainAncestryDepthLimit
	if start < 0 { start = 0 }
	capacity := depth
	if capacity > joinOrderFrontierExplainAncestryDepthLimit { capacity = joinOrderFrontierExplainAncestryDepthLimit }
	nodes := make([]*joinOrderDPLineage, 0, capacity)
	for node := lineage; node != nil; node = node.parent {
		if len(nodes) < joinOrderFrontierExplainAncestryDepthLimit { nodes = append(nodes, node) }
	}
	steps := make([]JoinOrderFrontierCandidateAncestryStep, 0, len(nodes))
	for i := len(nodes)-1; i >= 0; i-- {
		node := nodes[i]
		step := JoinOrderFrontierCandidateAncestryStep{
			Signature: node.signature, RelationIndex: node.relationIndex,
			PredicateIndexes: append([]int(nil), node.predicateIndexes...),
			EstimatedRows: node.rows, EstimatedWork: node.work,
		}
		if node.relationIndex >= 0 && node.relationIndex < len(relations) {
			step.RelationName = relations[node.relationIndex].Name
		}
		steps = append(steps, step)
	}
	return steps, start
}

func recordJoinOrderFrontierCandidateDecision(diagnostics *joinOrderFrontierDiagnostics, decision JoinOrderFrontierCandidateDecision) {
	if diagnostics == nil { return }
	if len(diagnostics.CandidateDecisions) >= joinOrderFrontierExplainCandidateDecisionLimit {
		diagnostics.OmittedCandidateDecisions++
		return
	}
	diagnostics.CandidateDecisions = append(diagnostics.CandidateDecisions, decision)
}

type JoinOrderFrontierDecision struct {
	SubsetRelationIndexes []int `json:"subsetRelationIndexes"`
	CandidateCount int `json:"candidateCount"`
	ParetoPrunedCandidates int `json:"paretoPrunedCandidates"`
	BaselineBudget int `json:"baselineBudget"`
	FinalBudget int `json:"finalBudget"`
	CapacityTruncatedCandidates int `json:"capacityTruncatedCandidates"`
	WorkSpread uint64 `json:"workSpread"`
	BaselineBoundaryGap uint64 `json:"baselineBoundaryGap"`
	FinalBoundaryGap uint64 `json:"finalBoundaryGap"`
}

// JoinOrderFrontierLineageStep describes one node on the final selected
// DP path. Predicate indexes refer to the predicates supplied to the optimizer.
type JoinOrderFrontierLineageStep struct {
	Ordinal int `json:"ordinal"`
	Signature string `json:"signature"`
	RelationIndex int `json:"relationIndex"`
	RelationName string `json:"relationName"`
	PredicateIndexes []int `json:"predicateIndexes"`
	RelationOrder []int `json:"relationOrder"`
	EstimatedRows uint64 `json:"estimatedRows"`
	EstimatedWork uint64 `json:"estimatedWork"`
}

type JoinOrderFrontierExplainReport struct {
	SchemaVersion int `json:"schemaVersion"`
	DominancePruningEnabled bool `json:"dominancePruningEnabled"`
	ParetoPrunedCandidates int `json:"paretoPrunedCandidates"`
	RetentionEvents int `json:"retentionEvents"`
	CapacityLimitedEvents int `json:"capacityLimitedEvents"`
	PeakCandidates int `json:"peakCandidates"`
	CandidatesBeforeRetention int `json:"candidatesBeforeRetention"`
	CandidatesAfterRetention int `json:"candidatesAfterRetention"`
	LargestCandidateWorkSpread uint64 `json:"largestCandidateWorkSpread"`
	LargestRetentionBoundaryGap uint64 `json:"largestRetentionBoundaryGap"`
	Decisions []JoinOrderFrontierDecision `json:"decisions"`
	CandidateDecisions []JoinOrderFrontierCandidateDecision `json:"candidateDecisions"`
	OmittedCandidateDecisions int `json:"omittedCandidateDecisions"`
	CandidateDecisionLimit int `json:"candidateDecisionLimit"`
	SelectedLineage []JoinOrderFrontierLineageStep `json:"selectedLineage"`
}

// OptimizeInnerJoinOrderWithFrontierExplain runs the normal DP optimizer once
// with observational counters enabled and returns its exact selected plan.
// A positive frontierLimit applies the same global cap as the internal path;
// zero preserves the normal production policy.
func OptimizeInnerJoinOrderWithFrontierExplain(relations []JoinOrderRelation, predicates []JoinOrderPredicate, feedback []JoinOrderStageFeedback, frontierLimit int) (JoinOrderPlan, JoinOrderFrontierExplainReport, error) {
	if frontierLimit < 0 { return JoinOrderPlan{}, JoinOrderFrontierExplainReport{}, fmt.Errorf("Join frontier explain limit cannot be negative") }
	byStage := make(map[string]JoinOrderStageFeedback, len(feedback))
	for index, item := range feedback {
		if item.StageFingerprint == "" || item.SampleCount <= 0 {
			return JoinOrderPlan{}, JoinOrderFrontierExplainReport{}, fmt.Errorf("Join stage feedback at index %d requires a fingerprint and positive sample count", index)
		}
		if item.WeightPercent > 100 { return JoinOrderPlan{}, JoinOrderFrontierExplainReport{}, fmt.Errorf("Join stage feedback weight must not exceed 100 percent") }
		if _, exists := byStage[item.StageFingerprint]; exists { return JoinOrderPlan{}, JoinOrderFrontierExplainReport{}, fmt.Errorf("Join stage feedback repeats fingerprint %q", item.StageFingerprint) }
		byStage[item.StageFingerprint] = item
	}
	var diagnostics joinOrderFrontierDiagnostics
	plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, byStage, frontierLimit, &diagnostics)
	if err != nil { return JoinOrderPlan{}, JoinOrderFrontierExplainReport{}, err }
	candidateDecisions := append([]JoinOrderFrontierCandidateDecision(nil), diagnostics.CandidateDecisions...)
	sort.Slice(candidateDecisions, func(i, j int) bool {
		if candidateDecisions[i].Signature != candidateDecisions[j].Signature {
			return candidateDecisions[i].Signature < candidateDecisions[j].Signature
		}
		return candidateDecisions[i].Reason < candidateDecisions[j].Reason
	})
	report := JoinOrderFrontierExplainReport{
		SchemaVersion: 1, DominancePruningEnabled: len(byStage) == 0,
		ParetoPrunedCandidates: diagnostics.ParetoPrunedCandidates,
		RetentionEvents: len(diagnostics.RetentionDecisions), CapacityLimitedEvents: diagnostics.CapacityLimitedEvents,
		PeakCandidates: diagnostics.PeakCandidates, CandidatesBeforeRetention: diagnostics.CandidatesBeforeRetention,
		CandidatesAfterRetention: diagnostics.CandidatesAfterRetention,
		LargestCandidateWorkSpread: diagnostics.LargestCandidateWorkSpread,
		LargestRetentionBoundaryGap: diagnostics.LargestRetentionBoundaryGap,
		Decisions: make([]JoinOrderFrontierDecision, len(diagnostics.RetentionDecisions)),
		CandidateDecisions: candidateDecisions,
		OmittedCandidateDecisions: diagnostics.OmittedCandidateDecisions,
		CandidateDecisionLimit: joinOrderFrontierExplainCandidateDecisionLimit,
	}
	lineageNodes := make([]*joinOrderDPLineage, 0, len(relations))
	for node := diagnostics.SelectedLineage; node != nil; node = node.parent {
		lineageNodes = append(lineageNodes, node)
	}
	report.SelectedLineage = make([]JoinOrderFrontierLineageStep, len(lineageNodes))
	prefix := make([]int, 0, len(lineageNodes))
	for index := len(lineageNodes)-1; index >= 0; index-- {
		node := lineageNodes[index]
		prefix = append(prefix, node.relationIndex)
		ordinal := len(lineageNodes)-1-index
		report.SelectedLineage[ordinal] = JoinOrderFrontierLineageStep{
			Ordinal: ordinal,
			Signature: node.signature,
			RelationIndex: node.relationIndex,
			RelationName: relations[node.relationIndex].Name,
			PredicateIndexes: append([]int(nil), node.predicateIndexes...),
			RelationOrder: append([]int(nil), prefix...),
			EstimatedRows: node.rows,
			EstimatedWork: node.work,
		}
	}
	for index, event := range diagnostics.RetentionDecisions {
		subset := make([]int, 0, len(relations))
		for relationIndex := range relations {
			if event.SubsetMask&(uint16(1)<<relationIndex) != 0 { subset = append(subset, relationIndex) }
		}
		truncated := event.CandidateCount-event.Budget
		if truncated < 0 { truncated = 0 }
		report.Decisions[index] = JoinOrderFrontierDecision{
			SubsetRelationIndexes: subset, CandidateCount: event.CandidateCount,
			ParetoPrunedCandidates: event.ParetoPrunedCandidates,
			BaselineBudget: event.BaselineBudget, FinalBudget: event.Budget,
			CapacityTruncatedCandidates: truncated, WorkSpread: event.WorkSpread,
			BaselineBoundaryGap: event.BaselineBoundaryGap, FinalBoundaryGap: event.FinalBoundaryGap,
		}
	}
	return plan, report, nil
}
