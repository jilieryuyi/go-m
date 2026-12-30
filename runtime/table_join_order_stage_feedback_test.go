package runtime

import (
	"reflect"
	"strconv"
	"testing"
	"time"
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
	// Feedback that raises the estimate makes the un-fingerprinted order
	// cheaper, so the optimizer would switch orders instead of exercising the
	// matching transition. Cover both legal orders to keep the plan shape.
	feedback := joinOrderFeedbackForAllOrders(t,relations,predicates,[][]int{{0,1},{1,0}},1000,100,5,time.Time{})
	adjusted, err := OptimizeInnerJoinOrderWithExecutionFeedback(relations,predicates,feedback)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(adjusted.RelationOrder,baseline.RelationOrder) { t.Fatalf("two-relation order changed: %v vs %v",adjusted.RelationOrder,baseline.RelationOrder) }
	if adjusted.EstimatedRowsAfterStep[0] != 1000 { t.Fatalf("feedback rows=%v, want [1000]",adjusted.EstimatedRowsAfterStep) }
	if adjusted.EstimatedWork <= baseline.EstimatedWork { t.Fatalf("feedback did not affect DP cost: baseline=%d adjusted=%d",baseline.EstimatedWork,adjusted.EstimatedWork) }
	if !adjusted.FeedbackApplied { t.Fatal("feedback-adjusted plan should disclose consumed execution feedback") }
	if len(adjusted.CardinalityEvidenceAfterStep) != 1 ||
		adjusted.CardinalityEvidenceAfterStep[0] != JoinCardinalityEvidenceFeedbackAdjusted {
		t.Fatalf("feedback evidence lineage=%v, want [feedback-adjusted]", adjusted.CardinalityEvidenceAfterStep)
	}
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
	oldest:=time.Date(2026,12,7,12,0,0,0,time.UTC)
	calibration:=JoinExecutionCalibration{PlanID:"plan-id",SampleCount:3,ExecutionIDs:[]string{"e1","e2","e3"},MedianRowsAfterStep:[]uint64{30},MinRowsAfterStep:[]uint64{28},MaxRowsAfterStep:[]uint64{32},TimestampedSampleCount:3,OldestObservedAt:oldest,LatestObservedAt:oldest.Add(2*time.Minute)}
	policy:=JoinExecutionCalibrationPolicy{MinSamples:2,MaxRelativeSpreadPercent:20}
	app:=JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent:60,WeightSampleCap:3}
	feedback,assessment,err:=JoinOrderStageFeedbackFromCalibration("plan-id",relations,predicates,plan,calibration,policy,app)
	if err!=nil{t.Fatal(err)}
	if !assessment.Accepted||len(feedback)!=1||feedback[0].ObservedRows!=30||feedback[0].WeightPercent!=60{t.Fatalf("unexpected stage feedback: %+v %+v",feedback,assessment)}
	if !feedback[0].ObservedAt.Equal(calibration.OldestObservedAt){t.Fatalf("stage feedback must use oldest sample timestamp: %v",feedback[0].ObservedAt)}
	if _,_,err:=JoinOrderStageFeedbackFromCalibration("wrong-plan",relations,predicates,plan,calibration,policy,app);err==nil{t.Fatal("expected plan identity mismatch")}
	calibration.SampleCount=1;calibration.ExecutionIDs=calibration.ExecutionIDs[:1]
	calibration.TimestampedSampleCount=0;calibration.OldestObservedAt=time.Time{};calibration.LatestObservedAt=time.Time{}
	feedback,assessment,err=JoinOrderStageFeedbackFromCalibration("plan-id",relations,predicates,plan,calibration,policy,app)
	if err!=nil{t.Fatal(err)}
	if assessment.Accepted||len(feedback)!=0{t.Fatalf("rejected calibration produced stage feedback: %+v",feedback)}
}

func TestJoinOrderStageFingerprintIncludesStatisticsAndResidualDistribution(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"id":10},KeyFrequencyHistogram:map[string][]uint64{"id":{5,3,2}}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"id":10}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"id",RightKey:"id",ResidualKeyFrequencyByValue:map[string]uint64{"x":2}}}
	base,err:=joinOrderStageFingerprint(relations,predicates,[]int{0,1});if err!=nil{t.Fatal(err)}
	permuted:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"id":10},KeyFrequencyHistogram:map[string][]uint64{"id":{2,5,3}}},
		relations[1],
	}
	same,err:=joinOrderStageFingerprint(permuted,predicates,[]int{0,1});if err!=nil{t.Fatal(err)}
	if base!=same{t.Fatal("histogram bucket ordering changed semantic fingerprint")}
	changedStats:=[]JoinOrderRelation{relations[0],relations[1]}
	changedStats[0].Rows=11
	changed,err:=joinOrderStageFingerprint(changedStats,predicates,[]int{0,1});if err!=nil{t.Fatal(err)}
	if base==changed{t.Fatal("base relation row-count change did not change fingerprint")}
	changedPredicate:=[]JoinOrderPredicate{predicates[0]}
	changedPredicate[0].ResidualKeyFrequencyByValue=map[string]uint64{"x":3}
	changed,err=joinOrderStageFingerprint(relations,changedPredicate,[]int{0,1});if err!=nil{t.Fatal(err)}
	if base==changed{t.Fatal("residual frequency change did not change fingerprint")}
}

