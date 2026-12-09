package runtime

import "testing"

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
