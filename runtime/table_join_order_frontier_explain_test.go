package runtime

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func TestOptimizeInnerJoinOrderWithFrontierExplainMatchesOptimizer(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: string(rune('A'+i)), Rows: uint64(100+i*37), DistinctKeys: map[string]uint64{"k": uint64(10+i*3)}}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations { for right := left+1; right < len(relations); right++ {
		predicates = append(predicates, JoinOrderPredicate{LeftRelation:left, RightRelation:right, LeftKey:"k", RightKey:"k"})
	} }
	plan, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer produced an invalid Explain report: %v", err)
	}
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan, baseline) { t.Fatalf("instrumentation changed plan: got %+v want %+v", plan, baseline) }
	if report.SchemaVersion != 1 || !report.DominancePruningEnabled { t.Fatalf("unexpected header: %+v", report) }
	if report.RetentionEvents != len(report.Decisions) { t.Fatalf("event count mismatch: %+v", report) }
	for _, decision := range report.Decisions {
		if len(decision.SubsetRelationIndexes)<2 || decision.CandidateCount<=decision.FinalBudget ||
			decision.CapacityTruncatedCandidates!=decision.CandidateCount-decision.FinalBudget {
			t.Fatalf("invalid retention decision: %+v", decision)
		}
	}
}

func TestOptimizeInnerJoinOrderWithFrontierExplainMarksFeedbackMode(t *testing.T) {
	relations:=[]JoinOrderRelation{{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},{Name:"B",Rows:20,DistinctKeys:map[string]uint64{"b":10}}}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	plan,report,err:=OptimizeInnerJoinOrderWithFrontierExplain(relations,predicates,[]JoinOrderStageFeedback{{StageFingerprint:"evidence",SampleCount:1,WeightPercent:50}},0)
	if err!=nil { t.Fatal(err) }
	if len(plan.RelationOrder)!=2 || report.DominancePruningEnabled { t.Fatalf("feedback mode not represented: %+v %+v",plan,report) }
}

func TestOptimizeInnerJoinOrderWithFrontierExplainRejectsInvalidInput(t *testing.T) {
	relations:=[]JoinOrderRelation{{Name:"A"},{Name:"B"}}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	if _,_,err:=OptimizeInnerJoinOrderWithFrontierExplain(relations,predicates,nil,-1); err==nil { t.Fatal("expected negative limit error") }
	duplicate:=[]JoinOrderStageFeedback{{StageFingerprint:"same",SampleCount:1},{StageFingerprint:"same",SampleCount:2}}
	if _,_,err:=OptimizeInnerJoinOrderWithFrontierExplain(relations,predicates,duplicate,0); err==nil { t.Fatal("expected duplicate feedback error") }
}


