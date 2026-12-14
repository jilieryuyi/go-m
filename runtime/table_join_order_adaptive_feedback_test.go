package runtime

import (
	"testing"
	"time"
)

// joinOrderFeedbackForAllOrders builds stage feedback for every candidate
// order of a small Join graph. A Join stage fingerprint is order-sensitive, so
// a fixture that fingerprints only one order also leaves the alternative order
// unaffected; the optimizer then satisfies its cost search with the
// un-fingerprinted order and never applies any feedback. Tests that intend to
// observe feedback consumption must cover every legal order.
func joinOrderFeedbackForAllOrders(
	t *testing.T,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	orders [][]int,
	observedRows uint64,
	weightPercent uint64,
	sampleCount int,
	observedAt time.Time,
) []JoinOrderStageFeedback {
	t.Helper()
	feedback := make([]JoinOrderStageFeedback, 0, len(orders))
	for _, order := range orders {
		fingerprints, err := joinOrderStageFingerprints(relations, predicates, order)
		if err != nil { t.Fatal(err) }
		for _, fingerprint := range fingerprints {
			feedback = append(feedback, JoinOrderStageFeedback{
				StageFingerprint: fingerprint,
				SampleCount: sampleCount,
				ObservedRows: observedRows,
				WeightPercent: weightPercent,
				ObservedAt: observedAt,
			})
		}
	}
	return feedback
}

// joinOrderStageAccuracyForFeedback derives one accuracy entry per stage
// fingerprint so coverage stays aligned with the feedback set.
func joinOrderStageAccuracyForFeedback(feedback []JoinOrderStageFeedback, accuracy JoinOrderStageAccuracy) map[string]JoinOrderStageAccuracy {
	byStage := make(map[string]JoinOrderStageAccuracy, len(feedback))
	for _, item := range feedback { byStage[item.StageFingerprint] = accuracy }
	return byStage
}

// joinOrderFeedbackForEveryOrderPermutation fingerprints every legal order
// prefix of a small Join graph. Stage fingerprints are order-sensitive, so a
// fixture that only covers the baseline order leaves every alternative order
// un-adapted and the optimizer can silently satisfy its cost search without
// consuming any feedback. observedRows is indexed by stage, and illegal
// prefixes are skipped by the fingerprint helper itself.
func joinOrderFeedbackForEveryOrderPermutation(
	t *testing.T,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	observedRows []uint64,
	weightPercent uint64,
	sampleCount int,
	observedAt time.Time,
) []JoinOrderStageFeedback {
	t.Helper()
	seen := make(map[string]bool)
	feedback := make([]JoinOrderStageFeedback, 0, len(observedRows)*6)
	for _, order := range joinOrderConnectedOrders(relations, predicates) {
		fingerprints, err := joinOrderStageFingerprints(relations, predicates, order)
		if err != nil { continue }
		for stage, fingerprint := range fingerprints {
			if seen[fingerprint] || stage >= len(observedRows) { continue }
			seen[fingerprint] = true
			feedback = append(feedback, JoinOrderStageFeedback{
				StageFingerprint: fingerprint,
				SampleCount: sampleCount,
				ObservedRows: observedRows[stage],
				WeightPercent: weightPercent,
				ObservedAt: observedAt,
			})
		}
	}
	return feedback
}

// observeJoinOrderEveryLegalOrder records accuracy evidence for every legal
// order of a small Join graph. Accuracy is keyed by stage fingerprint, so a
// tracker fed only the baseline order leaves the alternative orders without
// evidence; the adaptive gate then drops their feedback and the cost search
// can avoid consuming feedback at all.
func observeJoinOrderEveryLegalOrder(
	t *testing.T,
	tracker *JoinOrderAccuracyTracker,
	planID string,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	baseline JoinOrderPlan,
	estimatedRows []uint64,
	actualRows []uint64,
) {
	t.Helper()
	for _, order := range joinOrderConnectedOrders(relations, predicates) {
		if _, err := joinOrderStageFingerprints(relations, predicates, order); err != nil { continue }
		observed := baseline
		observed.RelationOrder = append([]int(nil), order...)
		observed.EstimatedRowsAfterStep = append([]uint64(nil), estimatedRows...)
		feedback, err := NewJoinExecutionFeedbackForExecution(
			planID, joinOrderOrderKey(order), append([]uint64(nil), actualRows...),
		)
		if err != nil { t.Fatal(err) }
		if err := tracker.Observe(planID, relations, predicates, observed, feedback); err != nil { t.Fatal(err) }
	}
}