func TestOptimizeInnerJoinOrderWithFreshFeedbackDecaysAndExpires(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{
		{Name:"A",Rows:10,DistinctKeys:map[string]uint64{"a":10}},
		{Name:"B",Rows:10,DistinctKeys:map[string]uint64{"b":10}},
	}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	baseline,err:=OptimizeInnerJoinOrder(relations,predicates);if err!=nil{t.Fatal(err)}
	policy:=JoinOrderStageFeedbackPolicy{Now:now,MaxAge:10*time.Hour}
	// Both legal orders must be covered; otherwise the optimizer can consume
	// the un-fingerprinted order and report no feedback effect at all.
	fresh:=joinOrderFeedbackForAllOrders(t,relations,predicates,[][]int{{0,1},{1,0}},1000,100,4,now.Add(-5*time.Hour))
	got,err:=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,fresh,policy);if err!=nil{t.Fatal(err)}
	if got.EstimatedRowsAfterStep[0] != 505 {t.Fatalf("half-life linear decay rows=%d, want 505",got.EstimatedRowsAfterStep[0])}
	expired:=make([]JoinOrderStageFeedback,0,len(fresh))
	for _,item:=range fresh{item.ObservedAt=now.Add(-10*time.Hour);expired=append(expired,item)}
	got,err=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,expired,policy);if err!=nil{t.Fatal(err)}
	if !reflect.DeepEqual(got.EstimatedRowsAfterStep,baseline.EstimatedRowsAfterStep)||got.EstimatedWork!=baseline.EstimatedWork{t.Fatal("expired feedback affected optimizer")}
	unknown:=make([]JoinOrderStageFeedback,0,len(fresh))
	for _,item:=range fresh{item.ObservedAt=time.Time{};unknown=append(unknown,item)}
	got,err=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,unknown,policy);if err!=nil{t.Fatal(err)}
	if !reflect.DeepEqual(got.EstimatedRowsAfterStep,baseline.EstimatedRowsAfterStep){t.Fatal("unknown-time feedback affected optimizer")}
}

func TestOptimizeInnerJoinOrderWithFreshFeedbackRejectsFutureTimeAndInvalidPolicy(t *testing.T) {
	now:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	relations:=[]JoinOrderRelation{{Name:"A",Rows:1,DistinctKeys:map[string]uint64{"a":1}},{Name:"B",Rows:1,DistinctKeys:map[string]uint64{"b":1}}}
	predicates:=[]JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"a",RightKey:"b"}}
	feedback:=[]JoinOrderStageFeedback{{StageFingerprint:"fp",SampleCount:1,WeightPercent:50,ObservedAt:now.Add(time.Minute)}}
	if _,err:=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,feedback,JoinOrderStageFeedbackPolicy{Now:now,MaxAge:time.Hour});err==nil{t.Fatal("expected future timestamp rejection")}
	if _,err:=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,nil,JoinOrderStageFeedbackPolicy{Now:now});err==nil{t.Fatal("expected missing max-age rejection")}
	if _,err:=OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations,predicates,nil,JoinOrderStageFeedbackPolicy{MaxAge:time.Hour});err==nil{t.Fatal("expected missing current time rejection")}
}

func TestJoinExecutionCalibrationRetainsTimestampBoundsOnlyWhenComplete(t *testing.T) {
	base:=time.Date(2026,12,8,12,0,0,0,time.UTC)
	samples:=[]JoinExecutionFeedback{
		{PlanID:"p",ExecutionID:"e1",ActualRowsAfterStep:[]uint64{10},ObservedAt:base.Add(-time.Hour)},
		{PlanID:"p",ExecutionID:"e2",ActualRowsAfterStep:[]uint64{12},ObservedAt:base},
	}
	calibration,err:=CalibrateJoinExecutionFeedback(samples);if err!=nil{t.Fatal(err)}
	if !calibration.OldestObservedAt.Equal(base.Add(-time.Hour))||!calibration.LatestObservedAt.Equal(base){t.Fatalf("unexpected timestamp bounds: %+v",calibration)}
	if calibration.TimestampedSampleCount != 2 { t.Fatalf("timestamped samples=%d, want 2", calibration.TimestampedSampleCount) }
	samples[1].ObservedAt=time.Time{}
	calibration,err=CalibrateJoinExecutionFeedback(samples);if err!=nil{t.Fatal(err)}
	if !calibration.OldestObservedAt.IsZero()||!calibration.LatestObservedAt.IsZero(){t.Fatal("partial timestamp coverage must not claim a complete observation window")}
	if calibration.TimestampedSampleCount != 1 { t.Fatalf("partial timestamped samples=%d, want 1", calibration.TimestampedSampleCount) }
}