func TestFrontierExplainIncludesBoundedCandidateRejectionReasons(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: string(rune('A'+i)), Rows: uint64(100+i*29), DistinctKeys: map[string]uint64{"k": uint64(8+i*2)}}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left+1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{LeftRelation:left, RightRelation:right, LeftKey:"k", RightKey:"k"})
		}
	}
	_, first, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	_, second, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(first.CandidateDecisions, second.CandidateDecisions) {
		t.Fatal("candidate decisions are not deterministic")
	}
	if len(first.CandidateDecisions) == 0 && first.OmittedCandidateDecisions == 0 {
		t.Fatalf("expected at least one observed candidate rejection: %+v", first)
	}
	if len(first.CandidateDecisions) > first.CandidateDecisionLimit ||
		first.CandidateDecisionLimit != joinOrderFrontierExplainCandidateDecisionLimit {
		t.Fatalf("candidate decision bound violated: %+v", first)
	}
	if first.OmittedCandidateDecisions < 0 {
		t.Fatalf("negative omitted decision count: %+v", first)
	}
	for _, decision := range first.CandidateDecisions {
		if decision.Signature == "" || len(decision.RelationOrder) == 0 || decision.Reason == "" {
			t.Fatalf("incomplete candidate decision: %+v", decision)
		}
		if decision.AddedRelationIndex < 0 || decision.AddedRelationIndex >= len(relations) ||
			len(decision.PredicateIndexes) == 0 ||
			len(decision.ParentRelationOrder)+1 != len(decision.RelationOrder) ||
			decision.ParentSignature == "" {
			t.Fatalf("candidate decision is missing its source lineage: %+v", decision)
		}
		if decision.RelationOrder[len(decision.RelationOrder)-1] != decision.AddedRelationIndex {
			t.Fatalf("added relation does not match candidate order: %+v", decision)
		}
		if !reflect.DeepEqual(decision.ParentRelationOrder, decision.RelationOrder[:len(decision.RelationOrder)-1]) {
			t.Fatalf("parent relation order does not match candidate prefix: %+v", decision)
		}
		for _, predicateIndex := range decision.PredicateIndexes {
			if predicateIndex < 0 || predicateIndex >= len(predicates) {
				t.Fatalf("candidate has invalid predicate index: %+v", decision)
			}
			predicate := predicates[predicateIndex]
			newRelation := decision.AddedRelationIndex
			if predicate.LeftRelation != newRelation && predicate.RightRelation != newRelation {
				t.Fatalf("predicate does not reference added relation: %+v", decision)
			}
			other := predicate.LeftRelation
			if other == newRelation { other = predicate.RightRelation }
			foundParent := false
			for _, prior := range decision.ParentRelationOrder {
				if prior == other { foundParent = true; break }
			}
			if !foundParent {
				t.Fatalf("predicate does not connect to parent prefix: %+v", decision)
			}
		}
		wantParentSteps := len(decision.ParentRelationOrder)
		if wantParentSteps > joinOrderFrontierExplainAncestryDepthLimit { wantParentSteps = joinOrderFrontierExplainAncestryDepthLimit }
		if len(decision.ParentAncestry) != wantParentSteps ||
			decision.OmittedParentAncestrySteps != len(decision.ParentRelationOrder)-wantParentSteps {
			t.Fatalf("parent ancestry depth/budget mismatch: %+v", decision)
		}
		for i, step := range decision.ParentAncestry {
			if step.RelationIndex != decision.ParentRelationOrder[len(decision.ParentRelationOrder)-wantParentSteps+i] ||
				step.RelationName != relations[step.RelationIndex].Name {
				t.Fatalf("parent ancestry step %d is inconsistent: %+v", i, step)
			}
		}
		switch decision.Reason {
		case "pareto-dominated":
			if decision.DominatedBySignature == "" { t.Fatalf("missing dominance witness: %+v", decision) }
			if len(decision.DominatorAncestry) == 0 ||
				decision.DominatorAncestry[len(decision.DominatorAncestry)-1].Signature != decision.DominatedBySignature {
				t.Fatalf("missing dominator ancestry: %+v", decision)
			}
			if len(decision.DominatorAncestry) > joinOrderFrontierExplainAncestryDepthLimit ||
				decision.OmittedDominatorAncestrySteps < 0 {
				t.Fatalf("dominator ancestry exceeded bound: %+v", decision)
			}
		case "top-k-rank-cutoff":
			if decision.Rank <= decision.RetentionBudget || decision.RetentionBudget <= 0 {
				t.Fatalf("rank-cutoff record has inconsistent rank/budget: %+v", decision)
			}
		case "reservation-displacement":
			if decision.Rank <= 0 || decision.Rank > decision.RetentionBudget || decision.RetentionBudget <= 0 {
				t.Fatalf("reservation-displacement record has inconsistent rank/budget: %+v", decision)
			}
		default:
			t.Fatalf("unknown candidate rejection reason %q", decision.Reason)
		}
	}
}

func TestRecordFrontierCandidateDecisionEnforcesHardLimit(t *testing.T) {
	var diagnostics joinOrderFrontierDiagnostics
	for i:=0; i<joinOrderFrontierExplainCandidateDecisionLimit+7; i++ {
		recordJoinOrderFrontierCandidateDecision(&diagnostics, JoinOrderFrontierCandidateDecision{
			Signature: fmt.Sprintf("sig-%04d", i), Reason: "top-k-rank-cutoff",
		})
	}
	if len(diagnostics.CandidateDecisions)!=joinOrderFrontierExplainCandidateDecisionLimit ||
		diagnostics.OmittedCandidateDecisions!=7 {
		t.Fatalf("candidate decision limit not enforced: kept=%d omitted=%d",
			len(diagnostics.CandidateDecisions), diagnostics.OmittedCandidateDecisions)
	}
}

func TestBuildJoinOrderCandidateAncestryEnforcesDepthLimit(t *testing.T) {
	relations := make([]JoinOrderRelation, 12)
	var lineage *joinOrderDPLineage
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("R%d", i)}
		lineage = &joinOrderDPLineage{
			signature: fmt.Sprintf("state-%02d", i),
			relationIndex: i,
			predicateIndexes: func() []int {
				if i == 0 { return nil }
				return []int{i - 1}
			}(),
			rows: uint64(100 + i),
			work: uint64(200 + i),
			parent: lineage,
		}
	}
	steps, omitted := buildJoinOrderCandidateAncestry(lineage, relations)
	if len(steps) != joinOrderFrontierExplainAncestryDepthLimit ||
		omitted != len(relations)-joinOrderFrontierExplainAncestryDepthLimit {
		t.Fatalf("ancestry depth bound mismatch: steps=%d omitted=%d", len(steps), omitted)
	}
	for i, step := range steps {
		wantIndex := len(relations)-len(steps)+i
		if step.RelationIndex != wantIndex ||
			step.RelationName != relations[wantIndex].Name ||
			step.Signature != fmt.Sprintf("state-%02d", wantIndex) ||
			step.EstimatedRows != uint64(100+wantIndex) ||
			step.EstimatedWork != uint64(200+wantIndex) {
			t.Fatalf("ancestry step %d is out of order or incomplete: %+v", i, step)
		}
		if wantIndex == 0 && len(step.PredicateIndexes) != 0 {
			t.Fatalf("root ancestry unexpectedly has predicates: %+v", step)
		}
		if wantIndex > 0 && !reflect.DeepEqual(step.PredicateIndexes, []int{wantIndex - 1}) {
			t.Fatalf("ancestry predicate indexes are out of order at relation %d: %+v", wantIndex, step)
		}
	}
}



