package runtime

import (
	"fmt"
	"strconv"
	"strings"
)

// ValidateJoinOrderFrontierExplainReport checks that a bounded Explain report
// is internally consistent with the input relations and join predicates.
// It does not rerun the optimizer or modify the report.

// joinOrderFrontierStateRegistry collects every state identity the report
// mentions so that one identity cannot be described with two different
// estimates by different records.
//
// The DP signature encodes the estimated rows plus the statistics and lineage
// fields, but deliberately neither the accumulated work nor the relation
// order: two distinct paths through the same subset legitimately share a
// signature while their work totals differ. Estimated rows are therefore a
// function of the signature alone, while the work total is a function of the
// signature and the path that produced it.
type joinOrderFrontierStateRegistry struct {
	rows map[string]uint64
	work map[string]uint64
}

func newJoinOrderFrontierStateRegistry(capacity int) *joinOrderFrontierStateRegistry {
	return &joinOrderFrontierStateRegistry{
		rows: make(map[string]uint64, capacity),
		work: make(map[string]uint64, capacity),
	}
}

func (registry *joinOrderFrontierStateRegistry) register(signature string, rows, work uint64, order []int) error {
	if signature == "" {
		return fmt.Errorf("state identity has an empty signature")
	}
	if previous, exists := registry.rows[signature]; exists {
		if previous != rows {
			return fmt.Errorf("signature %q refers to conflicting estimated row counts", signature)
		}
	} else {
		registry.rows[signature] = rows
	}
	key := joinOrderFrontierStateWorkKey(signature, order)
	if previous, exists := registry.work[key]; exists {
		if previous != work {
			return fmt.Errorf("signature %q refers to conflicting estimated work totals on one path", signature)
		}
	} else {
		registry.work[key] = work
	}
	return nil
}

// joinOrderFrontierStateWorkKey qualifies a signature by the path prefix that
// reached it. The signature is length-prefixed so that no signature/order
// combination can collide with a different one.
func joinOrderFrontierStateWorkKey(signature string, order []int) string {
	if len(order) == 0 {
		return signature
	}
	var encoded strings.Builder
	encoded.Grow(len(signature) + len(order)*4 + 4)
	encoded.WriteString(strconv.Itoa(len(signature)))
	encoded.WriteByte(':')
	encoded.WriteString(signature)
	encoded.WriteByte('#')
	for index, relationIndex := range order {
		if index > 0 {
			encoded.WriteByte(',')
		}
		encoded.WriteString(strconv.Itoa(relationIndex))
	}
	return encoded.String()
}

// joinOrderFrontierAncestryStepOrder returns the path prefix that ends at one
// retained ancestry step. Retained steps are the suffix of the recorded path,
// so step j covers the first omitted+j+1 nodes of it.
func joinOrderFrontierAncestryStepOrder(order []int, retained, index int) []int {
	offset := len(order) - retained + index
	if offset < 0 || offset >= len(order) {
		return nil
	}
	return order[:offset+1]
}

