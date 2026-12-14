package runtime

import (
	"fmt"
	"testing"
)

func denseJoinExplainFixture() ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, 5)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: string(rune('A' + i)),
			Rows: uint64(100 + i*31),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 10)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right,
				LeftKey: "k", RightKey: "k",
			})
		}
	}
	return relations, predicates
}

func TestValidateJoinOrderFrontierExplainRequiresCompleteSelectedPredicateCoverage(t *testing.T) {
	relations, predicates := denseJoinExplainFixture()
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("valid optimizer report rejected: %v", err)
	}

	mutated := report
	mutated.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	found := false
	for index := 1; index < len(mutated.SelectedLineage); index++ {
		if len(mutated.SelectedLineage[index].PredicateIndexes) < 2 {
			continue
		}
		step := mutated.SelectedLineage[index]
		step.PredicateIndexes = append([]int(nil), step.PredicateIndexes[:len(step.PredicateIndexes)-1]...)
		mutated.SelectedLineage[index] = step
		found = true
		break
	}
	if !found {
		t.Fatalf("dense selected path did not expose a multi-predicate transition: %+v", report.SelectedLineage)
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("selected lineage with an omitted join predicate was accepted")
	}
}

func TestValidateJoinOrderFrontierExplainRequiresCompleteCandidatePredicateCoverage(t *testing.T) {
	relations, predicates := denseJoinExplainFixture()
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("valid optimizer report rejected: %v", err)
	}

	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	found := false
	for index, decision := range mutated.CandidateDecisions {
		if len(decision.PredicateIndexes) < 2 {
			continue
		}
		decision.PredicateIndexes = append([]int(nil), decision.PredicateIndexes...)
		decision.PredicateIndexes[len(decision.PredicateIndexes)-1] = decision.PredicateIndexes[0]
		mutated.CandidateDecisions[index] = decision
		found = true
		break
	}
	if !found {
		t.Fatalf("frontier report did not expose a multi-predicate candidate decision")
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("candidate decision with a duplicated/missing join predicate was accepted")
	}
}


func TestValidateJoinOrderFrontierExplainRequiresCompleteAncestryPredicateCoverage(t *testing.T) {
	relations, predicates := denseJoinExplainFixture()
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("valid optimizer report rejected: %v", err)
	}

	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	found := false
	for index, decision := range mutated.CandidateDecisions {
		if len(decision.ParentAncestry) == 0 {
			continue
		}
		ancestry := append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.ParentAncestry...)
		for stepIndex := range ancestry {
			if len(ancestry[stepIndex].PredicateIndexes) < 2 {
				continue
			}
			ancestry[stepIndex].PredicateIndexes = append([]int(nil), ancestry[stepIndex].PredicateIndexes[:len(ancestry[stepIndex].PredicateIndexes)-1]...)
			decision.ParentAncestry = ancestry
			mutated.CandidateDecisions[index] = decision
			found = true
			break
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatalf("frontier report did not expose a multi-predicate parent ancestry step")
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("parent ancestry with an omitted join predicate was accepted")
	}
}


func TestValidateJoinOrderFrontierExplainRequiresCompleteDominatorAncestry(t *testing.T) {
	relations, predicates := denseJoinExplainFixture()
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("valid optimizer report rejected: %v", err)
	}

	decisionIndex := -1
	stepIndex := -1
	for index, decision := range report.CandidateDecisions {
		if decision.Reason != "pareto-dominated" {
			continue
		}
		for candidateStep := range decision.DominatorAncestry {
			if len(decision.DominatorAncestry[candidateStep].PredicateIndexes) > 0 {
				decisionIndex, stepIndex = index, candidateStep
				break
			}
		}
		if decisionIndex >= 0 {
			break
		}
	}
	if decisionIndex < 0 {
		t.Fatalf("dense fixture did not produce a Pareto dominator ancestry witness")
	}

	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	decision := mutated.CandidateDecisions[decisionIndex]
	decision.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
	step := decision.DominatorAncestry[stepIndex]
	if len(step.PredicateIndexes) > 1 {
		step.PredicateIndexes = append([]int(nil), step.PredicateIndexes[:len(step.PredicateIndexes)-1]...)
	} else {
		step.PredicateIndexes = append(step.PredicateIndexes, step.PredicateIndexes[0])
	}
	decision.DominatorAncestry[stepIndex] = step
	mutated.CandidateDecisions[decisionIndex] = decision
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("dominator ancestry with incomplete or duplicated predicate coverage was accepted")
	}

	mutated = report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	decision = mutated.CandidateDecisions[decisionIndex]
	decision.OmittedDominatorAncestrySteps++
	mutated.CandidateDecisions[decisionIndex] = decision
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("dominator ancestry with an inconsistent omitted-step count was accepted")
	}
}