func TestValidateJoinOrderFrontierExplainReportRejectsInconsistentCandidate(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("R%d", i), Rows: uint64(100+i*31), DistinctKeys: map[string]uint64{"k": uint64(10+i)}}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k"})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("expected valid optimizer report: %v", err)
	}
	if len(report.CandidateDecisions) == 0 { t.Fatal("expected candidate decisions") }

	badPrefix := report
	badPrefix.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	badPrefix.CandidateDecisions[0].ParentRelationOrder = append([]int(nil), report.CandidateDecisions[0].ParentRelationOrder...)
	badPrefix.CandidateDecisions[0].ParentRelationOrder[0] = len(relations) + 1
	if err := ValidateJoinOrderFrontierExplainReport(badPrefix, relations, predicates); err == nil {
		t.Fatal("expected mismatched parent prefix to be rejected")
	}

	badPredicate := report
	badPredicate.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	badPredicate.CandidateDecisions[0].PredicateIndexes = []int{len(predicates)}
	if err := ValidateJoinOrderFrontierExplainReport(badPredicate, relations, predicates); err == nil {
		t.Fatal("expected out-of-range predicate index to be rejected")
	}

	duplicateCandidate := report
	duplicateCandidate.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	duplicateCandidate.CandidateDecisions = append(duplicateCandidate.CandidateDecisions, duplicateCandidate.CandidateDecisions[0])
	if err := ValidateJoinOrderFrontierExplainReport(duplicateCandidate, relations, predicates); err == nil {
		t.Fatal("expected duplicate candidate signature to be rejected")
	}

	excessPareto := report
	excessPareto.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	excessPareto.ParetoPrunedCandidates = 0
	hasPareto := false
	for _, decision := range excessPareto.CandidateDecisions {
		if decision.Reason == "pareto-dominated" {
			hasPareto = true
			break
		}
	}
	if hasPareto {
		if err := ValidateJoinOrderFrontierExplainReport(excessPareto, relations, predicates); err == nil {
			t.Fatal("expected visible Pareto decisions above the aggregate to be rejected")
		}
	}

	sharedParentConflict := report
	sharedParentConflict.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	foundSharedParent := false
	for i := 0; i < len(sharedParentConflict.CandidateDecisions) && !foundSharedParent; i++ {
		for j := i + 1; j < len(sharedParentConflict.CandidateDecisions); j++ {
			first := sharedParentConflict.CandidateDecisions[i]
			second := sharedParentConflict.CandidateDecisions[j]
			if first.ParentSignature == "" || first.ParentSignature != second.ParentSignature {
				continue
			}
			if !reflect.DeepEqual(first.ParentRelationOrder, second.ParentRelationOrder) ||
				first.ParentEstimatedRows != second.ParentEstimatedRows ||
				first.ParentEstimatedWork != second.ParentEstimatedWork {
				continue
			}
			if len(second.ParentAncestry) == 0 {
				continue
			}
			sharedParentConflict.CandidateDecisions[j].ParentEstimatedRows++
			sharedParentConflict.CandidateDecisions[j].ParentAncestry = append(
				[]JoinOrderFrontierCandidateAncestryStep(nil), second.ParentAncestry...)
			last := len(sharedParentConflict.CandidateDecisions[j].ParentAncestry) - 1
			sharedParentConflict.CandidateDecisions[j].ParentAncestry[last].EstimatedRows++
			foundSharedParent = true
			break
		}
	}
	if !foundSharedParent {
		t.Fatal("fixture did not expose two candidate decisions with a shared parent signature")
	}
	if err := ValidateJoinOrderFrontierExplainReport(sharedParentConflict, relations, predicates); err == nil {
		t.Fatal("expected conflicting cross-record parent identity to be rejected")
	}

	ancestorConflict := report
	ancestorConflict.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	foundAncestorConflict := false
	for i := 0; i < len(ancestorConflict.CandidateDecisions) && !foundAncestorConflict; i++ {
		first := ancestorConflict.CandidateDecisions[i]
		if len(first.ParentAncestry) < 2 {
			continue
		}
		for j := i + 1; j < len(ancestorConflict.CandidateDecisions); j++ {
			second := ancestorConflict.CandidateDecisions[j]
			for _, firstStep := range first.ParentAncestry {
				for b, secondStep := range second.ParentAncestry {
					if firstStep.Signature == "" || firstStep.Signature != secondStep.Signature ||
						firstStep.RelationIndex != secondStep.RelationIndex ||
						firstStep.EstimatedRows != secondStep.EstimatedRows ||
						firstStep.EstimatedWork != secondStep.EstimatedWork {
						continue
					}
					ancestorConflict.CandidateDecisions[j].ParentAncestry = append(
						[]JoinOrderFrontierCandidateAncestryStep(nil), second.ParentAncestry...)
					ancestorConflict.CandidateDecisions[j].ParentAncestry[b].EstimatedRows++
					if b == len(second.ParentAncestry)-1 {
						ancestorConflict.CandidateDecisions[j].ParentEstimatedRows++
					}
					foundAncestorConflict = true
					break
				}
				if foundAncestorConflict { break }
			}
			if foundAncestorConflict { break }
		}
	}
	if !foundAncestorConflict {
		t.Fatal("fixture did not expose a shared retained ancestor signature")
	}
	if err := ValidateJoinOrderFrontierExplainReport(ancestorConflict, relations, predicates); err == nil {
		t.Fatal("expected conflicting retained ancestor identity to be rejected")
	}
}