func ValidateJoinOrderFrontierExplainReport(report JoinOrderFrontierExplainReport, relations []JoinOrderRelation, predicates []JoinOrderPredicate) error {
	if report.SchemaVersion != 1 {
		return fmt.Errorf("unsupported Join frontier Explain schema version %d", report.SchemaVersion)
	}
	if report.CandidateDecisionLimit != joinOrderFrontierExplainCandidateDecisionLimit {
		return fmt.Errorf("Join frontier Explain candidate limit does not match schema")
	}
	if report.RetentionEvents < 0 || report.ParetoPrunedCandidates < 0 ||
		report.CapacityLimitedEvents < 0 || report.PeakCandidates < 0 ||
		report.CandidatesBeforeRetention < 0 || report.CandidatesAfterRetention < 0 ||
		report.OmittedCandidateDecisions < 0 {
		return fmt.Errorf("Join frontier Explain counters must be non-negative")
	}
	if report.RetentionEvents != len(report.Decisions) {
		return fmt.Errorf("Join frontier Explain retention event count does not match decisions")
	}
	if len(report.CandidateDecisions) > report.CandidateDecisionLimit {
		return fmt.Errorf("Join frontier Explain candidate decisions exceed their limit")
	}
	if report.OmittedCandidateDecisions > 0 && len(report.CandidateDecisions) != report.CandidateDecisionLimit {
		return fmt.Errorf("Join frontier Explain reports omitted candidate decisions before reaching the decision limit")
	}
	if report.DominancePruningEnabled && len(reportDecisionsWithReason(report, "pareto-dominated")) > 0 && report.ParetoPrunedCandidates == 0 {
		return fmt.Errorf("Join frontier Explain contains Pareto rejections but reports no Pareto pruning")
	}

	capacityLimitedEvents := 0
	peakCandidates := 0
	paretoPrunedTotal := 0
	candidatesBeforeRetentionTotal := 0
	candidatesAfterRetentionTotal := 0
	largestEventWorkSpread := uint64(0)
	largestEventBoundaryGap := uint64(0)
	seenSubsets := make(map[string]struct{}, len(report.Decisions))
	maxInt := int(^uint(0) >> 1)
	for index, decision := range report.Decisions {
		if len(decision.SubsetRelationIndexes) < 2 || decision.CandidateCount < 2 ||
			decision.ParetoPrunedCandidates < 0 || decision.BaselineBudget <= 0 ||
			decision.FinalBudget <= 0 || decision.CapacityTruncatedCandidates <= 0 {
			return fmt.Errorf("Join frontier retention decision %d contains invalid counts", index)
		}
		if decision.WorkSpread < decision.BaselineBoundaryGap ||
			decision.WorkSpread < decision.FinalBoundaryGap {
			return fmt.Errorf("Join frontier retention decision %d has a boundary gap larger than its work spread", index)
		}
		if decision.WorkSpread > largestEventWorkSpread {
			largestEventWorkSpread = decision.WorkSpread
		}
		if decision.FinalBoundaryGap > largestEventBoundaryGap {
			largestEventBoundaryGap = decision.FinalBoundaryGap
		}
		subsetKey := fmt.Sprint(decision.SubsetRelationIndexes)
		if _, exists := seenSubsets[subsetKey]; exists {
			return fmt.Errorf("Join frontier retention decision %d repeats a subset", index)
		}
		seenSubsets[subsetKey] = struct{}{}
		if decision.CandidateCount > peakCandidates {
			peakCandidates = decision.CandidateCount
		}
		retained := decision.CandidateCount - decision.CapacityTruncatedCandidates
		if decision.ParetoPrunedCandidates > maxInt-paretoPrunedTotal ||
			decision.CandidateCount > maxInt-candidatesBeforeRetentionTotal ||
			retained > maxInt-candidatesAfterRetentionTotal {
			return fmt.Errorf("Join frontier aggregate counters overflow")
		}
		paretoPrunedTotal += decision.ParetoPrunedCandidates
		candidatesBeforeRetentionTotal += decision.CandidateCount
		candidatesAfterRetentionTotal += retained
		if decision.CapacityTruncatedCandidates > 0 {
			capacityLimitedEvents++
		}
		if decision.BaselineBudget > decision.CandidateCount ||
			decision.FinalBudget > decision.CandidateCount ||
			decision.CapacityTruncatedCandidates != decision.CandidateCount-decision.FinalBudget {
			return fmt.Errorf("Join frontier retention decision %d has inconsistent capacity truncation", index)
		}
		seen := make(map[int]struct{}, len(decision.SubsetRelationIndexes))
		previousRelationIndex := -1
		for _, relationIndex := range decision.SubsetRelationIndexes {
			if relationIndex < 0 || relationIndex >= len(relations) {
				return fmt.Errorf("Join frontier retention decision %d has an invalid relation index", index)
			}
			if _, exists := seen[relationIndex]; exists {
				return fmt.Errorf("Join frontier retention decision %d repeats a relation index", index)
			}
			if relationIndex <= previousRelationIndex {
				return fmt.Errorf("Join frontier retention decision %d relation indexes are not strictly increasing", index)
			}
			previousRelationIndex = relationIndex
			seen[relationIndex] = struct{}{}
		}
	}
	if report.CapacityLimitedEvents != capacityLimitedEvents {
		return fmt.Errorf("Join frontier capacity-limited event count does not match retention decisions")
	}
	if report.PeakCandidates < peakCandidates {
		return fmt.Errorf("Join frontier peak candidate count is below a recorded retention decision")
	}
	if report.LargestCandidateWorkSpread < largestEventWorkSpread {
		return fmt.Errorf("Join frontier largest work spread is below a recorded retention event")
	}
	if report.LargestRetentionBoundaryGap < largestEventBoundaryGap {
		return fmt.Errorf("Join frontier largest boundary gap is below a recorded retention event")
	}
	// RetentionEvents intentionally records only capacity-truncated subsets,
	// while the aggregate counters include every processed subset. The event
	// totals are therefore lower bounds, not exact global totals.
	if report.ParetoPrunedCandidates < paretoPrunedTotal {
		return fmt.Errorf("Join frontier Pareto-pruned aggregate is below recorded retention events")
	}
	if report.CandidatesBeforeRetention < candidatesBeforeRetentionTotal {
		return fmt.Errorf("Join frontier pre-retention aggregate is below recorded retention events")
	}
	if report.CandidatesAfterRetention < candidatesAfterRetentionTotal {
		return fmt.Errorf("Join frontier post-retention aggregate is below recorded retention events")
	}

	seenCandidateSignatures := make(map[string]struct{}, len(report.CandidateDecisions))
	// Nothing may describe one state identity with two different estimate
	// pairs. Rows are fixed by the DP signature, work only by the signature and
	// the path that reached it, so both are registered with their path.
	registry := newJoinOrderFrontierStateRegistry(len(report.CandidateDecisions) * 4)
	visibleParetoDecisions := 0
	for index, decision := range report.CandidateDecisions {
		if err := validateJoinOrderFrontierCandidateDecision(decision, relations, predicates); err != nil {
			return fmt.Errorf("Join frontier candidate decision %d: %w", index, err)
		}
		// A state survives Pareto pruning in one subset and can still be pruned
		// at a deeper level, so the same signature may appear more than once in
		// the bounded decision list. Re-descriptions are fine as long as they do
		// not contradict the estimates already registered for that identity.
		seenCandidateSignatures[decision.Signature] = struct{}{}
		if err := registry.register(
			decision.Signature, decision.EstimatedRows, decision.EstimatedWork, decision.RelationOrder,
		); err != nil {
			return fmt.Errorf("Join frontier candidate decision %d: %w", index, err)
		}
		if err := registry.register(
			decision.ParentSignature, decision.ParentEstimatedRows, decision.ParentEstimatedWork, decision.ParentRelationOrder,
		); err != nil {
			return fmt.Errorf("Join frontier candidate decision %d parent: %w", index, err)
		}
		for stepIndex, step := range decision.ParentAncestry {
			if err := registry.register(
				step.Signature, step.EstimatedRows, step.EstimatedWork,
				joinOrderFrontierAncestryStepOrder(decision.ParentRelationOrder, len(decision.ParentAncestry), stepIndex),
			); err != nil {
				return fmt.Errorf("Join frontier candidate decision %d parent ancestry step %d: %w", index, stepIndex, err)
			}
		}
		if decision.Reason == "pareto-dominated" {
			for stepIndex, step := range decision.DominatorAncestry {
				if err := registry.register(
					step.Signature, step.EstimatedRows, step.EstimatedWork,
					joinOrderFrontierAncestryStepOrder(decision.DominatorRelationOrder, len(decision.DominatorAncestry), stepIndex),
				); err != nil {
					return fmt.Errorf("Join frontier candidate decision %d dominator ancestry step %d: %w", index, stepIndex, err)
				}
			}
			visibleParetoDecisions++
		}
	}
	// Candidate decisions are bounded and may be omitted, so their visible
	// Pareto count is a lower bound on the global pruning counter.
	if visibleParetoDecisions > report.ParetoPrunedCandidates {
		return fmt.Errorf("Join frontier visible Pareto decisions exceed the global pruning counter")
	}
	if err := validateJoinOrderFrontierSelectedLineage(report.SelectedLineage, relations, predicates); err != nil {
		return fmt.Errorf("Join frontier selected lineage: %w", err)
	}
	for index, step := range report.SelectedLineage {
		if err := registry.register(
			step.Signature, step.EstimatedRows, step.EstimatedWork, step.RelationOrder,
		); err != nil {
			return fmt.Errorf("Join frontier selected lineage step %d: %w", index, err)
		}
	}
	return nil
}

