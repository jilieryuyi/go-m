package runtime

import (
	"reflect"
	"testing"
)

func TestJoinOrderStageFingerprintScopesRelationPrefixAndPredicates(t *testing.T) {
	relations := []JoinOrderRelation{{Name:"A"},{Name:"B"},{Name:"C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation:0,RightRelation:1,LeftKey:"a_id",RightKey:"b_id"},
		{LeftRelation:1,RightRelation:2,LeftKey:"b_key",RightKey:"c_key"},
	}
	ab, err := joinOrderStageFingerprint(relations,predicates,[]int{0,1})
	if err != nil { t.Fatal(err) }
	ba, err := joinOrderStageFingerprint(relations,predicates,[]int{1,0})
	if err != nil { t.Fatal(err) }
	abc, err := joinOrderStageFingerprint(relations,predicates,[]int{0,1,2})
	if err != nil { t.Fatal(err) }
	if ab == ba || ab == abc { t.Fatal("distinct prefixes produced the same stage fingerprint") }
	changed := append([]JoinOrderPredicate(nil), predicates...)
	changed[0].LeftKey = "other"
	other, err := joinOrderStageFingerprint(relations,changed,[]int{0,1})
	if err != nil { t.Fatal(err) }
	if ab == other { t.Fatal("predicate change did not change stage fingerprint") }
}

func TestOptimizeInnerJoinOrderWithExecutionFeedbackChangesMatchingDPTransition(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a_id":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b_id":10}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a_id",RightKey:"b_id"}}
	baseline, err := OptimizeInnerJoinOrder(relations,predicates)
	if err != nil { t.Fatal(err) }
	fingerprint, err := joinOrderStageFingerprint(relations,predicates,baseline.RelationOrder)
	if err != nil { t.Fatal(err) }
	adjusted, err := OptimizeInnerJoinOrderWithExecutionFeedback(relations,predicates,[]JoinOrderStageFeedback{{
		StageFingerprint:fingerprint,SampleCount:5,ObservedRows:1000,WeightPercent:100,
	}})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(adjusted.RelationOrder,baseline.RelationOrder) { t.Fatalf("two-relation order changed: %v vs %v",adjusted.RelationOrder,baseline.RelationOrder) }
	if adjusted.EstimatedRowsAfterStep[0] != 1000 { t.Fatalf("feedback rows=%v, want [1000]",adjusted.EstimatedRowsAfterStep) }
	if adjusted.EstimatedWork <= baseline.EstimatedWork { t.Fatalf("feedback did not affect DP cost: baseline=%d adjusted=%d",baseline.EstimatedWork,adjusted.EstimatedWork) }
	if !adjusted.UsedHeuristic { t.Fatal("feedback-adjusted plan should disclose heuristic input") }
}

func TestOptimizeInnerJoinOrderIgnoresFeedbackForDifferentPrefix(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a_id":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b_id":10}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a_id",RightKey:"b_id"}}
	baseline, err := OptimizeInnerJoinOrder(relations,predicates)
	if err != nil { t.Fatal(err) }
	otherFingerprint, err := joinOrderStageFingerprint(relations,predicates,[]int{1,0})
	if err != nil { t.Fatal(err) }
	got, err := OptimizeInnerJoinOrderWithExecutionFeedback(relations,predicates,[]JoinOrderStageFeedback{{
		StageFingerprint:otherFingerprint,SampleCount:4,ObservedRows:999,WeightPercent:100,
	}})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.EstimatedRowsAfterStep,baseline.EstimatedRowsAfterStep) || got.EstimatedWork != baseline.EstimatedWork {
		t.Fatalf("unmatched feedback changed plan estimate/cost: baseline=%+v got=%+v",baseline,got)
	}
}

func TestOptimizeInnerJoinOrderWithExecutionFeedbackRejectsInvalidEvidence(t *testing.T) {
	relations := []JoinOrderRelation{{Name:"A",Rows:1,DistinctKeys:map[string]uint64{"a":1}},{Name:"B",Rows:1,DistinctKeys:map[string]uint64{"b":1}}}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	tests := []struct{name string; feedback []JoinOrderStageFeedback}{
		{"empty fingerprint",[]JoinOrderStageFeedback{{SampleCount:1}}},
		{"zero samples",[]JoinOrderStageFeedback{{StageFingerprint:"x",SampleCount:0}}},
		{"weight above 100",[]JoinOrderStageFeedback{{StageFingerprint:"x",SampleCount:1,WeightPercent:101}}},
		{"duplicate fingerprint",[]JoinOrderStageFeedback{{StageFingerprint:"x",SampleCount:1},{StageFingerprint:"x",SampleCount:2}}},
	}
	for _, test := range tests { t.Run(test.name,func(t *testing.T){
		if _,err:=OptimizeInnerJoinOrderWithExecutionFeedback(relations,predicates,test.feedback);err==nil{t.Fatal("expected invalid feedback error")}
	})}
}

func TestJoinOrderStageFeedbackFromCalibrationRequiresMatchingPlanAndAcceptedSamples(t *testing.T) {
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	plan,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	calibration:=JoinExecutionCalibration{PlanID:"plan-id",SampleCount:3,ExecutionIDs:[]string{"e1","e2","e3"},MedianRowsAfterStep:[]uint64{30},MinRowsAfterStep:[]uint64{28},MaxRowsAfterStep:[]uint64{32}}
	policy:=JoinExecutionCalibrationPolicy{MinSamples:2,MaxRelativeSpreadPercent:20}
	app:=JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent:60,WeightSampleCap:3}
	feedback,assessment,err:=JoinOrderStageFeedbackFromCalibration("plan-id",relations,predicates,plan,calibration,policy,app)
	if err!=nil{t.Fatal(err)}
	if !assessment.Accepted||len(feedback)!=1||feedback[0].ObservedRows!=30||feedback[0].WeightPercent!=60{t.Fatalf("unexpected stage feedback: %+v %+v",feedback,assessment)}
	if _,_,err:=JoinOrderStageFeedbackFromCalibration("wrong-plan",relations,predicates,plan,calibration,policy,app);err==nil{t.Fatal("expected plan identity mismatch")}
	calibration.SampleCount=1;calibration.ExecutionIDs=calibration.ExecutionIDs[:1]
	feedback,assessment,err=JoinOrderStageFeedbackFromCalibration("plan-id",relations,predicates,plan,calibration,policy,app)
	if err!=nil{t.Fatal(err)}
	if assessment.Accepted||len(feedback)!=0{t.Fatalf("rejected calibration produced stage feedback: %+v",feedback)}
}