func TestValidateJoinOrderFrontierExplainReportRejectsInvalidRetentionDecision(t *testing.T) {
	report := JoinOrderFrontierExplainReport{
		SchemaVersion: 1,
		CandidateDecisionLimit: joinOrderFrontierExplainCandidateDecisionLimit,
		RetentionEvents: 1,
		Decisions: []JoinOrderFrontierDecision{{
			SubsetRelationIndexes: []int{0, 0},
			CandidateCount: 4,
			FinalBudget: 2,
			CapacityTruncatedCandidates: 2,
		}},
	}
	relations := []JoinOrderRelation{{Name: "A"}, {Name: "B"}}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, nil); err == nil {
		t.Fatal("expected repeated relation index in retention decision to be rejected")
	}
}


func TestValidateJoinOrderFrontierExplainReportChecksAncestryIdentity(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("R%d", i), Rows: uint64(90+i*27), DistinctKeys: map[string]uint64{"k": uint64(9+i)}}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k"})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("expected valid report: %v", err)
	}

	parentMismatch := report
	parentMismatch.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	for i := range parentMismatch.CandidateDecisions {
		decision := &parentMismatch.CandidateDecisions[i]
		if len(decision.ParentAncestry) == 0 { continue }
		decision.ParentAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.ParentAncestry...)
		decision.ParentAncestry[len(decision.ParentAncestry)-1].EstimatedRows++
		if err := ValidateJoinOrderFrontierExplainReport(parentMismatch, relations, predicates); err == nil {
			t.Fatal("expected mismatched immediate-parent estimates to be rejected")
		}
		break
	}

	dominatorMismatch := report
	dominatorMismatch.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	foundPareto := false
	for i := range dominatorMismatch.CandidateDecisions {
		decision := &dominatorMismatch.CandidateDecisions[i]
		if decision.Reason != "pareto-dominated" || len(decision.DominatorAncestry) == 0 { continue }
		foundPareto = true
		decision.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
		decision.DominatorAncestry[len(decision.DominatorAncestry)-1].RelationIndex = len(relations) + 1
		if err := ValidateJoinOrderFrontierExplainReport(dominatorMismatch, relations, predicates); err == nil {
			t.Fatal("expected invalid dominator ancestry relation to be rejected")
		}
		break
	}
	if !foundPareto {
		t.Fatal("expected generated report to contain a Pareto rejection")
	}
}


func TestValidateJoinOrderFrontierExplainReportChecksSelectedLineage(t *testing.T) {
	relations := make([]JoinOrderRelation, 5)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("T%d", i), Rows: uint64(120+i*19), DistinctKeys: map[string]uint64{"k": uint64(11+i)}}
	}
	predicates := make([]JoinOrderPredicate, 0, 10)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k"})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("expected optimizer selected lineage to validate: %v", err)
	}

	badName := report
	badName.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	badName.SelectedLineage[0].RelationName = "not-the-relation"
	if err := ValidateJoinOrderFrontierExplainReport(badName, relations, predicates); err == nil {
		t.Fatal("expected selected lineage relation-name mismatch to be rejected")
	}

	badPrefix := report
	badPrefix.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	badPrefix.SelectedLineage[1].RelationOrder = append([]int(nil), report.SelectedLineage[1].RelationOrder...)
	badPrefix.SelectedLineage[1].RelationOrder[0] = len(relations) + 2
	if err := ValidateJoinOrderFrontierExplainReport(badPrefix, relations, predicates); err == nil {
		t.Fatal("expected selected lineage prefix mismatch to be rejected")
	}

	badPredicate := report
	badPredicate.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	badPredicate.SelectedLineage[1].PredicateIndexes = []int{len(predicates)}
	if err := ValidateJoinOrderFrontierExplainReport(badPredicate, relations, predicates); err == nil {
		t.Fatal("expected selected lineage predicate index to be rejected")
	}

	badLength := report
	badLength.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage[:len(report.SelectedLineage)-1]...)
	if err := ValidateJoinOrderFrontierExplainReport(badLength, relations, predicates); err == nil {
		t.Fatal("expected incomplete selected lineage to be rejected")
	}

	sharedSelectedState := report
	sharedSelectedState.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	foundSharedState := false
	for _, decision := range report.CandidateDecisions {
		for _, ancestry := range decision.ParentAncestry {
			for selectedIndex, selected := range report.SelectedLineage {
				if ancestry.Signature == "" || ancestry.Signature != selected.Signature ||
					ancestry.EstimatedRows != selected.EstimatedRows || ancestry.EstimatedWork != selected.EstimatedWork {
					continue
				}
				sharedSelectedState.SelectedLineage[selectedIndex].EstimatedRows++
				foundSharedState = true
				break
			}
			if foundSharedState { break }
		}
		if foundSharedState { break }
	}
	if !foundSharedState {
		t.Fatal("fixture did not expose a state shared by selected lineage and retained parent ancestry")
	}
	if err := ValidateJoinOrderFrontierExplainReport(sharedSelectedState, relations, predicates); err == nil {
		t.Fatal("expected selected-lineage cross-record identity conflict to be rejected")
	}
}