func validateJoinOrderFrontierSelectedLineage(lineage []JoinOrderFrontierLineageStep, relations []JoinOrderRelation, predicates []JoinOrderPredicate) error {
	if len(lineage) != len(relations) {
		return fmt.Errorf("selected lineage has %d steps for %d relations", len(lineage), len(relations))
	}
	seenRelations := make(map[int]struct{}, len(lineage))
	seenSignatures := make(map[string]struct{}, len(lineage))
	prefix := make([]int, 0, len(lineage))
	for index, step := range lineage {
		if step.Ordinal != index || step.Signature == "" {
			return fmt.Errorf("step %d has an invalid ordinal or empty signature", index)
		}
		if step.RelationIndex < 0 || step.RelationIndex >= len(relations) {
			return fmt.Errorf("step %d has an out-of-range relation index", index)
		}
		if _, exists := seenRelations[step.RelationIndex]; exists {
			return fmt.Errorf("step %d repeats relation index %d", index, step.RelationIndex)
		}
		if _, exists := seenSignatures[step.Signature]; exists {
			return fmt.Errorf("step %d repeats lineage signature %q", index, step.Signature)
		}
		seenRelations[step.RelationIndex] = struct{}{}
		seenSignatures[step.Signature] = struct{}{}
		if step.RelationName != relations[step.RelationIndex].Name {
			return fmt.Errorf("step %d has a mismatched relation name", index)
		}
		if index > 0 && step.EstimatedWork < lineage[index-1].EstimatedWork {
			return fmt.Errorf("step %d estimated work decreases along the selected path", index)
		}
		prefix = append(prefix, step.RelationIndex)
		if len(step.RelationOrder) != len(prefix) {
			return fmt.Errorf("step %d relation order has an invalid prefix length", index)
		}
		for position, relationIndex := range prefix {
			if step.RelationOrder[position] != relationIndex {
				return fmt.Errorf("step %d relation order does not match selected prefix", index)
			}
		}
		if index == 0 {
			if len(step.PredicateIndexes) != 0 {
				return fmt.Errorf("root step must not contain join predicates")
			}
			if step.EstimatedWork != 0 {
				return fmt.Errorf("root step must have zero estimated work")
			}
			continue
		}
		if len(step.PredicateIndexes) == 0 {
			return fmt.Errorf("step %d has no predicate connecting the added relation", index)
		}
		if err := validateJoinOrderTransitionPredicateIndexes(
			step.PredicateIndexes, step.RelationIndex, prefix[:len(prefix)-1], predicates, len(relations),
		); err != nil {
			return fmt.Errorf("step %d predicate coverage: %w", index, err)
		}
		for _, predicateIndex := range step.PredicateIndexes {
			if predicateIndex < 0 || predicateIndex >= len(predicates) {
				return fmt.Errorf("step %d has an out-of-range predicate index", index)
			}
			predicate := predicates[predicateIndex]
			if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
				predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) ||
				predicate.LeftRelation == predicate.RightRelation {
				return fmt.Errorf("step %d references a predicate with invalid endpoints", index)
			}
			if predicate.LeftRelation != step.RelationIndex && predicate.RightRelation != step.RelationIndex {
				return fmt.Errorf("step %d predicate does not reference its added relation", index)
			}
			other := predicate.LeftRelation
			if other == step.RelationIndex {
				other = predicate.RightRelation
			}
			if _, exists := seenRelations[other]; !exists {
				return fmt.Errorf("step %d predicate does not connect to the selected prefix", index)
			}
		}
	}
	return nil
}


 // validateJoinOrderTransitionPredicateIndexes requires a transition to carry
 // every predicate that becomes evaluable when addedRelation joins parentPrefix.
 // Merely checking that listed predicates are valid is insufficient: omitting
 // one would make a transported Explain report describe a weaker join than the
 // optimizer actually planned.