func TestValidateJoinOrderFrontierExplainHandlesTruncatedDominatorAncestry(t *testing.T) {
	const relationCount = 10
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, relationCount-1)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("r%d", i), Rows: 1000, DistinctKeys: map[string]uint64{fmt.Sprintf("k%d", i): 100}}
		if i == 0 { continue }
		key := fmt.Sprintf("k%d", i)
		relations[i-1].DistinctKeys[key] = 100
		predicates[i-1] = JoinOrderPredicate{LeftRelation: i-1, RightRelation: i, LeftKey: key, RightKey: key}
	}
	parentOrder := make([]int, relationCount-1)
	candidateOrder := make([]int, relationCount)
	for i := range candidateOrder { candidateOrder[i] = i; if i < relationCount-1 { parentOrder[i] = i } }
	parentAncestry := make([]JoinOrderFrontierCandidateAncestryStep, 0, 8)
	for relationIndex := 1; relationIndex < relationCount-1; relationIndex++ {
		parentAncestry = append(parentAncestry, JoinOrderFrontierCandidateAncestryStep{
			Signature: fmt.Sprintf("parent-%d", relationIndex), RelationIndex: relationIndex,
			RelationName: relations[relationIndex].Name, PredicateIndexes: []int{relationIndex - 1},
			EstimatedRows: uint64(1000 - relationIndex*10), EstimatedWork: uint64(1000 + relationIndex*10),
		})
	}
	dominatorAncestry := make([]JoinOrderFrontierCandidateAncestryStep, 0, 8)
	for relationIndex := 2; relationIndex < relationCount; relationIndex++ {
		dominatorAncestry = append(dominatorAncestry, JoinOrderFrontierCandidateAncestryStep{
			Signature: fmt.Sprintf("dominator-%d", relationIndex), RelationIndex: relationIndex,
			RelationName: relations[relationIndex].Name, PredicateIndexes: []int{relationIndex - 1},
			EstimatedRows: uint64(500 - relationIndex*10), EstimatedWork: uint64(100 + relationIndex*10),
		})
	}
	decision := JoinOrderFrontierCandidateDecision{
		Signature: "candidate", RelationOrder: candidateOrder, EstimatedRows: 1000, EstimatedWork: 2000,
		Reason: "pareto-dominated", DominatedBySignature: "dominator-9",
		ParentSignature: "parent-8", ParentRelationOrder: parentOrder,
		ParentEstimatedRows: 920, ParentEstimatedWork: 1080, AddedRelationIndex: 9, PredicateIndexes: []int{8},
		ParentAncestry: parentAncestry, OmittedParentAncestrySteps: 1,
		DominatorAncestry: dominatorAncestry, OmittedDominatorAncestrySteps: 2,
		DominatorRelationOrder: candidateOrder,
	}
	if err := validateJoinOrderFrontierCandidateDecision(decision, relations, predicates); err != nil {
		t.Fatalf("valid truncated ancestry rejected: %v", err)
	}
	mutated := decision
	mutated.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
	mutated.DominatorAncestry[0].PredicateIndexes = nil
	if err := validateJoinOrderFrontierCandidateDecision(mutated, relations, predicates); err == nil {
		t.Fatal("truncated dominator ancestry with a missing prefix-connecting predicate was accepted")
	}
	mutated = decision
	mutated.OmittedDominatorAncestrySteps = 1
	if err := validateJoinOrderFrontierCandidateDecision(mutated, relations, predicates); err == nil {
		t.Fatal("truncated dominator ancestry with an incorrect omitted-prefix count was accepted")
	}
}