func TestValidateJoinOrderFrontierExplainReportChecksAggregateCounters(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("A%d", i),
			Rows: uint64(100 + i*23),
			DistinctKeys: map[string]uint64{"k": uint64(12 + i*3)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	// A positive frontier limit is required: at limit zero the adaptive
	// production budget never falls below the candidate population, so no
	// subset is ever capacity truncated.
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate: %v", err)
	}
	if report.CapacityLimitedEvents == 0 {
		t.Fatalf("fixture did not produce capacity-limited events: %+v", report)
	}
	if len(report.Decisions) == 0 {
		t.Fatal("fixture did not produce retention decisions")
	}

	badWorkSpread := report
	badWorkSpread.Decisions = append([]JoinOrderFrontierDecision(nil), report.Decisions...)
	badWorkSpread.Decisions[0].WorkSpread = 0
	if err := ValidateJoinOrderFrontierExplainReport(badWorkSpread, relations, predicates); err == nil {
		t.Fatal("expected retention event with impossible work spread to be rejected")
	}

	badLargestSpread := report
	badLargestSpread.LargestCandidateWorkSpread = 0
	if err := ValidateJoinOrderFrontierExplainReport(badLargestSpread, relations, predicates); err == nil {
		t.Fatal("expected global work spread below an event to be rejected")
	}

	badLargestGap := report
	badLargestGap.LargestRetentionBoundaryGap = 0
	if err := ValidateJoinOrderFrontierExplainReport(badLargestGap, relations, predicates); err == nil {
		t.Fatal("expected global boundary gap below an event to be rejected")
	}

	badZeroBudget := report
	badZeroBudget.Decisions = append([]JoinOrderFrontierDecision(nil), report.Decisions...)
	badZeroBudget.Decisions[0].FinalBudget = 0
	if err := ValidateJoinOrderFrontierExplainReport(badZeroBudget, relations, predicates); err == nil {
		t.Fatal("expected zero final budget in a truncation event to be rejected")
	}

	badCapacityCount := report
	badCapacityCount.CapacityLimitedEvents--
	if err := ValidateJoinOrderFrontierExplainReport(badCapacityCount, relations, predicates); err == nil {
		t.Fatal("expected inconsistent capacity-limited aggregate to be rejected")
	}

	badPeak := report
	badPeak.PeakCandidates = 0
	if err := ValidateJoinOrderFrontierExplainReport(badPeak, relations, predicates); err == nil {
		t.Fatal("expected peak count below a recorded event to be rejected")
	}

	var eventPareto, eventBefore, eventAfter int
	for _, decision := range report.Decisions {
		eventPareto += decision.ParetoPrunedCandidates
		eventBefore += decision.CandidateCount
		eventAfter += decision.CandidateCount - decision.CapacityTruncatedCandidates
	}
	if eventPareto > 0 {
		badParetoTotal := report
		badParetoTotal.ParetoPrunedCandidates = eventPareto - 1
		if err := ValidateJoinOrderFrontierExplainReport(badParetoTotal, relations, predicates); err == nil {
			t.Fatal("expected Pareto-pruned aggregate below event total to be rejected")
		}
	}
	if eventBefore > 0 {
		badBeforeTotal := report
		badBeforeTotal.CandidatesBeforeRetention = eventBefore - 1
		if err := ValidateJoinOrderFrontierExplainReport(badBeforeTotal, relations, predicates); err == nil {
			t.Fatal("expected pre-retention aggregate below event total to be rejected")
		}
	}
	if eventAfter > 0 {
		badAfterTotal := report
		badAfterTotal.CandidatesAfterRetention = eventAfter - 1
		if err := ValidateJoinOrderFrontierExplainReport(badAfterTotal, relations, predicates); err == nil {
			t.Fatal("expected post-retention aggregate below event total to be rejected")
		}
	}

	if len(report.Decisions) > 1 {
		duplicateSubset := report
		duplicateSubset.Decisions = append([]JoinOrderFrontierDecision(nil), report.Decisions...)
		duplicateSubset.Decisions[1].SubsetRelationIndexes =
			append([]int(nil), report.Decisions[0].SubsetRelationIndexes...)
		if err := ValidateJoinOrderFrontierExplainReport(duplicateSubset, relations, predicates); err == nil {
			t.Fatal("expected duplicate retention subset to be rejected")
		}
	}
}

