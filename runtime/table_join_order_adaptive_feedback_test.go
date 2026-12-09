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


// TestJoinOrderAdaptiveConfidenceWeightCombinesIndependentGates checks that
// independent quality dimensions only reduce feedback influence. It also
// locks down integer-floor behavior so small confidence values cannot be
// rounded upward into stronger optimizer feedback.
func TestJoinOrderAdaptiveConfidenceWeightCombinesIndependentGates(t *testing.T) {
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples: 3,
		MaxMeanAbsoluteErrorPercent: 100,
		MaxP95AbsoluteErrorPercent: 100,
		MaxMaximumAbsoluteErrorPercent: 100,
		TargetAccuracySamples: 10,
	}
	base := uint64(100)
	tests := []struct {
		name string
		accuracy JoinOrderStageAccuracy
		want uint64
	}{
		{
			name: "all factors combined with floor",
			accuracy: JoinOrderStageAccuracy{
				SampleCount: 5,
				MeanAbsoluteErrorPercent: 20,
				P95AbsoluteErrorPercent: 40,
				MaxAbsoluteErrorPercent: 60,
			},
			want: 9, // 100 * .8 * .6 * .4 * .5 = 9.6, rounded down.
		},
		{
			name: "minimum sample threshold is exclusive",
			accuracy: JoinOrderStageAccuracy{SampleCount: 2},
			want: 0,
		},
		{
			name: "mean error threshold rejects",
			accuracy: JoinOrderStageAccuracy{
				SampleCount: 10, MeanAbsoluteErrorPercent: 100,
			},
			want: 0,
		},
		{
			name: "p95 threshold rejects",
			accuracy: JoinOrderStageAccuracy{
				SampleCount: 10, P95AbsoluteErrorPercent: 100,
			},
			want: 0,
		},
		{
			name: "maximum error threshold rejects",
			accuracy: JoinOrderStageAccuracy{
				SampleCount: 10, MaxAbsoluteErrorPercent: 100,
			},
			want: 0,
		},
		{
			name: "zero error and complete coverage preserve base",
			accuracy: JoinOrderStageAccuracy{SampleCount: 10},
			want: 100,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := joinOrderAdaptiveConfidenceWeight(base, test.accuracy, policy)
			if got != test.want {
				t.Fatalf("confidence weight = %d, want %d", got, test.want)
			}
			if got > base {
				t.Fatalf("confidence weight %d exceeds base weight %d", got, base)
			}
		})
	}
}

// TestJoinOrderAdaptiveConfidenceWeightIsMonotone verifies that worsening any
// single configured accuracy dimension cannot increase the feedback weight.
func TestJoinOrderAdaptiveConfidenceWeightIsMonotone(t *testing.T) {
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples: 1,
		MaxMeanAbsoluteErrorPercent: 100,
		MaxP95AbsoluteErrorPercent: 100,
		MaxMaximumAbsoluteErrorPercent: 100,
		TargetAccuracySamples: 20,
	}
	base := uint64(100)
	for mean := uint64(0); mean <= 100; mean += 5 {
		previous := uint64(^uint64(0))
		for p95 := uint64(0); p95 <= 100; p95 += 5 {
			weight := joinOrderAdaptiveConfidenceWeight(base, JoinOrderStageAccuracy{
				SampleCount: 20,
				MeanAbsoluteErrorPercent: mean,
				P95AbsoluteErrorPercent: p95,
				MaxAbsoluteErrorPercent: 0,
			}, policy)
			if weight > previous {
				t.Fatalf("weight increased as p95 error worsened: mean=%d p95=%d weight=%d previous=%d",
					mean, p95, weight, previous)
			}
			previous = weight
		}
	}
	for samples := 1; samples <= 20; samples++ {
		weight := joinOrderAdaptiveConfidenceWeight(base, JoinOrderStageAccuracy{
			SampleCount: samples,
		}, policy)
		if samples > 1 {
			previous := joinOrderAdaptiveConfidenceWeight(base, JoinOrderStageAccuracy{
				SampleCount: samples - 1,
			}, policy)
			if weight < previous {
				t.Fatalf("weight decreased as sample coverage improved: samples=%d weight=%d previous=%d",
					samples, weight, previous)
			}
		}
	}
}