func validateJoinOrderParentAncestryPredicateCoverage(
	ancestry []JoinOrderFrontierCandidateAncestryStep,
	parentOrder []int,
	predicates []JoinOrderPredicate,
	relationCount int,
) error {
	for _, step := range ancestry {
		position := -1
		for index, relationIndex := range parentOrder {
			if relationIndex == step.RelationIndex {
				position = index
				break
			}
		}
		if position < 0 {
			return fmt.Errorf("ancestry relation %d is absent from parent order", step.RelationIndex)
		}
		if position == 0 {
			if len(step.PredicateIndexes) != 0 {
				return fmt.Errorf("parent root relation %d unexpectedly carries predicates", step.RelationIndex)
			}
			continue
		}
		if err := validateJoinOrderTransitionPredicateIndexes(
			step.PredicateIndexes, step.RelationIndex, parentOrder[:position], predicates, relationCount,
		); err != nil {
			return fmt.Errorf("relation %d: %w", step.RelationIndex, err)
		}
	}
	return nil
}

func validateJoinOrderDominatorAncestryPredicateCoverage(
	ancestry []JoinOrderFrontierCandidateAncestryStep,
	candidateOrder []int,
	omittedSteps int,
	predicates []JoinOrderPredicate,
	relationCount int,
) error {
	subset := make(map[int]struct{}, len(candidateOrder))
	for _, relationIndex := range candidateOrder {
		subset[relationIndex] = struct{}{}
	}
	for index, step := range ancestry {
		if omittedSteps == 0 && index == 0 {
			if len(step.PredicateIndexes) != 0 {
				return fmt.Errorf("dominator root relation %d unexpectedly carries predicates", step.RelationIndex)
			}
			continue
		}
		// Every omitted node precedes the retained ancestry suffix. For a
		// retained step, its parent prefix is therefore the candidate subset
		// minus this step and all later retained nodes.
		parentPrefix := make([]int, 0, len(subset)-index-1)
		for relationIndex := range subset {
			if relationIndex == step.RelationIndex {
				continue
			}
			isLater := false
			for later := index + 1; later < len(ancestry); later++ {
				if ancestry[later].RelationIndex == relationIndex {
					isLater = true
					break
				}
			}
			if !isLater {
				parentPrefix = append(parentPrefix, relationIndex)
			}
		}
		if err := validateJoinOrderTransitionPredicateIndexes(
			step.PredicateIndexes, step.RelationIndex, parentPrefix, predicates, relationCount,
		); err != nil {
			return fmt.Errorf("relation %d: %w", step.RelationIndex, err)
		}
	}
	return nil
}