func TestValidateJoinOrderFrontierExplainReportAcceptsNoRetentionEvents(t *testing.T) {
	report := JoinOrderFrontierExplainReport{
		SchemaVersion: 1,
		CandidateDecisionLimit: joinOrderFrontierExplainCandidateDecisionLimit,
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, nil, nil); err != nil {
		t.Fatalf("empty report with no retention events should validate: %v", err)
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsNonCanonicalSubsetOrder(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("R%d", i),
			Rows: uint64(100 + i*29),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i*3)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	// A positive frontier limit is required so the optimizer records at least
	// one capacity truncation to permute below.
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate: %v", err)
	}
	if len(report.Decisions) == 0 {
		t.Fatal("fixture did not produce retention decisions")
	}

	nonCanonical := report
	nonCanonical.Decisions = append([]JoinOrderFrontierDecision(nil), report.Decisions...)
	nonCanonical.Decisions[0].SubsetRelationIndexes = append([]int(nil), report.Decisions[0].SubsetRelationIndexes...)
	nonCanonical.Decisions[0].SubsetRelationIndexes[0], nonCanonical.Decisions[0].SubsetRelationIndexes[1] =
		nonCanonical.Decisions[0].SubsetRelationIndexes[1], nonCanonical.Decisions[0].SubsetRelationIndexes[0]
	if err := ValidateJoinOrderFrontierExplainReport(nonCanonical, relations, predicates); err == nil {
		t.Fatal("expected non-canonical subset relation order to be rejected")
	}
}

func TestValidateJoinOrderFrontierExplainReportRequiresZeroWorkAtRoot(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 10, DistinctKeys: map[string]uint64{"k": 5}},
		{Name: "B", Rows: 20, DistinctKeys: map[string]uint64{"k": 7}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate: %v", err)
	}

	badRootWork := report
	badRootWork.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
	badRootWork.SelectedLineage[0].EstimatedWork = 1
	if err := ValidateJoinOrderFrontierExplainReport(badRootWork, relations, predicates); err == nil {
		t.Fatal("expected non-zero root estimated work to be rejected")
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsReorderedDominatorPath(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("D%d", i),
			Rows: uint64(100 + i*31),
			DistinctKeys: map[string]uint64{"k": uint64(9 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate: %v", err)
	}

	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	found := false
	for index := range mutated.CandidateDecisions {
		decision := &mutated.CandidateDecisions[index]
		if decision.Reason != "pareto-dominated" || len(decision.DominatorAncestry) < 2 {
			continue
		}
		decision.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
		last := len(decision.DominatorAncestry) - 1
		decision.DominatorAncestry[last-1], decision.DominatorAncestry[last] =
			decision.DominatorAncestry[last], decision.DominatorAncestry[last-1]
		found = true
		break
	}
	if !found {
		t.Fatal("fixture did not produce a Pareto witness with at least two retained steps")
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected reordered Pareto dominator path to be rejected")
	}
}

func TestValidateJoinOrderFrontierExplainReportRejectsDuplicateDominatorSignature(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("S%d", i),
			Rows: uint64(110 + i*27),
			DistinctKeys: map[string]uint64{"k": uint64(8 + i*3)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	found := false
	for index := range mutated.CandidateDecisions {
		decision := &mutated.CandidateDecisions[index]
		if decision.Reason != "pareto-dominated" || len(decision.DominatorAncestry) < 2 {
			continue
		}
		decision.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
		decision.DominatorAncestry[0].Signature = decision.DominatorAncestry[1].Signature
		found = true
		break
	}
	if !found {
		t.Fatal("fixture did not produce a Pareto witness with at least two retained steps")
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected duplicate Pareto dominator signature to be rejected")
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsDecreasingLineageWork(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("W%d", i),
			Rows: uint64(130 + i*23),
			DistinctKeys: map[string]uint64{"k": uint64(7 + i*4)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate: %v", err)
	}

	t.Run("selected lineage", func(t *testing.T) {
		mutated := report
		mutated.SelectedLineage = append([]JoinOrderFrontierLineageStep(nil), report.SelectedLineage...)
		if len(mutated.SelectedLineage) < 3 {
			t.Fatal("fixture requires at least three selected lineage steps")
		}
		mutated.SelectedLineage[2].EstimatedWork = 0
		if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
			t.Fatal("expected decreasing selected-lineage work to be rejected")
		}
	})

	t.Run("parent ancestry", func(t *testing.T) {
		mutated := report
		mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
		found := false
		for index := range mutated.CandidateDecisions {
			decision := &mutated.CandidateDecisions[index]
			if len(decision.ParentAncestry) < 2 {
				continue
			}
			decision.ParentAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.ParentAncestry...)
			decision.ParentAncestry[0].EstimatedWork = decision.ParentAncestry[1].EstimatedWork + 1
			found = true
			break
		}
		if !found {
			t.Fatal("fixture did not produce a parent ancestry with two steps")
		}
		if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
			t.Fatal("expected decreasing parent-ancestry work to be rejected")
		}
	})

	t.Run("dominator ancestry", func(t *testing.T) {
		mutated := report
		mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
		found := false
		for index := range mutated.CandidateDecisions {
			decision := &mutated.CandidateDecisions[index]
			if decision.Reason != "pareto-dominated" || len(decision.DominatorAncestry) < 2 {
				continue
			}
			decision.DominatorAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.DominatorAncestry...)
			decision.DominatorAncestry[0].EstimatedWork = decision.DominatorAncestry[1].EstimatedWork + 1
			found = true
			break
		}
		if !found {
			t.Fatal("fixture did not produce a Pareto dominator ancestry with two steps")
		}
		if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
			t.Fatal("expected decreasing dominator-ancestry work to be rejected")
		}
	})
}


