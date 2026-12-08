package runtime

import (
	"testing"
	"time"
)

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackRequiresAccuracyEvidence(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	baseline,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	fp,err:=joinOrderStageFingerprint(relations,predicates,baseline.RelationOrder);if err!=nil{t.Fatal(err)}
	feedback:=[]JoinOrderStageFeedback{{StageFingerprint:fp,SampleCount:8,ObservedRows:1000,WeightPercent:100,ObservedAt:now}}
	fresh:=JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour}
	policy:=JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples:3,MaxMeanAbsoluteErrorPercent:100,MaxEstimatedWorkRegressionPercent:0}
	got,err:=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,nil,fresh,policy);if err!=nil{t.Fatal(err)}
	if got.UsedHeuristic{t.Fatal("feedback without historical accuracy evidence must not be applied")}
	accuracy:=map[string]JoinOrderStageAccuracy{fp:{SampleCount:5,MeanAbsoluteErrorPercent:10}}
	got,err=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,accuracy,fresh,policy);if err!=nil{t.Fatal(err)}
	if !got.UsedHeuristic{t.Fatal("accurate historical stage evidence should permit feedback")}
}

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackRejectsWorkRegression(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	baseline,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	fp,err:=joinOrderStageFingerprint(relations,predicates,baseline.RelationOrder);if err!=nil{t.Fatal(err)}
	feedback:=[]JoinOrderStageFeedback{{StageFingerprint:fp,SampleCount:5,ObservedRows:1000,WeightPercent:100,ObservedAt:now}}
	accuracy:=map[string]JoinOrderStageAccuracy{fp:{SampleCount:5,MeanAbsoluteErrorPercent:0}}
	got,err:=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,accuracy,
		JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples:3,MaxMeanAbsoluteErrorPercent:100,MaxEstimatedWorkRegressionPercent:0})
	if err!=nil{t.Fatal(err)}
	if got.UsedHeuristic{t.Fatal("regressed feedback plan must fall back to baseline")}
	if got.EstimatedWork!=baseline.EstimatedWork{t.Fatalf("fallback work=%d baseline=%d",got.EstimatedWork,baseline.EstimatedWork)}
	if got.FeedbackRejectedReason==""{t.Fatal("fallback should explain why feedback was rejected")}
}

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackDecaysByHistoricalError(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}}}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	baseline,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	fp,err:=joinOrderStageFingerprint(relations,predicates,baseline.RelationOrder);if err!=nil{t.Fatal(err)}
	feedback:=[]JoinOrderStageFeedback{{StageFingerprint:fp,SampleCount:4,ObservedRows:1000,WeightPercent:100,ObservedAt:now}}
	accuracy:=map[string]JoinOrderStageAccuracy{fp:{SampleCount:4,MeanAbsoluteErrorPercent:50}}
	got,err:=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,accuracy,
		JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples:2,MaxMeanAbsoluteErrorPercent:100,MaxEstimatedWorkRegressionPercent:10000})
	if err!=nil{t.Fatal(err)}
	if got.EstimatedRowsAfterStep[0] != 505{t.Fatalf("50%% historical error factor should halve weight: rows=%d",got.EstimatedRowsAfterStep[0])}
}