func validateJoinOrderTransitionPredicateIndexes(
	actual []int,
	addedRelation int,
	parentPrefix []int,
	predicates []JoinOrderPredicate,
	relationCount int,
) error {
	inParent := make(map[int]struct{}, len(parentPrefix))
	for _, relationIndex := range parentPrefix {
		if relationIndex < 0 || relationIndex >= relationCount {
			return fmt.Errorf("parent prefix contains out-of-range relation index %d", relationIndex)
		}
		if relationIndex == addedRelation {
			return fmt.Errorf("parent prefix already contains added relation %d", addedRelation)
		}
		if _, exists := inParent[relationIndex]; exists {
			return fmt.Errorf("parent prefix repeats relation index %d", relationIndex)
		}
		inParent[relationIndex] = struct{}{}
	}
	if addedRelation < 0 || addedRelation >= relationCount {
		return fmt.Errorf("added relation index %d is out of range", addedRelation)
	}

	want := make(map[int]struct{})
	for index, predicate := range predicates {
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= relationCount ||
			predicate.RightRelation < 0 || predicate.RightRelation >= relationCount ||
			predicate.LeftRelation == predicate.RightRelation {
			if predicate.LeftRelation == addedRelation || predicate.RightRelation == addedRelation {
				return fmt.Errorf("predicate %d has invalid relation endpoints", index)
			}
			continue
		}
		connectsAdded := predicate.LeftRelation == addedRelation
		other := predicate.RightRelation
		if predicate.RightRelation == addedRelation {
			connectsAdded = true
			other = predicate.LeftRelation
		}
		if !connectsAdded {
			continue
		}
		if _, exists := inParent[other]; exists {
			want[index] = struct{}{}
		}
	}
	if len(actual) != len(want) {
		return fmt.Errorf("contains %d predicate indexes; transition requires exactly %d", len(actual), len(want))
	}
	seen := make(map[int]struct{}, len(actual))
	for _, index := range actual {
		if _, exists := seen[index]; exists {
			return fmt.Errorf("repeats predicate index %d", index)
		}
		seen[index] = struct{}{}
		if _, exists := want[index]; !exists {
			return fmt.Errorf("predicate index %d does not belong to this transition", index)
		}
	}
	return nil
}