// BenchmarkValidateJoinOrderFrontierExplainReport measures validation cost
// with a bounded Explain report containing candidate and ancestry identities.
func BenchmarkValidateJoinOrderFrontierExplainReport(b *testing.B) {
	relations := make([]JoinOrderRelation, 8)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("B%d", i),
			Rows: uint64(100 + i*29),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 28)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		b.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		b.Fatalf("benchmark fixture report is invalid: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
			b.Fatal(err)
		}
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsPrematureOmission(t *testing.T) {
	relations := make([]JoinOrderRelation, 3)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("O%d", i),
			Rows:         uint64(90 + i*31),
			DistinctKeys: map[string]uint64{"k": uint64(9 + i*3)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 3)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}

	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateDecisions) >= report.CandidateDecisionLimit {
		t.Fatalf("fixture unexpectedly reached candidate decision limit: %d", len(report.CandidateDecisions))
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate before mutation: %v", err)
	}

	mutated := report
	mutated.OmittedCandidateDecisions = 1
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected premature candidate-decision omission to be rejected")
	}
}

func TestJoinOrderFrontierExplainReportJSONRoundTrip(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("J%d", i),
			Rows:         uint64(120 + i*23),
			DistinctKeys: map[string]uint64{"k": uint64(12 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}

	plan, original, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(original, relations, predicates); err != nil {
		t.Fatalf("optimizer report is invalid before serialization: %v", err)
	}

	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal Explain report: %v", err)
	}
	var decoded JoinOrderFrontierExplainReport
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal Explain report: %v", err)
	}
	if !reflect.DeepEqual(original, decoded) {
		t.Fatal("Explain report changed across JSON round trip")
	}
	if err := ValidateJoinOrderFrontierExplainReport(decoded, relations, predicates); err != nil {
		t.Fatalf("JSON round-tripped Explain report is invalid: %v", err)
	}

	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan, baseline) {
		t.Fatalf("Explain instrumentation changed selected plan: got %+v want %+v", plan, baseline)
	}
}

func TestJoinOrderFrontierExplainReportJSONRejectsTamperedLineage(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}},
		{Name: "B", Rows: 200, DistinctKeys: map[string]uint64{"k": 20}},
		{Name: "C", Rows: 300, DistinctKeys: map[string]uint64{"k": 30}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	var lineage []map[string]json.RawMessage
	if err := json.Unmarshal(payload["selectedLineage"], &lineage); err != nil {
		t.Fatal(err)
	}
	if len(lineage) == 0 {
		t.Fatal("optimizer returned an empty selected lineage")
	}
	lineage[0]["relationName"] = json.RawMessage(`"tampered"`)
	payload["selectedLineage"], err = json.Marshal(lineage)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var mutated JoinOrderFrontierExplainReport
	if err := json.Unmarshal(encoded, &mutated); err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected JSON-tampered selected lineage to be rejected")
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsNegativeOmissionCount(t *testing.T) {
	relations := make([]JoinOrderRelation, 5)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("N%d", i),
			Rows:         uint64(80 + i*19),
			DistinctKeys: map[string]uint64{"k": uint64(6 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 10)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}

	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate before mutation: %v", err)
	}

	mutated := report
	mutated.OmittedCandidateDecisions = -1
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected negative omitted-candidate count to be rejected")
	}
}

// BenchmarkOptimizeInnerJoinOrderWithFrontierExplain measures the complete
// optimizer plus bounded Explain-report construction at increasing problem
// sizes, including allocation counts.
func BenchmarkOptimizeInnerJoinOrderWithFrontierExplain(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10} {
		b.Run(fmt.Sprintf("relations_%d", relationCount), func(b *testing.B) {
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name:         fmt.Sprintf("O%d", i),
					Rows:         uint64(150 + i*37),
					DistinctKeys: map[string]uint64{"k": uint64(11 + i*3)},
				}
			}
			predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
			for left := range relations {
				for right := left + 1; right < len(relations); right++ {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
					})
				}
			}
			// Validate each fixture before timing the complete public API call.
			if _, _, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestValidateJoinOrderFrontierExplainReportRejectsAggregateCounterOverflow(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("X%d", i),
			Rows:         uint64(100 + i*17),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	// A positive frontier limit is required so at least two distinct subsets
	// are capacity truncated and can then be overflowed below.
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Decisions) < 2 {
		t.Fatalf("fixture needs at least two retention decisions, got %d", len(report.Decisions))
	}
	mutated := report
	mutated.Decisions = append([]JoinOrderFrontierDecision(nil), report.Decisions...)
	maxInt := int(^uint(0) >> 1)
	for index := 0; index < 2; index++ {
		decision := &mutated.Decisions[index]
		decision.CandidateCount = maxInt
		decision.ParetoPrunedCandidates = maxInt
		decision.BaselineBudget = 1
		decision.FinalBudget = 1
		decision.CapacityTruncatedCandidates = maxInt - 1
		decision.WorkSpread = 0
		decision.BaselineBoundaryGap = 0
		decision.FinalBoundaryGap = 0
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected aggregate counter overflow to be rejected")
	}
}

