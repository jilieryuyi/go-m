package runtime

import (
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