func reportDecisionsWithReason(report JoinOrderFrontierExplainReport, reason string) []JoinOrderFrontierCandidateDecision {
	result := make([]JoinOrderFrontierCandidateDecision, 0)
	for _, decision := range report.CandidateDecisions {
		if decision.Reason == reason {
			result = append(result, decision)
		}
	}
	return result
}

func validateJoinOrderFrontierCandidateDecision(decision JoinOrderFrontierCandidateDecision, relations []JoinOrderRelation, predicates []JoinOrderPredicate) error {
	if decision.Signature == "" || decision.Reason == "" || len(decision.RelationOrder) == 0 {
		return fmt.Errorf("candidate signature, reason, and relation order are required")
	}
	if decision.ParentSignature == "" || len(decision.ParentRelationOrder)+1 != len(decision.RelationOrder) {
		return fmt.Errorf("candidate parent lineage is incomplete")
	}
	if decision.AddedRelationIndex < 0 || decision.AddedRelationIndex >= len(relations) {
		return fmt.Errorf("added relation index is out of range")
	}
	if decision.RelationOrder[len(decision.RelationOrder)-1] != decision.AddedRelationIndex {
		return fmt.Errorf("added relation does not match candidate relation order")
	}
	for index, relationIndex := range decision.RelationOrder {
		if relationIndex < 0 || relationIndex >= len(relations) {
			return fmt.Errorf("relation order index %d is out of range", index)
		}
		for prior := 0; prior < index; prior++ {
			if decision.RelationOrder[prior] == relationIndex {
				return fmt.Errorf("relation order repeats relation index %d", relationIndex)
			}
		}
	}
	for index, relationIndex := range decision.ParentRelationOrder {
		if relationIndex != decision.RelationOrder[index] {
			return fmt.Errorf("parent relation order is not the candidate prefix")
		}
	}
	if decision.OmittedParentAncestrySteps < 0 || decision.OmittedDominatorAncestrySteps < 0 {
		return fmt.Errorf("omitted ancestry counts must be non-negative")
	}
	if decision.EstimatedWork < decision.ParentEstimatedWork {
		return fmt.Errorf("candidate estimated work is below its parent's accumulated work")
	}

	wantParentSteps := len(decision.ParentRelationOrder)
	if wantParentSteps > joinOrderFrontierExplainAncestryDepthLimit {
		wantParentSteps = joinOrderFrontierExplainAncestryDepthLimit
	}
	if len(decision.ParentAncestry) != wantParentSteps ||
		decision.OmittedParentAncestrySteps != len(decision.ParentRelationOrder)-wantParentSteps {
		return fmt.Errorf("parent ancestry does not match its depth limit")
	}
	for index, step := range decision.ParentAncestry {
		wantRelation := decision.ParentRelationOrder[len(decision.ParentRelationOrder)-wantParentSteps+index]
		if step.Signature == "" || step.RelationIndex != wantRelation {
			return fmt.Errorf("parent ancestry step %d does not match the retained parent suffix", index)
		}
		if step.RelationName != relations[wantRelation].Name {
			return fmt.Errorf("parent ancestry step %d has a mismatched relation name", index)
		}
		if err := validateJoinOrderAncestryStep(step, len(relations), len(predicates)); err != nil {
			return fmt.Errorf("parent ancestry step %d: %w", index, err)
		}
	}
	if err := validateJoinOrderAncestryWork(decision.ParentAncestry, decision.OmittedParentAncestrySteps); err != nil {
		return fmt.Errorf("parent ancestry work: %w", err)
	}
	if wantParentSteps > 0 {
		lastParent := decision.ParentAncestry[len(decision.ParentAncestry)-1]
		if lastParent.Signature != decision.ParentSignature ||
			lastParent.EstimatedRows != decision.ParentEstimatedRows ||
			lastParent.EstimatedWork != decision.ParentEstimatedWork {
			return fmt.Errorf("immediate parent ancestry does not match parent identity and estimates")
		}
	}
	if err := validateJoinOrderParentAncestryPredicateCoverage(
		decision.ParentAncestry, decision.ParentRelationOrder, predicates, len(relations),
	); err != nil {
		return fmt.Errorf("parent ancestry predicate coverage: %w", err)
	}

	if len(decision.PredicateIndexes) == 0 {
		return fmt.Errorf("candidate has no connecting predicates")
	}
	if err := validateJoinOrderTransitionPredicateIndexes(
		decision.PredicateIndexes, decision.AddedRelationIndex, decision.ParentRelationOrder, predicates, len(relations),
	); err != nil {
		return fmt.Errorf("candidate predicate coverage: %w", err)
	}
	for _, predicateIndex := range decision.PredicateIndexes {
		if predicateIndex < 0 || predicateIndex >= len(predicates) {
			return fmt.Errorf("predicate index %d is out of range", predicateIndex)
		}
		predicate := predicates[predicateIndex]
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
			predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) ||
			predicate.LeftRelation == predicate.RightRelation {
			return fmt.Errorf("predicate %d has invalid relation endpoints", predicateIndex)
		}
		if predicate.LeftRelation != decision.AddedRelationIndex && predicate.RightRelation != decision.AddedRelationIndex {
			return fmt.Errorf("predicate %d does not reference the added relation", predicateIndex)
		}
		other := predicate.LeftRelation
		if other == decision.AddedRelationIndex {
			other = predicate.RightRelation
		}
		found := false
		for _, parentRelation := range decision.ParentRelationOrder {
			if parentRelation == other {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("predicate %d does not connect to the parent relation prefix", predicateIndex)
		}
	}

	switch decision.Reason {
	case "pareto-dominated":
		if decision.DominatedBySignature == "" || len(decision.DominatorAncestry) == 0 {
			return fmt.Errorf("Pareto rejection is missing its dominator witness")
		}
		if decision.DominatedBySignature == decision.Signature {
			return fmt.Errorf("Pareto rejection cannot dominate itself")
		}
		last := decision.DominatorAncestry[len(decision.DominatorAncestry)-1]
		if last.Signature != decision.DominatedBySignature {
			return fmt.Errorf("dominator ancestry does not terminate at the dominator")
		}
		if last.EstimatedRows > decision.EstimatedRows || last.EstimatedWork > decision.EstimatedWork ||
			(last.EstimatedRows == decision.EstimatedRows && last.EstimatedWork == decision.EstimatedWork) {
			return fmt.Errorf("Pareto dominator estimates do not strictly dominate the candidate")
		}
		// A dominator is a sibling state in the same subset bucket: both paths
		// build the same relation set, in general through different orders. Its
		// bounded ancestry is therefore ordered against its own path, and the
		// path itself must stay consistent with the candidate's subset.
		if len(decision.DominatorRelationOrder) != len(decision.RelationOrder) {
			return fmt.Errorf("dominator path length does not match the candidate path length")
		}
		subset := make(map[int]struct{}, len(decision.RelationOrder))
		for _, relationIndex := range decision.RelationOrder {
			if relationIndex < 0 || relationIndex >= len(relations) {
				return fmt.Errorf("candidate relation order contains out-of-range relation index %d", relationIndex)
			}
			subset[relationIndex] = struct{}{}
		}
		dominatorSubset := make(map[int]struct{}, len(decision.DominatorRelationOrder))
		for _, relationIndex := range decision.DominatorRelationOrder {
			if relationIndex < 0 || relationIndex >= len(relations) {
				return fmt.Errorf("dominator relation order contains out-of-range relation index %d", relationIndex)
			}
			if _, exists := subset[relationIndex]; !exists {
				return fmt.Errorf("dominator path adds relation index %d outside the candidate subset", relationIndex)
			}
			if _, exists := dominatorSubset[relationIndex]; exists {
				return fmt.Errorf("dominator path repeats relation index %d", relationIndex)
			}
			dominatorSubset[relationIndex] = struct{}{}
		}
		wantDominatorSteps := len(decision.DominatorRelationOrder)
		if wantDominatorSteps > joinOrderFrontierExplainAncestryDepthLimit {
			wantDominatorSteps = joinOrderFrontierExplainAncestryDepthLimit
		}
		if len(decision.DominatorAncestry) != wantDominatorSteps ||
			decision.OmittedDominatorAncestrySteps != len(decision.DominatorRelationOrder)-wantDominatorSteps {
			return fmt.Errorf("dominator ancestry does not match its depth limit")
		}
		seenDominatorRelations := make(map[int]struct{}, len(decision.DominatorAncestry))
		seenDominatorSignatures := make(map[string]struct{}, len(decision.DominatorAncestry))
		dominatorOffset := len(decision.DominatorRelationOrder) - len(decision.DominatorAncestry)
		for index, step := range decision.DominatorAncestry {
			if err := validateJoinOrderAncestryStep(step, len(relations), len(predicates)); err != nil {
				return fmt.Errorf("dominator ancestry step %d: %w", index, err)
			}
			if step.RelationName != relations[step.RelationIndex].Name {
				return fmt.Errorf("dominator ancestry step %d has a mismatched relation name", index)
			}
			if _, exists := subset[step.RelationIndex]; !exists {
				return fmt.Errorf("dominator ancestry step %d is outside the candidate relation subset", index)
			}
			if step.RelationIndex != decision.DominatorRelationOrder[dominatorOffset+index] {
				return fmt.Errorf("dominator ancestry step %d is not in dominator path order", index)
			}
			if _, exists := seenDominatorRelations[step.RelationIndex]; exists {
				return fmt.Errorf("dominator ancestry repeats relation index %d", step.RelationIndex)
			}
			if _, exists := seenDominatorSignatures[step.Signature]; exists {
				return fmt.Errorf("dominator ancestry repeats signature %q", step.Signature)
			}
			seenDominatorRelations[step.RelationIndex] = struct{}{}
			seenDominatorSignatures[step.Signature] = struct{}{}
		}
		if err := validateJoinOrderAncestryWork(decision.DominatorAncestry, decision.OmittedDominatorAncestrySteps); err != nil {
			return fmt.Errorf("dominator ancestry work: %w", err)
		}
		if err := validateJoinOrderDominatorAncestryPredicateCoverage(
			decision.DominatorAncestry, decision.DominatorRelationOrder, decision.OmittedDominatorAncestrySteps, predicates, len(relations),
		); err != nil {
			return fmt.Errorf("dominator ancestry predicate coverage: %w", err)
		}
	case "top-k-rank-cutoff":
		if decision.Rank <= decision.RetentionBudget || decision.RetentionBudget <= 0 {
			return fmt.Errorf("rank-cutoff rank and retention budget are inconsistent")
		}
		if decision.DominatedBySignature != "" || len(decision.DominatorAncestry) != 0 {
			return fmt.Errorf("rank-cutoff rejection must not carry a Pareto dominator")
		}
	case "reservation-displacement":
		if decision.Rank <= 0 || decision.Rank > decision.RetentionBudget || decision.RetentionBudget <= 0 {
			return fmt.Errorf("reservation-displacement rank and retention budget are inconsistent")
		}
		if decision.DominatedBySignature != "" || len(decision.DominatorAncestry) != 0 {
			return fmt.Errorf("reservation-displacement must not carry a Pareto dominator")
		}
	default:
		return fmt.Errorf("unknown candidate rejection reason %q", decision.Reason)
	}
	return nil
}