func TestValidateJoinOrderFrontierExplainReportRejectsNegativeAncestryOmissionCounts(t *testing.T) {
	relations := make([]JoinOrderRelation, 5)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("N%d", i),
			Rows:         uint64(100 + i*31),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 10)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateDecisions) == 0 {
		t.Fatal("fixture produced no candidate decisions")
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report is invalid: %v", err)
	}
	for _, field := range []string{"parent", "dominator"} {
		t.Run(field, func(t *testing.T) {
			mutated := report
			mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
			decision := &mutated.CandidateDecisions[0]
			if field == "parent" {
				decision.OmittedParentAncestrySteps = -1
			} else {
				decision.OmittedDominatorAncestrySteps = -1
			}
			if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
				t.Fatalf("expected negative %s ancestry omission count to be rejected", field)
			}
		})
	}
}

func TestJoinOrderFrontierExplainReportBoundsDeepCandidateAncestry(t *testing.T) {
	const relationCount = 10
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("D%d", i),
			Rows:         uint64(90 + i*29),
			DistinctKeys: map[string]uint64{"k": uint64(9 + i*3)},
		}
	}
	// A chain topology is required: complete graphs prune so aggressively that
	// no candidate ever reaches the ancestry depth limit. Chains keep long
	// partial orders alive, so both ancestries must be truncated.
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for left := 0; left+1 < len(relations); left++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: left + 1, LeftKey: "k", RightKey: "k",
		})
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("deep optimizer report is invalid: %v", err)
	}
	parentTruncated, dominatorTruncated := false, false
	for _, decision := range report.CandidateDecisions {
		if len(decision.ParentRelationOrder) > joinOrderFrontierExplainAncestryDepthLimit {
			parentTruncated = true
			want := len(decision.ParentRelationOrder) - joinOrderFrontierExplainAncestryDepthLimit
			if decision.OmittedParentAncestrySteps != want || len(decision.ParentAncestry) != joinOrderFrontierExplainAncestryDepthLimit {
				t.Fatalf("parent ancestry truncation mismatch: omitted=%d retained=%d want omitted=%d retained=%d",
					decision.OmittedParentAncestrySteps, len(decision.ParentAncestry), want, joinOrderFrontierExplainAncestryDepthLimit)
			}
		}
		if len(decision.RelationOrder) > joinOrderFrontierExplainAncestryDepthLimit && len(decision.DominatorAncestry) > 0 {
			dominatorTruncated = true
			want := len(decision.RelationOrder) - joinOrderFrontierExplainAncestryDepthLimit
			if decision.OmittedDominatorAncestrySteps != want || len(decision.DominatorAncestry) != joinOrderFrontierExplainAncestryDepthLimit {
				t.Fatalf("dominator ancestry truncation mismatch: omitted=%d retained=%d want omitted=%d retained=%d",
					decision.OmittedDominatorAncestrySteps, len(decision.DominatorAncestry), want, joinOrderFrontierExplainAncestryDepthLimit)
			}
		}
	}
	if !parentTruncated {
		t.Fatal("fixture did not produce a parent ancestry deeper than the retention limit")
	}
	if !dominatorTruncated {
		t.Fatal("fixture did not produce a dominator ancestry deeper than the retention limit")
	}
}


func TestValidateJoinOrderFrontierExplainReportRejectsCrossRecordSignatureCollision(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("C%d", i),
			Rows:         uint64(95 + i*23),
			DistinctKeys: map[string]uint64{"k": uint64(8 + i*3)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	_, report, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
		t.Fatalf("optimizer report should validate before mutation: %v", err)
	}

	mutated := report
	mutated.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), report.CandidateDecisions...)
	mutatedCandidate := false
	for i := range mutated.CandidateDecisions {
		decision := &mutated.CandidateDecisions[i]
		if len(decision.ParentAncestry) == 0 {
			continue
		}
		for j := range mutated.CandidateDecisions {
			if i == j {
				continue
			}
			other := &mutated.CandidateDecisions[j]
			if decision.ParentSignature == other.Signature ||
				(decision.ParentEstimatedRows == other.EstimatedRows &&
					decision.ParentEstimatedWork == other.EstimatedWork &&
					equalJoinOrderRelationIndexes(decision.ParentRelationOrder, other.RelationOrder)) {
				continue
			}
			decision.ParentSignature = other.Signature
			decision.ParentAncestry = append([]JoinOrderFrontierCandidateAncestryStep(nil), decision.ParentAncestry...)
			last := len(decision.ParentAncestry) - 1
			decision.ParentAncestry[last].Signature = other.Signature
			mutatedCandidate = true
			break
		}
		if mutatedCandidate {
			break
		}
	}
	if !mutatedCandidate {
		t.Fatal("fixture did not provide distinct parent and candidate identities")
	}
	if err := ValidateJoinOrderFrontierExplainReport(mutated, relations, predicates); err == nil {
		t.Fatal("expected cross-record signature collision with conflicting state identity to be rejected")
	}
}