func TestJoinOrderStageFeedbackCarriesCalibrationProvenanceAndDiagnostics(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 10, DistinctKeys: map[string]uint64{"a": 10}},
		{Name: "B", Rows: 10, DistinctKeys: map[string]uint64{"b": 10}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	base := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	calibration := JoinExecutionCalibration{
		PlanID: "source-plan", SampleCount: 3,
		ExecutionIDs: []string{"run-1", "run-2", "run-3"},
		TimestampedSampleCount: 3,
		MedianRowsAfterStep: []uint64{20},
		MinRowsAfterStep: []uint64{19},
		MaxRowsAfterStep: []uint64{21},
		OldestObservedAt: base,
		LatestObservedAt: base.Add(2 * time.Hour),
	}
	policy := JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 10}
	feedback, assessment, err := JoinOrderStageFeedbackFromCalibration(
		"source-plan", relations, predicates, plan, calibration, policy,
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 60, WeightSampleCap: 3},
	)
	if err != nil { t.Fatal(err) }
	if !assessment.Accepted || len(feedback) != 1 { t.Fatalf("assessment/feedback: %+v %+v", assessment, feedback) }
	stage := feedback[0]
	if stage.SourcePlanID != "source-plan" || stage.SampleCount != 3 ||
		stage.TimestampedSampleCount != 3 ||
		!stage.ObservedAt.Equal(base) || !stage.LatestObservedAt.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("stage feedback lost source/time provenance: %+v", stage)
	}
	if stage.RelativeSpreadPercent != assessment.RelativeSpreadPercent[0] ||
		stage.MedianRelativeErrorPercent != assessment.MedianRelativeErrorPercent[0] ||
		stage.CalibrationPolicy != policy || stage.CalibrationReason != assessment.Reason {
		t.Fatalf("stage feedback lost assessment diagnostics: %+v", stage)
	}
}


// The batched path shares identity preparation and streams JSON directly into
// SHA-256. Keep it byte-for-byte equivalent to the independent reference path
// across nontrivial relation orders and predicates that become eligible later.
func TestJoinOrderStageFingerprintsBatchMatchesIndependentPrefixes(t *testing.T) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		key := "k" + strconv.Itoa(i)
		relations[i] = JoinOrderRelation{
			Name: "R" + strconv.Itoa(i),
			Rows: uint64(1000 + i*17),
			DistinctKeys: map[string]uint64{key: uint64(100 + i)},
			MaxKeyFrequency: map[string]uint64{key: uint64(20 + i)},
			KeyFrequencyHistogram: map[string][]uint64{key: {uint64(9 - i%3), uint64(2 + i), 5}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				key: {"hot": uint64(i + 1), "cold": uint64(i + 3)},
			},
		}
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 4, RightRelation: 3, LeftKey: "k4", RightKey: "k3", ResidualSelectivityNumerator: 2, ResidualSelectivityDenominator: 5, ResidualKeyFrequencyByValue: map[string]uint64{"x": 3}},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "k2", RightKey: "k1"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k0", RightKey: "k1"},
		{LeftRelation: 3, RightRelation: 5, LeftKey: "k3", RightKey: "k5"},
		{LeftRelation: 2, RightRelation: 0, LeftKey: "k2", RightKey: "k0"},
		{LeftRelation: 1, RightRelation: 4, LeftKey: "k1", RightKey: "k4"},
	}
	order := []int{2, 0, 1, 4, 3, 5}

	got, err := joinOrderStageFingerprints(relations, predicates, order)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(order)-1 {
		t.Fatalf("batched fingerprint count=%d, want %d", len(got), len(order)-1)
	}
	for stage := 1; stage < len(order); stage++ {
		want, err := joinOrderStageFingerprint(relations, predicates, order[:stage+1])
		if err != nil {
			t.Fatalf("reference stage %d: %v", stage, err)
		}
		if got[stage-1] != want {
			t.Errorf("stage %d batched fingerprint differs from independent reference: got %s, want %s", stage, got[stage-1], want)
		}
	}
}