func validateJoinOrderAncestryStep(step JoinOrderFrontierCandidateAncestryStep, relationCount, predicateCount int) error {
	if step.Signature == "" || step.RelationIndex < 0 || step.RelationIndex >= relationCount {
		return fmt.Errorf("ancestry signature or relation index is invalid")
	}
	for _, predicateIndex := range step.PredicateIndexes {
		if predicateIndex < 0 || predicateIndex >= predicateCount {
			return fmt.Errorf("ancestry predicate index %d is out of range", predicateIndex)
		}
	}
	return nil
}


// validateJoinOrderAncestryWork checks the accumulated-work invariant carried
// by immutable DP lineage nodes. A complete path starts at zero; a bounded
// suffix may start above zero but must never move backwards.
func validateJoinOrderAncestryWork(
	ancestry []JoinOrderFrontierCandidateAncestryStep,
	omittedSteps int,
) error {
	if len(ancestry) == 0 {
		return nil
	}
	if omittedSteps == 0 && ancestry[0].EstimatedWork != 0 {
		return fmt.Errorf("complete ancestry root must have zero estimated work")
	}
	for index := 1; index < len(ancestry); index++ {
		if ancestry[index].EstimatedWork < ancestry[index-1].EstimatedWork {
			return fmt.Errorf("estimated work decreases between ancestry steps %d and %d", index-1, index)
		}
	}
	return nil
}