// joinOrderConnectedOrders enumerates the orders whose every Join prefix is
// joined by at least one predicate, which is exactly the set a cost search can
// select for a connected Join graph.
func joinOrderConnectedOrders(relations []JoinOrderRelation, predicates []JoinOrderPredicate) [][]int {
	var orders [][]int
	var visit func(prefix []int, remaining []int)
	visit = func(prefix []int, remaining []int) {
		if len(remaining) == 0 {
			orders = append(orders, append([]int(nil), prefix...))
			return
		}
		for i, next := range remaining {
			candidate := append(append([]int(nil), prefix...), next)
			if len(candidate) >= 2 {
				if _, err := joinOrderStageFingerprints(relations, predicates, candidate); err != nil { continue }
			}
			visit(
				candidate,
				append(append([]int(nil), remaining[:i]...), remaining[i+1:]...),
			)
		}
	}
	all := make([]int, len(relations))
	for i := range all { all[i] = i }
	visit(nil, all)
	return orders
}

func joinOrderOrderKey(order []int) string {
	key := make([]byte, 0, len(order)*2)
	for _, index := range order { key = append(key, byte('0'+index)) }
	return string(key)
}

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackRequiresAccuracyEvidence(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	feedback:=joinOrderFeedbackForAllOrders(t,relations,predicates,[][]int{{0,1},{1,0}},1000,100,8,now)
	fresh:=JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour}
	// This fixture isolates the accuracy gate. A strict work-regression bound
	// would reject the same feedback for an unrelated reason, because observed
	// rows above the baseline estimate necessarily raise estimated work.
	policy:=JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples:3,MaxMeanAbsoluteErrorPercent:100,MaxEstimatedWorkRegressionPercent:10000}
	got,err:=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,nil,fresh,policy);if err!=nil{t.Fatal(err)}
	if got.FeedbackApplied{t.Fatal("feedback without historical accuracy evidence must not be applied")}
	accuracy:=joinOrderStageAccuracyForFeedback(feedback,JoinOrderStageAccuracy{SampleCount:5,MeanAbsoluteErrorPercent:10})
	got,err=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,accuracy,fresh,policy);if err!=nil{t.Fatal(err)}
	if !got.FeedbackApplied{t.Fatal("accurate historical stage evidence should permit feedback")}
}

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackRejectsWorkRegression(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	feedback:=joinOrderFeedbackForAllOrders(t,relations,predicates,[][]int{{0,1},{1,0}},1000,100,5,now)
	accuracy:=joinOrderStageAccuracyForFeedback(feedback,JoinOrderStageAccuracy{SampleCount:5,MeanAbsoluteErrorPercent:0})
	baseline,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	got,err:=OptimizeInnerJoinOrderWithAdaptiveFeedback(relations,predicates,feedback,accuracy,
		JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples:3,MaxMeanAbsoluteErrorPercent:100,MaxEstimatedWorkRegressionPercent:0})
	if err!=nil{t.Fatal(err)}
	if got.FeedbackApplied{t.Fatal("regressed feedback plan must fall back to baseline")}
	if got.EstimatedWork!=baseline.EstimatedWork{t.Fatalf("fallback work=%d baseline=%d",got.EstimatedWork,baseline.EstimatedWork)}
	if got.FeedbackRejectedReason==""{t.Fatal("fallback should explain why feedback was rejected")}
}

func TestOptimizeInnerJoinOrderWithAdaptiveFeedbackDecaysByHistoricalError(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}}}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	feedback:=joinOrderFeedbackForAllOrders(t,relations,predicates,[][]int{{0,1},{1,0}},1000,100,4,now)
	accuracy:=joinOrderStageAccuracyForFeedback(feedback,JoinOrderStageAccuracy{SampleCount:4,MeanAbsoluteErrorPercent:50})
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
